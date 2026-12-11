// Package alert sends out-of-band notifications about monitor status
// changes. Today that is a Slack Incoming Webhook message when a production
// monitor goes down or recovers, minus the monitor's daily quiet window.
package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"apimonitory/internal/monitor"
	"apimonitory/internal/store"
	"apimonitory/internal/store/db"
)

// prodEnvironment is the only environment label that triggers alerts.
const prodEnvironment = "prod"

// sendTimeout bounds one webhook call. It is independent of the caller's
// context so a canceled request (a manual check whose client went away)
// still delivers its alert, and a slow Slack can't hold the scheduler's
// per-monitor in-flight guard for long.
const sendTimeout = 5 * time.Second

// maxBodyLog is how many bytes of a non-2xx response body get logged.
const maxBodyLog = 200

// lookback bounds how far back a recovery looks for the start of the down
// run. A longer outage reports no start rather than an invented one.
const lookback = 7 * 24 * time.Hour

// timeLayout is how times appear in messages: dd/mm HH:MM.
const timeLayout = "02/01 15:04"

// Store is the slice of the store the Slack notifier needs.
type Store interface {
	GetMonitor(ctx context.Context, id uuid.UUID) (db.Monitor, error)
	ListScheduledChecksBetween(ctx context.Context, id uuid.UUID, from, to time.Time) ([]db.ListScheduledChecksBetweenRow, error)
	// MarkDownAlertSent records that a down alert was attempted for the
	// monitor's current outage; ClearDownAlertSent removes the mark.
	MarkDownAlertSent(ctx context.Context, id uuid.UUID, at time.Time) error
	ClearDownAlertSent(ctx context.Context, id uuid.UUID) error
}

// Slack implements scheduler.Notifier by posting to a Slack Incoming
// Webhook when a prod monitor goes down or recovers. Delivery is
// synchronous and best effort: no retries, no queue. Failures are logged and
// never reach the scheduler.
//
// A monitor may have a daily quiet window with no alerts. Which alerts that
// suppresses is tracked with a per-monitor mark, down_alert_sent_at: a down
// alert is sent only outside the window and sets the mark, and a recovery
// alert is sent if and only if the mark is set (then clears it). So an
// outage still down when the window ends is announced then, and one that
// started and ended inside the window sends nothing.
type Slack struct {
	store      Store
	webhookURL string         // a secret: never log it
	loc        *time.Location // timezone for the times shown in messages and for quiet windows
	client     *http.Client
	now        func() time.Time // the clock; replaced in tests
}

// NewSlack builds a Slack notifier. webhookURL is a secret and is never
// logged. Times in messages are shown in loc.
func NewSlack(s Store, webhookURL string, loc *time.Location) *Slack {
	return &Slack{store: s, webhookURL: webhookURL, loc: loc, client: &http.Client{}, now: time.Now}
}

