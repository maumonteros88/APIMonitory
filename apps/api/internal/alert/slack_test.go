package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"apimonitory/internal/monitor"
	"apimonitory/internal/store"
	"apimonitory/internal/store/db"
)

// testLoc is a fixed zone so message times are deterministic.
var testLoc = time.FixedZone("UTC-3", -3*3600)

// at returns the instant for the given wall-clock time on 2026-12-02 in
// testLoc.
func at(hour, min int) time.Time {
	return time.Date(2026, 12, 2, hour, min, 0, 0, testLoc)
}

type fakeStore struct {
	mu       sync.Mutex
	calls    int // GetMonitor and ListScheduledChecksBetween calls combined
	marks    int // MarkDownAlertSent calls
	clears   int // ClearDownAlertSent calls
	markErr  error
	m        db.Monitor
	err      error
	rows     []db.ListScheduledChecksBetweenRow
	rowsErr  error
	listFrom time.Time
	listTo   time.Time
}

func (f *fakeStore) ListScheduledChecksBetween(_ context.Context, _ uuid.UUID, from, to time.Time) ([]db.ListScheduledChecksBetweenRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.listFrom, f.listTo = from, to
	return f.rows, f.rowsErr
}

func (f *fakeStore) GetMonitor(context.Context, uuid.UUID) (db.Monitor, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.m, f.err
}

// MarkDownAlertSent and ClearDownAlertSent mutate the stored monitor, so the
// next GetMonitor sees the mark the way it would with Postgres.
func (f *fakeStore) MarkDownAlertSent(_ context.Context, _ uuid.UUID, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.marks++
	if f.markErr != nil {
		return f.markErr
	}
	f.m.DownAlertSentAt = pgtype.Timestamptz{Time: at, Valid: true}
	return nil
}

func (f *fakeStore) ClearDownAlertSent(context.Context, uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clears++
	f.m.DownAlertSentAt = pgtype.Timestamptz{}
	return nil
}

func (f *fakeStore) marked() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.m.DownAlertSentAt.Valid
}

func (f *fakeStore) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func check(t time.Time, status string) db.ListScheduledChecksBetweenRow {
	r := db.ListScheduledChecksBetweenRow{CheckedAt: pgtype.Timestamptz{Time: t, Valid: true}}
	if status != "" {
		r.Status = text(status)
	}
	return r
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }

func prodMonitor() db.Monitor {
	return db.Monitor{
		ID:             uuid.New(),
		Name:           "Checkout <API> & co",
		Url:            "https://svc.example.test/health?a=1&b=2",
		Environment:    text("prod"),
		AlertsEnabled:  true,
		Service:        text("payments"),
		Company:        text("Acme"),
		LastErrorKind:  text("http_status"),
		LastHttpStatus: pgtype.Int4{Int32: 503, Valid: true},
		LastLatencyMs:  pgtype.Int4{Int32: 2500, Valid: true},
		LastCheckedAt:  pgtype.Timestamptz{Time: at(16, 5), Valid: true},
	}
}

// markedMonitor is a prod monitor whose current outage was announced.
func markedMonitor() db.Monitor {
	m := prodMonitor()
	m.DownAlertSentAt = pgtype.Timestamptz{Time: at(15, 42), Valid: true}
	return m
}

// quietNight is the 22:00 to 06:00 window used by the state-table tests.
func quietNight(m db.Monitor) db.Monitor {
	m.AlertsQuietFrom = pgtype.Int2{Int16: 22 * 60, Valid: true}
	m.AlertsQuietTo = pgtype.Int2{Int16: 6 * 60, Valid: true}
	return m
}

// newSlackAt builds a notifier whose clock reads the given instant.
func newSlackAt(st Store, url string, now time.Time) *Slack {
	s := NewSlack(st, url, testLoc)
	s.now = func() time.Time { return now }
	return s
}

// webhook is a fake Slack that records the bodies it receives.
type webhook struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []string
	ctypes []string
}

func newWebhook(t *testing.T, status int, reply string) *webhook {
	t.Helper()
	w := &webhook{}
	w.Server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.mu.Lock()
		w.bodies = append(w.bodies, string(b))
		w.ctypes = append(w.ctypes, r.Header.Get("Content-Type"))
		w.mu.Unlock()
		rw.WriteHeader(status)
		_, _ = rw.Write([]byte(reply))
	}))
	t.Cleanup(w.Close)
	return w
}

func (w *webhook) received() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.bodies...)
}

// captureLogs swaps slog's default logger for one writing to the returned
// buffer, restoring it when the test ends. Tests using it must not run in
// parallel.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func payloadText(t *testing.T, body string) string {
	t.Helper()
	var p map[string]string
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		t.Fatalf("body is not valid JSON: %v (%q)", err, body)
	}
	if p["text"] == "" {
		t.Fatalf("payload has no text: %q", body)
	}
	return p["text"]
}

func TestSlack_TransitionTable(t *testing.T) {
	const (
		pending  = monitor.StatusPending
		up       = monitor.StatusUp
		degraded = monitor.StatusDegraded
		down     = monitor.StatusDown
	)
	tests := []struct {
		prev, next monitor.Status
		marked     bool // the outage was already announced
		want       bool
	}{
		{pending, down, false, true},
		{up, down, false, true},
		{degraded, down, false, true},
		{down, up, true, true},
		{down, degraded, true, true},
		{down, down, true, false},
		{down, up, false, false}, // never announced: no recovery either
		{up, up, false, false},
		{pending, up, false, false},
		{up, degraded, false, false},
		{degraded, up, false, false},
		{pending, pending, false, false},
		{pending, degraded, false, false},
	}
	for _, tt := range tests {
		name := string(tt.prev) + "_to_" + string(tt.next)
		if tt.marked {
			name += "_marked"
		}
		t.Run(name, func(t *testing.T) {
			wh := newWebhook(t, http.StatusOK, "ok")
			m := prodMonitor()
			if tt.marked {
				m = markedMonitor()
			}
			st := &fakeStore{m: m}
			s := NewSlack(st, wh.URL, testLoc)

			s.MonitorChecked(context.Background(), st.m.ID, tt.prev, tt.next)

			got := len(wh.received()) == 1
			if got != tt.want {
				t.Errorf("sent = %v, want %v (%d messages)", got, tt.want, len(wh.received()))
			}
			// The cheap path: with no down status on either side nothing is read.
			if tt.prev != down && tt.next != down && st.callCount() != 0 {
				t.Errorf("GetMonitor called %d times with no down status involved", st.callCount())
			}
			if tt.want && wh.ctypes[0] != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", wh.ctypes[0])
			}
		})
	}
}

func TestSlack_NonProdSendsNothing(t *testing.T) {
	tests := map[string]pgtype.Text{
		"null":      {},
		"empty":     text(""),
		"prepro":    text("prepro"),
		"dev":       text("dev"),
		"uppercase": text("PROD"),
	}
	for name, env := range tests {
		t.Run(name, func(t *testing.T) {
			wh := newWebhook(t, http.StatusOK, "ok")
			m := prodMonitor()
			m.Environment = env
			st := &fakeStore{m: m}

			NewSlack(st, wh.URL, testLoc).MonitorChecked(context.Background(), m.ID, monitor.StatusUp, monitor.StatusDown)

			if n := len(wh.received()); n != 0 {
				t.Errorf("sent %d messages for environment %v, want 0", n, env)
			}
		})
	}
}

func TestSlack_AlertsDisabledSendsNothing(t *testing.T) {
	tests := map[string]struct{ prev, next monitor.Status }{
		"down":      {monitor.StatusUp, monitor.StatusDown},
		"recovered": {monitor.StatusDown, monitor.StatusUp},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			wh := newWebhook(t, http.StatusOK, "ok")
			m := markedMonitor()
			m.AlertsEnabled = false
			st := &fakeStore{m: m}

			NewSlack(st, wh.URL, testLoc).MonitorChecked(context.Background(), m.ID, tt.prev, tt.next)

			if n := len(wh.received()); n != 0 {
				t.Errorf("sent %d messages for a monitor with alerts disabled, want 0", n)
			}
		})
	}
}

func TestSlack_NotFoundSendsNothing(t *testing.T) {
	wh := newWebhook(t, http.StatusOK, "ok")
	logs := captureLogs(t)
	st := &fakeStore{err: store.ErrNotFound}

	NewSlack(st, wh.URL, testLoc).MonitorChecked(context.Background(), uuid.New(), monitor.StatusUp, monitor.StatusDown)

	if n := len(wh.received()); n != 0 {
		t.Errorf("sent %d messages for a missing monitor, want 0", n)
	}
	if logs.Len() != 0 {
		t.Errorf("not found should be silent, got logs: %s", logs)
	}
}