// MonitorChecked implements scheduler.Notifier. The cheap path comes first:
// when neither status is down there is nothing to announce and the mark
// cannot be set (it only lives while a monitor is down), so no database read
// happens.
//
// The scheduler calls this while it holds the monitor's in-flight guard, for
// scheduled and manual checks alike, so two calls for one monitor never
// overlap and the mark can be read and written without a conditional update.
func (s *Slack) MonitorChecked(ctx context.Context, id uuid.UUID, prev, next monitor.Status) {
	if prev != monitor.StatusDown && next != monitor.StatusDown {
		return
	}

	m, err := s.store.GetMonitor(ctx, id)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			slog.Warn("alert: failed to load monitor for slack alert", "monitor_id", id, "error", err)
		}
		return
	}
	announced := m.DownAlertSentAt.Valid

	// A monitor that was not down before this check starts a new outage, so a
	// mark still set is left over from the previous one (its clearing was
	// lost). Drop it, or it would mute this outage's alert.
	if next == monitor.StatusDown && prev != monitor.StatusDown && announced {
		s.clearMark(ctx, id)
		announced = false
	}

	// The monitor is re-read above, so turning alerts off takes effect on
	// the next check, down or recovery alike.
	alerting := m.Environment.Valid && m.Environment.String == prodEnvironment && m.AlertsEnabled

	if next != monitor.StatusDown {
		// Recovered (prev was down). The mark is cleared whatever the
		// monitor's settings are now, and the recovery alert goes out only
		// when this outage was announced.
		if announced {
			s.clearMark(ctx, id)
		}
		if announced && alerting {
			start, known := s.downStart(ctx, m)
			s.post(ctx, id, s.recoveredMessage(m, next, start, known))
		}
		return
	}

	if !alerting || announced {
		return
	}
	if m.AlertsQuietFrom.Valid && m.AlertsQuietTo.Valid {
		w := monitor.QuietWindow{From: int(m.AlertsQuietFrom.Int16), To: int(m.AlertsQuietTo.Int16)}
		if w.Contains(s.now(), s.loc) {
			return
		}
	}

	// Mark before posting and skip the post when the mark can't be written:
	// the next check then tries again instead of announcing twice. The post
	// itself stays best effort, so a failed one still leaves the mark set.
	err = detached(ctx, func(ctx context.Context) error { return s.store.MarkDownAlertSent(ctx, id, s.now()) })
	if err != nil {
		slog.Warn("alert: failed to mark the down alert as sent", "monitor_id", id, "error", err)
		return
	}
	since, known := m.LastCheckedAt.Time, m.LastCheckedAt.Valid
	if prev == monitor.StatusDown {
		// A delayed alert (the outage began inside the quiet window): this
		// check is not when it started.
		since, known = s.downStart(ctx, m)
	}
	s.post(ctx, id, s.downMessage(m, since, known))
}

// clearMark removes the monitor's down-alert mark, best effort.
func (s *Slack) clearMark(ctx context.Context, id uuid.UUID) {
	err := detached(ctx, func(ctx context.Context) error { return s.store.ClearDownAlertSent(ctx, id) })
	if err != nil {
		slog.Warn("alert: failed to clear the down alert mark", "monitor_id", id, "error", err)
	}
}

// detached runs a mark write detached from the caller's cancellation (a
// manual check whose client went away must still record what it announced)
// but bounded by the same timeout as the post.
func detached(ctx context.Context, fn func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendTimeout)
	defer cancel()
	return fn(ctx)
}

// downStart finds when the monitor's current down run began, as seen by its
// scheduled checks. ok is false when it can't be told, including on a lookup
// error: the recovery alert goes out either way.
func (s *Slack) downStart(ctx context.Context, m db.Monitor) (start time.Time, ok bool) {
	if !m.LastCheckedAt.Valid {
		return time.Time{}, false
	}
	// The recovering check is stored with exactly LastCheckedAt, and the
	// upper bound is exclusive, so it is not part of the scan.
	recovered := m.LastCheckedAt.Time
	rows, err := s.store.ListScheduledChecksBetween(ctx, m.ID, recovered.Add(-lookback), recovered)
	if err != nil {
		slog.Warn("alert: failed to look up the start of the outage", "monitor_id", m.ID, "error", err)
		return time.Time{}, false
	}
	return downRunStart(rows)
}

// downRunStart returns when the trailing run of down checks in rows (ascending
// by time) began. It reports false when that can't be known: no rows, the
// last row is not down, or the run reaches the first row and so may have
// started before the window.
func downRunStart(rows []db.ListScheduledChecksBetweenRow) (time.Time, bool) {
	i := len(rows)
	for i > 0 && rows[i-1].Status.Valid && rows[i-1].Status.String == string(monitor.StatusDown) {
		i--
	}
	if i == len(rows) || i == 0 || !rows[i].CheckedAt.Valid {
		return time.Time{}, false
	}
	return rows[i].CheckedAt.Time, true
}

// formatDuration renders d rounded to the minute: "menos de 1 min" (for
// anything under a full minute), "N min", "H h M min" or "H h".
func formatDuration(d time.Duration) string {
	if d < time.Minute {
		return "menos de 1 min"
	}
	mins := int(d.Round(time.Minute) / time.Minute)
	switch {
	case mins < 60:
		return fmt.Sprintf("%d min", mins)
	case mins%60 == 0:
		return fmt.Sprintf("%d h", mins/60)
	default:
		return fmt.Sprintf("%d h %d min", mins/60, mins%60)
	}
}