func TestSlack_StoreErrorIsLoggedNotSent(t *testing.T) {
	wh := newWebhook(t, http.StatusOK, "ok")
	logs := captureLogs(t)
	st := &fakeStore{err: io.ErrUnexpectedEOF}

	NewSlack(st, wh.URL, testLoc).MonitorChecked(context.Background(), uuid.New(), monitor.StatusUp, monitor.StatusDown)

	if n := len(wh.received()); n != 0 {
		t.Errorf("sent %d messages on a store error, want 0", n)
	}
	if !strings.Contains(logs.String(), "level=WARN") {
		t.Errorf("expected a warning, got: %s", logs)
	}
}

func TestSlack_DownPayload(t *testing.T) {
	wh := newWebhook(t, http.StatusOK, "ok")
	st := &fakeStore{m: prodMonitor()}

	NewSlack(st, wh.URL, testLoc).MonitorChecked(context.Background(), st.m.ID, monitor.StatusUp, monitor.StatusDown)

	bodies := wh.received()
	if len(bodies) != 1 {
		t.Fatalf("got %d messages, want 1", len(bodies))
	}
	got := payloadText(t, bodies[0])
	for _, want := range []string{
		":red_circle: *Caído en prod:* Checkout &lt;API&gt; &amp; co",
		"Servicio: payments",
		"Empresa: Acme",
		"URL: https://svc.example.test/health?a=1&amp;b=2\nDesde: 02/12 16:05\nMotivo: HTTP 503",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("message missing %q:\n%s", want, got)
		}
	}
	if !strings.HasPrefix(got, "<!channel> :red_circle:") {
		t.Errorf("down message must start with the channel mention:\n%s", got)
	}
	// Apart from the literal mention, dynamic values must be escaped.
	rest := strings.TrimPrefix(got, "<!channel>")
	if strings.ContainsAny(strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(rest, "&amp;", ""), "&lt;", ""), "&gt;", ""), "<>&") {
		t.Errorf("message contains an unescaped control character:\n%s", got)
	}
}

func TestSlack_DownReasonForOtherErrorKinds(t *testing.T) {
	wh := newWebhook(t, http.StatusOK, "ok")
	m := prodMonitor()
	m.LastErrorKind = text("timeout")
	m.LastHttpStatus = pgtype.Int4{}
	m.Service = pgtype.Text{}
	m.Company = pgtype.Text{}
	st := &fakeStore{m: m}

	NewSlack(st, wh.URL, testLoc).MonitorChecked(context.Background(), m.ID, monitor.StatusPending, monitor.StatusDown)

	got := payloadText(t, wh.received()[0])
	if !strings.Contains(got, "Motivo: timeout") {
		t.Errorf("message missing timeout reason:\n%s", got)
	}
	if strings.Contains(got, "Servicio") || strings.Contains(got, "Empresa") {
		t.Errorf("labels line should be omitted when empty:\n%s", got)
	}
}

func TestSlack_DownReasonWithExpectedStatus(t *testing.T) {
	tests := []struct {
		name     string
		kind     string
		status   pgtype.Int4
		expected pgtype.Int4
		want     string
	}{
		{"wrong status", "http_status", pgtype.Int4{Int32: 200, Valid: true}, pgtype.Int4{Int32: 401, Valid: true}, "Motivo: HTTP 200 (se esperaba 401)"},
		{"timeout", "timeout", pgtype.Int4{}, pgtype.Int4{Int32: 401, Valid: true}, "Motivo: timeout (se esperaba 401)"},
		{"no expected status, wrong status", "http_status", pgtype.Int4{Int32: 503, Valid: true}, pgtype.Int4{}, "Motivo: HTTP 503"},
		{"no expected status, timeout", "timeout", pgtype.Int4{}, pgtype.Int4{}, "Motivo: timeout"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wh := newWebhook(t, http.StatusOK, "ok")
			m := prodMonitor()
			m.LastErrorKind = text(tt.kind)
			m.LastHttpStatus = tt.status
			m.ExpectedStatus = tt.expected
			st := &fakeStore{m: m}

			NewSlack(st, wh.URL, testLoc).MonitorChecked(context.Background(), m.ID, monitor.StatusUp, monitor.StatusDown)

			got := payloadText(t, wh.received()[0])
			if lines := strings.Split(got, "\n"); lines[len(lines)-1] != tt.want {
				t.Errorf("last line = %q, want %q:\n%s", lines[len(lines)-1], tt.want, got)
			}
		})
	}
}