func (s *Slack) post(ctx context.Context, id uuid.UUID, text string) {
	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		slog.Warn("alert: failed to encode slack message", "monitor_id", id, "error", err)
		return
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.webhookURL, bytes.NewReader(body))
	if err != nil {
		slog.Warn("alert: failed to build slack request", "monitor_id", id, "error", withoutURL(err))
		return
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		slog.Warn("alert: slack request failed", "monitor_id", id, "error", withoutURL(err))
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, maxBodyLog))
		slog.Warn("alert: slack rejected the message",
			"monitor_id", id, "status", resp.StatusCode, "body", string(snippet))
		return
	}
	// Drain so the connection can be reused.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
}

// withoutURL strips the request URL from a client error. net/http wraps
// failures in *url.Error, whose message embeds the full URL, and the webhook
// URL is a secret.
func withoutURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// slackEscaper escapes the three characters Slack treats as control
// characters in message text.
var slackEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func esc(s string) string { return slackEscaper.Replace(s) }

// labelsLine returns the "Servicio / Empresa" line, or "" when neither is set.
func labelsLine(m db.Monitor) string {
	var parts []string
	if m.Service.Valid && m.Service.String != "" {
		parts = append(parts, "Servicio: "+esc(m.Service.String))
	}
	if m.Company.Valid && m.Company.String != "" {
		parts = append(parts, "Empresa: "+esc(m.Company.String))
	}
	return strings.Join(parts, " · ")
}

// channelMention is Slack's special mention that notifies the whole channel.
// It is a literal control sequence, so it must not go through esc.
const channelMention = "<!channel>"

// downMessage builds the down text. since is when the outage began, valid
// only when haveSince is true.
func (s *Slack) downMessage(m db.Monitor, since time.Time, haveSince bool) string {
	lines := []string{channelMention + " :red_circle: *Caído en prod:* " + esc(m.Name)}
	if l := labelsLine(m); l != "" {
		lines = append(lines, l)
	}
	lines = append(lines, "URL: "+esc(m.Url))
	if haveSince {
		lines = append(lines, "Desde: "+s.formatTime(since))
	}
	if m.LastErrorKind.Valid && m.LastErrorKind.String != "" {
		reason := "Motivo: " + esc(m.LastErrorKind.String)
		if m.LastErrorKind.String == "http_status" && m.LastHttpStatus.Valid {
			reason = fmt.Sprintf("Motivo: HTTP %d", m.LastHttpStatus.Int32)
		}
		// A monitor that expects a specific status counts every other
		// outcome as down, so say what it was waiting for.
		if m.ExpectedStatus.Valid {
			reason += fmt.Sprintf(" (se esperaba %d)", m.ExpectedStatus.Int32)
		}
		lines = append(lines, reason)
	}
	return strings.Join(lines, "\n")
}

// recoveredMessage builds the recovery text. downSince is when the outage
// began, valid only when haveStart is true.
func (s *Slack) recoveredMessage(m db.Monitor, next monitor.Status, downSince time.Time, haveStart bool) string {
	lines := []string{":large_green_circle: *Recuperado en prod:* " + esc(m.Name)}
	if l := labelsLine(m); l != "" {
		lines = append(lines, l)
	}
	lines = append(lines, "URL: "+esc(m.Url))
	if haveStart {
		lines = append(lines, "Caído desde: "+s.formatTime(downSince))
	}
	if m.LastCheckedAt.Valid {
		lines = append(lines, "Volvió: "+s.formatTime(m.LastCheckedAt.Time))
		if haveStart {
			lines = append(lines, "Duración: "+formatDuration(m.LastCheckedAt.Time.Sub(downSince)))
		}
	}
	if next == monitor.StatusDegraded {
		if m.LastLatencyMs.Valid {
			lines = append(lines, fmt.Sprintf("Responde, pero con latencia alta (%d ms).", m.LastLatencyMs.Int32))
		} else {
			lines = append(lines, "Responde, pero con latencia alta.")
		}
	}
	return strings.Join(lines, "\n")
}

func (s *Slack) formatTime(t time.Time) string { return t.In(s.loc).Format(timeLayout) }