func TestSlack_RecoveredPayload(t *testing.T) {
	t.Run("to up", func(t *testing.T) {
		wh := newWebhook(t, http.StatusOK, "ok")
		st := &fakeStore{m: markedMonitor()}

		NewSlack(st, wh.URL, testLoc).MonitorChecked(context.Background(), st.m.ID, monitor.StatusDown, monitor.StatusUp)

		got := payloadText(t, wh.received()[0])
		if !strings.Contains(got, ":large_green_circle: *Recuperado en prod:* Checkout &lt;API&gt; &amp; co") {
			t.Errorf("unexpected recovery message:\n%s", got)
		}
		if strings.Contains(got, "latencia") {
			t.Errorf("down->up must not mention latency:\n%s", got)
		}
	})
	t.Run("to degraded", func(t *testing.T) {
		wh := newWebhook(t, http.StatusOK, "ok")
		st := &fakeStore{m: markedMonitor()}

		NewSlack(st, wh.URL, testLoc).MonitorChecked(context.Background(), st.m.ID, monitor.StatusDown, monitor.StatusDegraded)

		got := payloadText(t, wh.received()[0])
		if !strings.Contains(got, "Responde, pero con latencia alta (2500 ms).") {
			t.Errorf("message missing latency line:\n%s", got)
		}
	})
}

// The webhook URL is a secret: no log line may contain it, whatever went
// wrong.
const secretPath = "/services/secret-token-123"

func TestSlack_Non2xxDoesNotLeakURL(t *testing.T) {
	wh := newWebhook(t, http.StatusForbidden, strings.Repeat("x", 1000))
	logs := captureLogs(t)
	st := &fakeStore{m: prodMonitor()}
	hook := wh.URL + secretPath

	NewSlack(st, hook, testLoc).MonitorChecked(context.Background(), st.m.ID, monitor.StatusUp, monitor.StatusDown)

	out := logs.String()
	if !strings.Contains(out, "status=403") || !strings.Contains(out, st.m.ID.String()) {
		t.Errorf("log should carry the status code and monitor id, got: %s", out)
	}
	if strings.Contains(out, hook) || strings.Contains(out, secretPath) {
		t.Errorf("log leaks the webhook URL: %s", out)
	}
	if strings.Count(out, "x") > maxBodyLog+20 {
		t.Errorf("response body was not truncated to %d bytes: %d chars logged", maxBodyLog, len(out))
	}
}

func TestSlack_UnreachableServerDoesNotLeakURL(t *testing.T) {
	wh := newWebhook(t, http.StatusOK, "ok")
	hook := wh.URL + secretPath
	wh.Close() // connection refused from now on
	logs := captureLogs(t)
	st := &fakeStore{m: prodMonitor()}

	NewSlack(st, hook, testLoc).MonitorChecked(context.Background(), st.m.ID, monitor.StatusUp, monitor.StatusDown)

	out := logs.String()
	if !strings.Contains(out, "level=WARN") {
		t.Errorf("expected a warning, got: %s", out)
	}
	if strings.Contains(out, hook) || strings.Contains(out, secretPath) {
		t.Errorf("log leaks the webhook URL: %s", out)
	}
}

func TestSlack_CanceledCallerContextStillDelivers(t *testing.T) {
	wh := newWebhook(t, http.StatusOK, "ok")
	st := &fakeStore{m: prodMonitor()}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	NewSlack(st, wh.URL, testLoc).MonitorChecked(ctx, st.m.ID, monitor.StatusUp, monitor.StatusDown)

	if n := len(wh.received()); n != 1 {
		t.Errorf("sent %d messages with a canceled caller context, want 1", n)
	}
}

func TestDownRunStart(t *testing.T) {
	tests := []struct {
		name   string
		rows   []db.ListScheduledChecksBetweenRow
		want   time.Time
		wantOK bool
	}{
		{"empty", nil, time.Time{}, false},
		{"last row up", []db.ListScheduledChecksBetweenRow{check(at(10, 0), "down"), check(at(10, 1), "up")}, time.Time{}, false},
		{"last row degraded", []db.ListScheduledChecksBetweenRow{check(at(10, 0), "up"), check(at(10, 1), "degraded")}, time.Time{}, false},
		{"trailing run after an up", []db.ListScheduledChecksBetweenRow{
			check(at(10, 0), "up"), check(at(10, 1), "down"), check(at(10, 2), "down"), check(at(10, 3), "down"),
		}, at(10, 1), true},
		{"only the trailing run counts", []db.ListScheduledChecksBetweenRow{
			check(at(10, 0), "up"), check(at(10, 1), "down"), check(at(10, 2), "up"), check(at(10, 3), "down"), check(at(10, 4), "down"),
		}, at(10, 3), true},
		{"all rows down: may predate the window", []db.ListScheduledChecksBetweenRow{
			check(at(10, 0), "down"), check(at(10, 1), "down"),
		}, time.Time{}, false},
		{"NULL status is a boundary", []db.ListScheduledChecksBetweenRow{
			check(at(10, 0), "down"), check(at(10, 1), ""), check(at(10, 2), "down"), check(at(10, 3), "down"),
		}, at(10, 2), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := downRunStart(tt.rows)
			if ok != tt.wantOK || !got.Equal(tt.want) {
				t.Errorf("downRunStart = (%v, %v), want (%v, %v)", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{30 * time.Second, "menos de 1 min"},
		{90 * time.Second, "2 min"},
		{time.Minute, "1 min"},
		{59 * time.Minute, "59 min"},
		{60 * time.Minute, "1 h"},
		{61 * time.Minute, "1 h 1 min"},
		{125 * time.Minute, "2 h 5 min"},
		{49*time.Hour + 10*time.Minute, "49 h 10 min"},
	}
	for _, tt := range tests {
		if got := formatDuration(tt.d); got != tt.want {
			t.Errorf("formatDuration(%v) = %q, want %q", tt.d, got, tt.want)
		}
	}
}

func TestSlack_RecoveredWithKnownStart(t *testing.T) {
	wh := newWebhook(t, http.StatusOK, "ok")
	st := &fakeStore{m: markedMonitor(), rows: []db.ListScheduledChecksBetweenRow{
		check(at(15, 40), "up"), check(at(15, 42), "down"), check(at(15, 43), "down"), check(at(16, 4), "down"),
	}}

	NewSlack(st, wh.URL, testLoc).MonitorChecked(context.Background(), st.m.ID, monitor.StatusDown, monitor.StatusUp)

	got := payloadText(t, wh.received()[0])
	want := "URL: https://svc.example.test/health?a=1&amp;b=2\nCaído desde: 02/12 15:42\nVolvió: 02/12 16:05\nDuración: 23 min"
	if !strings.Contains(got, want) {
		t.Errorf("message missing %q:\n%s", want, got)
	}
	if !st.listTo.Equal(at(16, 5)) || !st.listFrom.Equal(at(16, 5).Add(-7*24*time.Hour)) {
		t.Errorf("lookup window = [%v, %v), want [recovered-7d, recovered)", st.listFrom, st.listTo)
	}
}

func TestSlack_RecoveredToDegradedKeepsLatencyAfterTimes(t *testing.T) {
	wh := newWebhook(t, http.StatusOK, "ok")
	st := &fakeStore{m: markedMonitor(), rows: []db.ListScheduledChecksBetweenRow{
		check(at(15, 40), "up"), check(at(15, 42), "down"),
	}}

	NewSlack(st, wh.URL, testLoc).MonitorChecked(context.Background(), st.m.ID, monitor.StatusDown, monitor.StatusDegraded)

	got := payloadText(t, wh.received()[0])
	if !strings.Contains(got, "Volvió: 02/12 16:05\nDuración: 23 min\nResponde, pero con latencia alta (2500 ms).") {
		t.Errorf("latency line should follow the times:\n%s", got)
	}
}

func TestSlack_RecoveredWithUnknownStart(t *testing.T) {
	wh := newWebhook(t, http.StatusOK, "ok")
	st := &fakeStore{m: markedMonitor(), rows: []db.ListScheduledChecksBetweenRow{check(at(15, 42), "down")}}

	NewSlack(st, wh.URL, testLoc).MonitorChecked(context.Background(), st.m.ID, monitor.StatusDown, monitor.StatusUp)

	got := payloadText(t, wh.received()[0])
	if strings.Contains(got, "Caído desde") || strings.Contains(got, "Duración") {
		t.Errorf("unknown start must not be reported:\n%s", got)
	}
	if !strings.Contains(got, "Volvió: 02/12 16:05") {
		t.Errorf("message missing Volvió line:\n%s", got)
	}
}

func TestSlack_RecoveredStillSentWhenLookupFails(t *testing.T) {
	wh := newWebhook(t, http.StatusOK, "ok")
	logs := captureLogs(t)
	st := &fakeStore{m: markedMonitor(), rowsErr: io.ErrUnexpectedEOF}

	NewSlack(st, wh.URL, testLoc).MonitorChecked(context.Background(), st.m.ID, monitor.StatusDown, monitor.StatusUp)

	bodies := wh.received()
	if len(bodies) != 1 {
		t.Fatalf("got %d messages, want 1", len(bodies))
	}
	got := payloadText(t, bodies[0])
	if strings.Contains(got, "Caído desde") || strings.Contains(got, "Duración") {
		t.Errorf("lookup failed, start must be omitted:\n%s", got)
	}
	if !strings.Contains(got, "Recuperado en prod") || !strings.Contains(got, "Volvió: 02/12 16:05") {
		t.Errorf("recovery message incomplete:\n%s", got)
	}
	if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), st.m.ID.String()) {
		t.Errorf("expected a warning with the monitor id, got: %s", logs)
	}
}

func TestSlack_DownAlertDoesNotLookUpOutageStart(t *testing.T) {
	wh := newWebhook(t, http.StatusOK, "ok")
	st := &fakeStore{m: prodMonitor()}

	NewSlack(st, wh.URL, testLoc).MonitorChecked(context.Background(), st.m.ID, monitor.StatusUp, monitor.StatusDown)

	if st.callCount() != 1 {
		t.Errorf("store calls = %d, want 1 (GetMonitor only)", st.callCount())
	}
}

func TestSlack_TimesOmittedWithoutLastCheckedAt(t *testing.T) {
	wh := newWebhook(t, http.StatusOK, "ok")
	m := prodMonitor()
	m.LastCheckedAt = pgtype.Timestamptz{}
	st := &fakeStore{m: m}

	s := NewSlack(st, wh.URL, testLoc)
	s.MonitorChecked(context.Background(), m.ID, monitor.StatusUp, monitor.StatusDown)
	s.MonitorChecked(context.Background(), m.ID, monitor.StatusDown, monitor.StatusUp)

	for _, b := range wh.received() {
		got := payloadText(t, b)
		for _, bad := range []string{"Desde:", "Volvió:", "Caído desde", "Duración"} {
			if strings.Contains(got, bad) {
				t.Errorf("message has %q without LastCheckedAt:\n%s", bad, got)
			}
		}
	}
}

// The tests below are the quiet-hours state table, one per row. The clock is
// injected: at(12, 0) is outside the 22:00-06:00 window and at(23, 0) and
// at(3, 0) are inside it.

const (
	up   = monitor.StatusUp
	down = monitor.StatusDown
)

// Row 1: down, prod, alerts on, outside the window, no mark -> send, set the mark.
func TestSlackQuiet_DownOutsideWindowSendsAndMarks(t *testing.T) {
	wh := newWebhook(t, http.StatusOK, "ok")
	st := &fakeStore{m: quietNight(prodMonitor())}

	newSlackAt(st, wh.URL, at(12, 0)).MonitorChecked(context.Background(), st.m.ID, up, down)

	if n := len(wh.received()); n != 1 {
		t.Fatalf("sent %d messages, want 1", n)
	}
	if !st.marked() || st.marks != 1 {
		t.Errorf("mark set = %v after %d writes, want set once", st.marked(), st.marks)
	}
}

// Row 2: down, inside the window, no mark -> nothing.
func TestSlackQuiet_DownInsideWindowSendsNothing(t *testing.T) {
	for name, now := range map[string]time.Time{"before midnight": at(23, 0), "after midnight": at(3, 0)} {
		t.Run(name, func(t *testing.T) {
			wh := newWebhook(t, http.StatusOK, "ok")
			st := &fakeStore{m: quietNight(prodMonitor())}

			newSlackAt(st, wh.URL, now).MonitorChecked(context.Background(), st.m.ID, up, down)

			if n := len(wh.received()); n != 0 {
				t.Errorf("sent %d messages inside the window, want 0", n)
			}
			if st.marked() || st.marks != 0 {
				t.Errorf("mark set = %v after %d writes, want untouched", st.marked(), st.marks)
			}
		})
	}
}

// Row 3: down, mark already set -> nothing (already announced), in or out of the window.
func TestSlackQuiet_DownAlreadyAnnouncedSendsNothing(t *testing.T) {
	for name, now := range map[string]time.Time{"outside window": at(12, 0), "inside window": at(23, 0)} {
		t.Run(name, func(t *testing.T) {
			wh := newWebhook(t, http.StatusOK, "ok")
			st := &fakeStore{m: quietNight(markedMonitor())}

			newSlackAt(st, wh.URL, now).MonitorChecked(context.Background(), st.m.ID, down, down)

			if n := len(wh.received()); n != 0 {
				t.Errorf("sent %d messages for an announced outage, want 0", n)
			}
			if !st.marked() || st.marks != 0 || st.clears != 0 {
				t.Errorf("mark must stay as it was (set=%v, writes=%d, clears=%d)", st.marked(), st.marks, st.clears)
			}
		})
	}
}

// Row 4: recovered, mark set, prod, alerts on -> recovery alert, clear the
// mark, even when the recovery happens inside the window.
func TestSlackQuiet_RecoveryAfterAnnouncedDownSendsAndClears(t *testing.T) {
	for name, now := range map[string]time.Time{"outside window": at(12, 0), "inside window": at(23, 0)} {
		t.Run(name, func(t *testing.T) {
			wh := newWebhook(t, http.StatusOK, "ok")
			st := &fakeStore{m: quietNight(markedMonitor()), rows: []db.ListScheduledChecksBetweenRow{
				check(at(15, 40), "up"), check(at(15, 42), "down"),
			}}

			newSlackAt(st, wh.URL, now).MonitorChecked(context.Background(), st.m.ID, down, up)

			bodies := wh.received()
			if len(bodies) != 1 {
				t.Fatalf("sent %d messages, want 1", len(bodies))
			}
			got := payloadText(t, bodies[0])
			// Same message and start-time logic as without a window.
			if !strings.Contains(got, "Recuperado en prod") || !strings.Contains(got, "Caído desde: 02/12 15:42") {
				t.Errorf("unexpected recovery message:\n%s", got)
			}
			if st.marked() {
				t.Error("mark still set after the recovery alert")
			}
		})
	}
}

// Row 5: recovered, no mark -> nothing (the outage was never announced).
func TestSlackQuiet_RecoveryWithoutMarkSendsNothing(t *testing.T) {
	wh := newWebhook(t, http.StatusOK, "ok")
	st := &fakeStore{m: quietNight(prodMonitor())}

	newSlackAt(st, wh.URL, at(12, 0)).MonitorChecked(context.Background(), st.m.ID, down, up)

	if n := len(wh.received()); n != 0 {
		t.Errorf("sent %d messages for an outage that was never announced, want 0", n)
	}
	if st.clears != 0 {
		t.Errorf("cleared the mark %d times, want 0", st.clears)
	}
}

// Row 6: alerts off or not prod -> nothing is sent; a recovery with the mark
// set still clears it, and a down never sets it.
func TestSlackQuiet_AlertsOffOrNotProdSendsNothingButClears(t *testing.T) {
	settings := map[string]func(*db.Monitor){
		"alerts off":     func(m *db.Monitor) { m.AlertsEnabled = false },
		"not prod":       func(m *db.Monitor) { m.Environment = text("qa") },
		"no environment": func(m *db.Monitor) { m.Environment = pgtype.Text{} },
	}
	for name, apply := range settings {
		t.Run(name+"/down", func(t *testing.T) {
			wh := newWebhook(t, http.StatusOK, "ok")
			m := quietNight(prodMonitor())
			apply(&m)
			st := &fakeStore{m: m}

			newSlackAt(st, wh.URL, at(12, 0)).MonitorChecked(context.Background(), m.ID, up, down)

			if n := len(wh.received()); n != 0 || st.marked() {
				t.Errorf("sent %d messages, mark set = %v; want nothing", n, st.marked())
			}
		})
		t.Run(name+"/recovery with mark", func(t *testing.T) {
			wh := newWebhook(t, http.StatusOK, "ok")
			m := quietNight(markedMonitor())
			apply(&m)
			st := &fakeStore{m: m}

			newSlackAt(st, wh.URL, at(12, 0)).MonitorChecked(context.Background(), m.ID, down, up)

			if n := len(wh.received()); n != 0 {
				t.Errorf("sent %d messages, want 0", n)
			}
			if st.marked() {
				t.Error("mark still set after the recovery")
			}
		})
	}
}

// Extra: a mark left over from a previous outage (its clearing was lost)
// must not mute the next one. The monitor was not down before this check, so
// the mark is stale.
func TestSlackQuiet_StaleMarkDoesNotMuteANewOutage(t *testing.T) {
	t.Run("outside window: announced", func(t *testing.T) {
		wh := newWebhook(t, http.StatusOK, "ok")
		st := &fakeStore{m: quietNight(markedMonitor())}

		newSlackAt(st, wh.URL, at(12, 0)).MonitorChecked(context.Background(), st.m.ID, up, down)

		if n := len(wh.received()); n != 1 {
			t.Errorf("sent %d messages, want 1", n)
		}
		if !st.marked() || !st.m.DownAlertSentAt.Time.Equal(at(12, 0)) {
			t.Errorf("mark = %+v, want a fresh mark at the send time", st.m.DownAlertSentAt)
		}
	})
	t.Run("inside window: cleared so the post-window check announces it", func(t *testing.T) {
		wh := newWebhook(t, http.StatusOK, "ok")
		st := &fakeStore{m: quietNight(markedMonitor())}

		newSlackAt(st, wh.URL, at(23, 0)).MonitorChecked(context.Background(), st.m.ID, up, down)

		if n := len(wh.received()); n != 0 || st.marked() {
			t.Errorf("sent %d messages, mark set = %v; want nothing sent and no mark", n, st.marked())
		}
		newSlackAt(st, wh.URL, at(6, 0)).MonitorChecked(context.Background(), st.m.ID, down, down)
		if n := len(wh.received()); n != 1 {
			t.Errorf("sent %d messages after the window, want 1", n)
		}
	})
}

// Extra: the whole night. An outage inside the window sends nothing, the
// first check after it announces the outage once, and the recovery follows.
func TestSlackQuiet_OutageSpanningTheWindowEnd(t *testing.T) {
	wh := newWebhook(t, http.StatusOK, "ok")
	st := &fakeStore{m: quietNight(prodMonitor()), rows: []db.ListScheduledChecksBetweenRow{
		check(at(21, 58), "up"), check(at(22, 0), "down"), check(at(5, 59), "down"),
	}}
	ctx := context.Background()
	id := st.m.ID

	newSlackAt(st, wh.URL, at(22, 0)).MonitorChecked(ctx, id, up, down)  // goes down inside
	newSlackAt(st, wh.URL, at(3, 0)).MonitorChecked(ctx, id, down, down) // still down inside
	if n := len(wh.received()); n != 0 {
		t.Fatalf("sent %d messages inside the window, want 0", n)
	}

	newSlackAt(st, wh.URL, at(6, 0)).MonitorChecked(ctx, id, down, down) // first check outside
	newSlackAt(st, wh.URL, at(6, 2)).MonitorChecked(ctx, id, down, down) // announced already
	if n := len(wh.received()); n != 1 {
		t.Fatalf("sent %d messages after the window, want exactly 1", n)
	}
	got := payloadText(t, wh.received()[0])
	if !strings.Contains(got, "Caído en prod") || !strings.Contains(got, "Desde: 02/12 22:00") {
		t.Errorf("delayed down alert should say when the outage began:\n%s", got)
	}

	newSlackAt(st, wh.URL, at(7, 0)).MonitorChecked(ctx, id, down, up)
	if n := len(wh.received()); n != 2 || st.marked() {
		t.Errorf("after recovery: %d messages, mark set = %v; want 2 and cleared", n, st.marked())
	}
}

// Extra: a delayed down alert whose start can't be told omits the line
// instead of showing this check's time as if it were the start.
func TestSlackQuiet_DelayedDownAlertWithUnknownStartOmitsDesde(t *testing.T) {
	wh := newWebhook(t, http.StatusOK, "ok")
	st := &fakeStore{m: quietNight(prodMonitor()), rowsErr: io.ErrUnexpectedEOF}
	captureLogs(t)

	newSlackAt(st, wh.URL, at(12, 0)).MonitorChecked(context.Background(), st.m.ID, down, down)

	got := payloadText(t, wh.received()[0])
	if strings.Contains(got, "Desde:") {
		t.Errorf("start unknown, Desde must be omitted:\n%s", got)
	}
}

// Extra: "best effort, no retries". A failed post still leaves the mark set,
// but a failed mark write skips the post so the next check tries again.
func TestSlackQuiet_MarkIsSetEvenWhenThePostFails(t *testing.T) {
	wh := newWebhook(t, http.StatusInternalServerError, "boom")
	captureLogs(t)
	st := &fakeStore{m: prodMonitor()}

	newSlackAt(st, wh.URL, at(12, 0)).MonitorChecked(context.Background(), st.m.ID, up, down)

	if !st.marked() {
		t.Error("mark not set after a failed post")
	}
}

func TestSlackQuiet_FailedMarkWriteSkipsThePost(t *testing.T) {
	wh := newWebhook(t, http.StatusOK, "ok")
	logs := captureLogs(t)
	st := &fakeStore{m: prodMonitor(), markErr: io.ErrUnexpectedEOF}

	newSlackAt(st, wh.URL, at(12, 0)).MonitorChecked(context.Background(), st.m.ID, up, down)

	if n := len(wh.received()); n != 0 {
		t.Errorf("sent %d messages without a recorded mark, want 0", n)
	}
	if !strings.Contains(logs.String(), "level=WARN") {
		t.Errorf("expected a warning, got: %s", logs)
	}
}
