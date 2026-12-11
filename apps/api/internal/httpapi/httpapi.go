// Package httpapi exposes the monitor management HTTP API over the
// stdlib net/http ServeMux (Go 1.22+ method/path patterns).
package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"apimonitory/internal/events"
	"apimonitory/internal/monitor"
	"apimonitory/internal/store"
	"apimonitory/internal/store/db"
)

// Store is the subset of the persistence layer the HTTP API needs. It is
// satisfied by *store.Store; tests use an in-memory fake so they don't
// depend on Postgres.
type Store interface {
	CreateMonitor(ctx context.Context, name, description, url string, labels store.MonitorLabels, alertsEnabled bool, expectedStatus *int, alertsQuiet *monitor.QuietWindow) (db.Monitor, error)
	ListMonitors(ctx context.Context) ([]db.Monitor, error)
	GetMonitor(ctx context.Context, id uuid.UUID) (db.Monitor, error)
	UpdateMonitorDetails(ctx context.Context, id uuid.UUID, name, description string, labels store.MonitorLabels, alertsEnabled bool, expectedStatus *int, alertsQuiet *monitor.QuietWindow) (db.Monitor, error)
	AssignServiceCompany(ctx context.Context, service, company string) (int64, error)
	DeleteMonitor(ctx context.Context, id uuid.UUID) error
	ListDailyStatsSince(ctx context.Context, id uuid.UUID, since time.Time) ([]db.DailyStat, error)
	ListAllDailyStatsSince(ctx context.Context, since time.Time) ([]db.DailyStat, error)
	ListScheduledChecksBetween(ctx context.Context, id uuid.UUID, from, to time.Time) ([]db.ListScheduledChecksBetweenRow, error)
	ListCheckBuckets(ctx context.Context, ids []uuid.UUID, from, to time.Time, bucketSeconds int) ([]db.ListCheckBucketsRow, error)
}

// Scheduler is the subset of the scheduler the HTTP API needs to trigger
// and observe manual checks. It is satisfied by *scheduler.Scheduler.
type Scheduler interface {
	RunManualCheck(ctx context.Context, id uuid.UUID) (db.Monitor, error)
	IsChecking(id uuid.UUID) bool
}

const defaultHistoryDays = 90

// recentHistoryDays is how many trailing days of history a "recent" list
// response or an SSE event carries, instead of the full defaultHistoryDays:
// a past day's daily_stats row never changes once its day ends (in
// APP_TIMEZONE), so only the last recentHistoryDays days can still change
// between polls/events. 2 (not 1) covers the day-rollover window: a check
// imputed just before midnight can still complete just after it, so
// yesterday's row can keep changing into the first moments of today.
const recentHistoryDays = 2

// api holds the handlers' dependencies.
type api struct {
	store        Store
	scheduler    Scheduler
	bgCtx        context.Context // base context for fire-and-forget background checks
	interval     time.Duration
	loc          *time.Location
	token        string
	hub          *events.Hub
	sseHeartbeat time.Duration
	maxGap       time.Duration
	commit       string           // build identity, reported by /healthz
	build        string           // unique release id, reported by /healthz
	now          func() time.Time // clock for time-window endpoints; a seam so tests can pin "now"
}

// New builds the API routes on a fresh http.ServeMux. bgCtx is used as the
// base context for checks triggered in the background (POST
// /api/monitors/check); it should be canceled on shutdown so those checks
// abort cleanly. token is the shared secret required (as "Authorization:
// Bearer <token>") on every /api/* route except /healthz: without it,
// anyone with network access to the port could delete monitors (cascading,
// irreversible) or create ones that get probed on a schedule. hub feeds
// GET /api/events; sseHeartbeat is how often that route sends a keep-alive
// comment to hold the connection open through an idle-timeout proxy. maxGap
// is how far apart two scheduled checks can be before handleIncidents treats
// the gap itself as ending a down/degraded run (see main.go for how it's
// computed). commit and build identify the binary (git commit, unique
// release id) and are reported by GET /healthz so a deploy can confirm
// which one is live.
func New(s Store, sched Scheduler, bgCtx context.Context, interval time.Duration, loc *time.Location, token string, hub *events.Hub, sseHeartbeat time.Duration, maxGap time.Duration, commit string, build string) *http.ServeMux {
	a := &api{
		store:        s,
		scheduler:    sched,
		bgCtx:        bgCtx,
		interval:     interval,
		loc:          loc,
		token:        token,
		hub:          hub,
		sseHeartbeat: sseHeartbeat,
		maxGap:       maxGap,
		commit:       commit,
		build:        build,
		now:          time.Now,
	}
	return a.routes()
}

// routes registers every route on a fresh mux. It is separate from New so
// tests can build an api with their own clock.
func (a *api) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.handleHealthz)
	mux.Handle("GET /api/monitors", a.requireToken(a.handleListMonitors))
	mux.Handle("GET /api/events", a.requireToken(a.handleEvents))
	// A literal segment wins over {id} in the mux, so "latency" is never
	// parsed as a monitor id.
	mux.Handle("GET /api/monitors/latency", a.requireToken(a.handleLatency))
	mux.Handle("POST /api/monitors", a.requireToken(a.handleCreateMonitor))
	mux.Handle("POST /api/monitors/check", a.requireToken(a.handleCheckAllMonitors))
	mux.Handle("PATCH /api/monitors/{id}", a.requireToken(a.handleUpdateMonitor))
	mux.Handle("DELETE /api/monitors/{id}", a.requireToken(a.handleDeleteMonitor))
	mux.Handle("PATCH /api/services/company", a.requireToken(a.handleAssignServiceCompany))
	mux.Handle("POST /api/monitors/{id}/check", a.requireToken(a.handleCheckMonitor))
	mux.Handle("GET /api/monitors/{id}/incidents", a.requireToken(a.handleIncidents))
	// Catches any /api/* request that didn't match a route above, so it
	// never falls through to the SPA handler mounted at "/" and returns
	// index.html for a typo'd or unsupported API path.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "Recurso no encontrado")
	})

	return mux
}

// requireToken rejects any request whose "Authorization: Bearer <token>"
// header doesn't match the configured shared secret, using a constant-time
// comparison so response timing can't be used to guess the token.
func (a *api) requireToken(next http.HandlerFunc) http.Handler {
	const prefix = "Bearer "
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("Authorization")
		if !strings.HasPrefix(got, prefix) ||
			subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(got, prefix)), []byte(a.token)) != 1 {
			writeError(w, http.StatusUnauthorized, "Token de autenticación inválido o ausente")
			return
		}
		next(w, r)
	})
}

func (a *api) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "commit": a.commit, "build": a.build})
}

type monitorsResponse struct {
	IntervalSeconds int               `json:"intervalSeconds"`
	Days            int               `json:"days"`
	History         string            `json:"history"`
	Monitors        []monitorResponse `json:"monitors"`
}

type monitorResponse struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Description   string  `json:"description"`
	URL           string  `json:"url"`
	Service       *string `json:"service"`
	Company       *string `json:"company"`
	Kind          string  `json:"kind"`
	Environment   *string `json:"environment"`
	AlertsEnabled bool    `json:"alertsEnabled"`
	// ExpectedStatus is the one HTTP status that counts as up; null means any 2xx.
	ExpectedStatus *int `json:"expectedStatus"`
	// AlertsQuiet is the daily window with no Slack alerts; null means none.
	AlertsQuiet   *quietWindowJSON `json:"alertsQuiet"`
	Status        string           `json:"status"`
	Checking      bool             `json:"checking"`
	LastCheck     *lastCheck       `json:"lastCheck"`
	Commit        *string          `json:"commit"`
	UptimePercent *float64         `json:"uptimePercent"`
	History       []historyDay     `json:"history"`
}

type lastCheck struct {
	At         string `json:"at"`
	HTTPStatus int    `json:"httpStatus"`
	LatencyMs  int    `json:"latencyMs"`
	ErrorKind  string `json:"errorKind"`
}

type historyDay struct {
	Date            string  `json:"date"`
	State           string  `json:"state"`
	DownMinutes     float64 `json:"downMinutes"`
	DegradedMinutes float64 `json:"degradedMinutes"`
	Checks          int     `json:"checks"`
	Fails           int     `json:"fails"`
}

func (a *api) handleListMonitors(w http.ResponseWriter, r *http.Request) {
	days := defaultHistoryDays
	if raw := r.URL.Query().Get("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || (n != 30 && n != 60 && n != 90) {
			writeError(w, http.StatusBadRequest, "El parámetro days debe ser 30, 60 o 90")
			return
		}
		days = n
	}

	history := "full"
	if raw := r.URL.Query().Get("history"); raw != "" {
		if raw != "full" && raw != "recent" {
			writeError(w, http.StatusBadRequest, "El parámetro history debe ser full o recent")
			return
		}
		history = raw
	}

	monitors, err := a.store.ListMonitors(r.Context())
	if err != nil {
		writeInternalError(w, err)
		return
	}

	today := time.Now().In(a.loc)
	since := today.AddDate(0, 0, -(days - 1))

	// One query for every monitor's history instead of one query per
	// monitor: this endpoint is polled every few seconds by every open
	// dashboard tab, so its query count can't grow with monitor count.
	allStats, err := a.store.ListAllDailyStatsSince(r.Context(), since)
	if err != nil {
		writeInternalError(w, err)
		return
	}
	statsByMonitor := make(map[uuid.UUID][]db.DailyStat, len(monitors))
	for _, s := range allStats {
		statsByMonitor[s.MonitorID] = append(statsByMonitor[s.MonitorID], s)
	}

	resp := monitorsResponse{
		IntervalSeconds: int(a.interval.Seconds()),
		Days:            days,
		History:         history,
		Monitors:        make([]monitorResponse, 0, len(monitors)),
	}
	for _, m := range monitors {
		mr := buildMonitorResponseFromStats(m, days, today, statsByMonitor[m.ID], a.scheduler.IsChecking(m.ID))
		if history == "recent" {
			mr = trimToRecentHistory(mr)
		}
		resp.Monitors = append(resp.Monitors, mr)
	}

	writeJSON(w, http.StatusOK, resp)
}

type createMonitorRequest struct {
	Name        string  `json:"name"`
	URL         string  `json:"url"`
	Description string  `json:"description"`
	Service     *string `json:"service"`
	Company     *string `json:"company"`
	Kind        *string `json:"kind"`
	Environment *string `json:"environment"`
	// AlertsEnabled: absent (or null) means true.
	AlertsEnabled *bool `json:"alertsEnabled"`
	// ExpectedStatus: absent (or null) means any 2xx counts as up.
	ExpectedStatus *int `json:"expectedStatus"`
	// AlertsQuiet: absent (or null) means no quiet window.
	AlertsQuiet *quietWindowJSON `json:"alertsQuiet"`
}

// quietWindowJSON is a quiet window on the wire: "HH:MM" wall-clock times in
// the server's timezone.
type quietWindowJSON struct {
	From string `json:"from"`
	To   string `json:"to"`
}

const (
	errQuietFormat = "La franja sin avisos necesita hora de inicio y de fin, con formato HH:MM"
	errQuietEqual  = "La franja sin avisos no puede empezar y terminar a la misma hora"
)

// parseQuietWindow validates a quiet window from a request body (nil meaning
// none). It returns the Spanish message to send with a 400, or "" when the
// window is valid.
func parseQuietWindow(q *quietWindowJSON) (*monitor.QuietWindow, string) {
	if q == nil {
		return nil, ""
	}
	from, okFrom := monitor.ParseClock(q.From)
	to, okTo := monitor.ParseClock(q.To)
	if !okFrom || !okTo {
		return nil, errQuietFormat
	}
	w, err := monitor.NewQuietWindow(from, to)
	if err != nil {
		return nil, errQuietEqual
	}
	return &w, ""
}

// quietWindowOf returns the stored quiet window as wire JSON, or nil when the
// monitor has none.
func quietWindowOf(m db.Monitor) *quietWindowJSON {
	if !m.AlertsQuietFrom.Valid || !m.AlertsQuietTo.Valid {
		return nil
	}
	return &quietWindowJSON{
		From: monitor.FormatClock(int(m.AlertsQuietFrom.Int16)),
		To:   monitor.FormatClock(int(m.AlertsQuietTo.Int16)),
	}
}

// errExpectedStatusRange is the 400 message for an expected status that is
// not a final response code a probe can observe. 3xx is excluded because the
// probe's HTTP client follows redirects, and 1xx because it is never final.
const errExpectedStatusRange = "El código esperado debe estar entre 200 y 299 o entre 400 y 599"

// validExpectedStatus reports whether v (nil meaning "any 2xx") is acceptable.
func validExpectedStatus(v *int) bool {
	return v == nil || (*v >= 200 && *v <= 299) || (*v >= 400 && *v <= 599)
}

// maxServiceLength caps a monitor's service name and company, in characters
// (not bytes, so accented names get the same room as plain ones).
const maxServiceLength = 80

// errCompanyTooLong is the 400 message for a company over maxServiceLength.
const errCompanyTooLong = "La empresa no puede superar los 80 caracteres"

// validateLabels checks already-normalized labels (service trimmed, absent
// or null values turned into "") and returns the Spanish message to send
// with a 400, or "" when they are all valid.
func validateLabels(l store.MonitorLabels) string {
	if utf8.RuneCountInString(l.Service) > maxServiceLength {
		return "El servicio no puede superar los 80 caracteres"
	}
	if utf8.RuneCountInString(l.Company) > maxServiceLength {
		return errCompanyTooLong
	}
	if l.Kind != "front" && l.Kind != "api" {
		return "El tipo debe ser front o api"
	}
	switch l.Environment {
	case "", "dev", "qa", "prepro", "prod":
	default:
		return "El ambiente debe ser dev, qa, prepro o prod"
	}
	return ""
}

// labelsOf returns m's current labels, as validateLabels expects them.
func labelsOf(m db.Monitor) store.MonitorLabels {
	return store.MonitorLabels{
		Service:     m.Service.String,
		Company:     m.Company.String,
		Kind:        m.Kind,
		Environment: m.Environment.String,
	}
}

func (a *api) handleCreateMonitor(w http.ResponseWriter, r *http.Request) {
	var req createMonitorRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "El cuerpo de la solicitud no es JSON válido")
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 100 {
		writeError(w, http.StatusBadRequest, "Ingresa un nombre para el monitor")
		return
	}
	if !isValidMonitorURL(req.URL) {
		writeError(w, http.StatusBadRequest, "Ingresa una URL válida (http o https)")
		return
	}

	// Absent or null labels fall back to no service, kind "api" and no
	// environment.
	labels := store.MonitorLabels{Kind: "api"}
	if req.Service != nil {
		labels.Service = strings.TrimSpace(*req.Service)
	}
	if req.Company != nil {
		labels.Company = strings.TrimSpace(*req.Company)
	}
	if req.Kind != nil {
		labels.Kind = *req.Kind
	}
	if req.Environment != nil {
		labels.Environment = *req.Environment
	}
	if msg := validateLabels(labels); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	// Absent or null means alerts on; pass it explicitly rather than relying
	// on the column default.
	alertsEnabled := true
	if req.AlertsEnabled != nil {
		alertsEnabled = *req.AlertsEnabled
	}

	if !validExpectedStatus(req.ExpectedStatus) {
		writeError(w, http.StatusBadRequest, errExpectedStatusRange)
		return
	}

	alertsQuiet, msg := parseQuietWindow(req.AlertsQuiet)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	created, err := a.store.CreateMonitor(r.Context(), name, req.Description, req.URL, labels, alertsEnabled, req.ExpectedStatus, alertsQuiet)
	if err != nil {
		writeInternalError(w, err)
		return
	}

	// Start the first check in the background so the 201 does not wait for a
	// slow or failing URL (timeout plus retry can take ~20 s). The result
	// reaches the browser through the SSE monitor event.
	id := created.ID
	go func() {
		if _, err := a.scheduler.RunManualCheck(a.bgCtx, id); err != nil {
			slog.Warn("httpapi: initial check failed", "monitor_id", id, "error", err)
		}
	}()

	mr, err := a.buildMonitorResponse(r.Context(), created, defaultHistoryDays)
	if err != nil {
		writeInternalError(w, err)
		return
	}
	// The goroutine may not have claimed the scheduler's in-flight guard yet,
	// so IsChecking can still say false; the card must show "Verificando".
	mr.Checking = true

	writeJSON(w, http.StatusCreated, mr)
}

type updateMonitorRequest struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Service     optionalString `json:"service"`
	Company     optionalString `json:"company"`
	Kind        optionalString `json:"kind"`
	Environment optionalString `json:"environment"`
	// AlertsEnabled: absent (or null) keeps the stored value.
	AlertsEnabled *bool `json:"alertsEnabled"`
	// ExpectedStatus: absent keeps the stored value, null clears it (any 2xx).
	ExpectedStatus optionalInt `json:"expectedStatus"`
	// AlertsQuiet: absent keeps the stored window, null clears it.
	AlertsQuiet optionalQuietWindow `json:"alertsQuiet"`
}

// optionalString is a PATCH body field that tells an absent field (Set is
// false: keep the stored value) apart from an explicit null (Set is true and
// Value is nil: clear it). encoding/json calls UnmarshalJSON only for fields
// present in the body, including when their value is null.
type optionalString struct {
	Set   bool
	Value *string
}

func (o *optionalString) UnmarshalJSON(data []byte) error {
	o.Set = true
	return json.Unmarshal(data, &o.Value)
}

// apply returns current when the field was absent, "" when it was null, and
// the sent value otherwise.
func (o optionalString) apply(current string) string {
	if !o.Set {
		return current
	}
	if o.Value == nil {
		return ""
	}
	return *o.Value
}

// optionalInt is optionalString's counterpart for numbers: Set is false for
// an absent field, and true with a nil Value for an explicit null.
type optionalInt struct {
	Set   bool
	Value *int
}

func (o *optionalInt) UnmarshalJSON(data []byte) error {
	o.Set = true
	return json.Unmarshal(data, &o.Value)
}

// optionalQuietWindow is optionalString's counterpart for the quiet window.
type optionalQuietWindow struct {
	Set   bool
	Value *quietWindowJSON
}

func (o *optionalQuietWindow) UnmarshalJSON(data []byte) error {
	o.Set = true
	return json.Unmarshal(data, &o.Value)
}

// apply returns current when the field was absent, nil when it was null, and
// the sent value otherwise.
func (o optionalQuietWindow) apply(current *quietWindowJSON) *quietWindowJSON {
	if !o.Set {
		return current
	}
	return o.Value
}

// apply returns current when the field was absent, nil when it was null, and
// the sent value otherwise.
func (o optionalInt) apply(current *int) *int {
	if !o.Set {
		return current
	}
	return o.Value
}

// handleUpdateMonitor renames a monitor, changes its description and sets
// any of its labels (service, company, kind, environment) and its expected
// status and quiet window present in the body; a field absent from the body
// keeps its stored value. Its URL is deliberately not editable here (see Store.UpdateMonitorDetails).
func (a *api) handleUpdateMonitor(w http.ResponseWriter, r *http.Request) {
	id, ok := parseMonitorID(w, r)
	if !ok {
		return
	}

	var req updateMonitorRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "El cuerpo de la solicitud no es JSON válido")
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 100 {
		writeError(w, http.StatusBadRequest, "Ingresa un nombre para el monitor")
		return
	}

	current, err := a.store.GetMonitor(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "El monitor no existe")
			return
		}
		writeInternalError(w, err)
		return
	}
	labels := labelsOf(current)
	labels.Service = strings.TrimSpace(req.Service.apply(labels.Service))
	labels.Company = strings.TrimSpace(req.Company.apply(labels.Company))
	labels.Kind = req.Kind.apply(labels.Kind)
	labels.Environment = req.Environment.apply(labels.Environment)
	if msg := validateLabels(labels); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	alertsEnabled := current.AlertsEnabled
	if req.AlertsEnabled != nil {
		alertsEnabled = *req.AlertsEnabled
	}

	var currentExpected *int
	if current.ExpectedStatus.Valid {
		v := int(current.ExpectedStatus.Int32)
		currentExpected = &v
	}
	expectedStatus := req.ExpectedStatus.apply(currentExpected)
	if !validExpectedStatus(expectedStatus) {
		writeError(w, http.StatusBadRequest, errExpectedStatusRange)
		return
	}

	alertsQuiet, msg := parseQuietWindow(req.AlertsQuiet.apply(quietWindowOf(current)))
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	m, err := a.store.UpdateMonitorDetails(r.Context(), id, name, req.Description, labels, alertsEnabled, expectedStatus, alertsQuiet)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "El monitor no existe")
			return
		}
		writeInternalError(w, err)
		return
	}

	mr, err := a.buildMonitorResponse(r.Context(), m, defaultHistoryDays)
	if err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, mr)
}

type assignServiceCompanyRequest struct {
	Service string  `json:"service"`
	Company *string `json:"company"`
}

type assignServiceCompanyResponse struct {
	Service string  `json:"service"`
	Company *string `json:"company"`
	Updated int64   `json:"updated"`
}

// handleAssignServiceCompany sets (or, with an empty or null company,
// clears) the company label on every monitor of one service.
func (a *api) handleAssignServiceCompany(w http.ResponseWriter, r *http.Request) {
	var req assignServiceCompanyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "El cuerpo de la solicitud no es JSON válido")
		return
	}

	service := strings.TrimSpace(req.Service)
	if service == "" {
		writeError(w, http.StatusBadRequest, "Ingresa el servicio")
		return
	}
	company := ""
	if req.Company != nil {
		company = strings.TrimSpace(*req.Company)
	}
	if utf8.RuneCountInString(company) > maxServiceLength {
		writeError(w, http.StatusBadRequest, errCompanyTooLong)
		return
	}

	updated, err := a.store.AssignServiceCompany(r.Context(), service, company)
	if err != nil {
		writeInternalError(w, err)
		return
	}
	if updated == 0 {
		writeError(w, http.StatusNotFound, "No hay monitores en ese servicio")
		return
	}

	resp := assignServiceCompanyResponse{Service: service, Updated: updated}
	if company != "" {
		resp.Company = &company
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *api) handleDeleteMonitor(w http.ResponseWriter, r *http.Request) {
	id, ok := parseMonitorID(w, r)
	if !ok {
		return
	}

	if err := a.store.DeleteMonitor(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "El monitor no existe")
			return
		}
		writeInternalError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleCheckMonitor(w http.ResponseWriter, r *http.Request) {
	id, ok := parseMonitorID(w, r)
	if !ok {
		return
	}

	m, err := a.scheduler.RunManualCheck(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "El monitor no existe")
			return
		}
		writeInternalError(w, err)
		return
	}

	mr, err := a.buildMonitorResponse(r.Context(), m, defaultHistoryDays)
	if err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, mr)
}

func (a *api) handleCheckAllMonitors(w http.ResponseWriter, r *http.Request) {
	monitors, err := a.store.ListMonitors(r.Context())
	if err != nil {
		writeInternalError(w, err)
		return
	}

	for _, m := range monitors {
		id := m.ID
		go func() {
			if _, err := a.scheduler.RunManualCheck(a.bgCtx, id); err != nil {
				slog.Warn("httpapi: background check failed", "monitor_id", id, "error", err)
			}
		}()
	}

	writeJSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
}

// buildMonitorResponse assembles the public JSON shape for a monitor,
// including its uptime percentage and per-day history for the last days
// days (oldest first), filling in gaps with "none" days.
func (a *api) buildMonitorResponse(ctx context.Context, m db.Monitor, days int) (monitorResponse, error) {
	today := time.Now().In(a.loc)
	since := today.AddDate(0, 0, -(days - 1))

	stats, err := a.store.ListDailyStatsSince(ctx, m.ID, since)
	if err != nil {
		return monitorResponse{}, err
	}
	return buildMonitorResponseFromStats(m, days, today, stats, a.scheduler.IsChecking(m.ID)), nil
}

// buildMonitorResponseFromStats does the actual assembly: it's pure (no I/O,
// no dependency on *api), so buildMonitorResponse (one monitor, its own
// query), handleListMonitors (every monitor, one shared batched query) and
// Publisher.MonitorChecked (after a check completes, for the SSE hub) can
// all use it. checking is passed in rather than read from a Scheduler here
// on purpose: Publisher has no Scheduler to ask (see events.go), and always
// means "false" for it anyway, since a MonitorChecked event by definition
// means a check just finished.
func buildMonitorResponseFromStats(m db.Monitor, days int, today time.Time, stats []db.DailyStat, checking bool) monitorResponse {
	resp := monitorResponse{
		ID:          m.ID.String(),
		Name:        m.Name,
		Description: m.Description,
		URL:         m.Url,
		Kind:        m.Kind,
		Status:      m.Status,
		Checking:    checking,
	}
	resp.AlertsEnabled = m.AlertsEnabled
	resp.AlertsQuiet = quietWindowOf(m)
	if m.ExpectedStatus.Valid {
		v := int(m.ExpectedStatus.Int32)
		resp.ExpectedStatus = &v
	}
	if m.Service.Valid {
		resp.Service = &m.Service.String
	}
	if m.Company.Valid {
		resp.Company = &m.Company.String
	}
	if m.Environment.Valid {
		resp.Environment = &m.Environment.String
	}

	if m.LastCheckedAt.Valid {
		resp.LastCheck = &lastCheck{
			At:         m.LastCheckedAt.Time.Format(time.RFC3339),
			HTTPStatus: int(m.LastHttpStatus.Int32),
			LatencyMs:  int(m.LastLatencyMs.Int32),
			ErrorKind:  m.LastErrorKind.String,
		}
	}
	if m.LastCommit.Valid {
		resp.Commit = &m.LastCommit.String
	}

	byDate := make(map[string]db.DailyStat, len(stats))
	for _, s := range stats {
		// Day is a date-only value stored/read as midnight UTC; format it
		// directly without reinterpreting in another location, or the
		// calendar date would shift by a day.
		byDate[s.Day.Time.Format("2006-01-02")] = s
	}

	var totalDown, totalDegraded, daysWithData int
	history := make([]historyDay, 0, days)
	for i := days - 1; i >= 0; i-- {
		dateStr := today.AddDate(0, 0, -i).Format("2006-01-02")
		s, ok := byDate[dateStr]
		if !ok {
			history = append(history, historyDay{Date: dateStr, State: string(monitor.DayNone)})
			continue
		}

		state := monitor.DayStatus(int(s.DownSeconds), int(s.DegradedSeconds), int(s.Checks))
		history = append(history, historyDay{
			Date:            dateStr,
			State:           string(state),
			DownMinutes:     float64(s.DownSeconds) / 60,
			DegradedMinutes: float64(s.DegradedSeconds) / 60,
			Checks:          int(s.Checks),
			Fails:           int(s.Fails),
		})
		totalDown += int(s.DownSeconds)
		totalDegraded += int(s.DegradedSeconds)
		daysWithData++
	}

	resp.UptimePercent = monitor.Uptime(totalDown, totalDegraded, daysWithData)
	resp.History = history

	return resp
}

// trimToRecentHistory keeps only the last recentHistoryDays entries of mr's
// History (already built oldest-first, with "today" anchored to the app's
// configured timezone), so a `history=recent` list response or an SSE event
// carries only the days that can still change. uptimePercent is left as-is:
// it was already computed over the full window the caller requested.
func trimToRecentHistory(mr monitorResponse) monitorResponse {
	if len(mr.History) > recentHistoryDays {
		mr.History = mr.History[len(mr.History)-recentHistoryDays:]
	}
	return mr
}

func parseMonitorID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "El id no es un UUID válido")
		return uuid.UUID{}, false
	}
	return id, true
}

func isValidMonitorURL(raw string) bool {
	u, err := url.ParseRequestURI(raw)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeInternalError(w http.ResponseWriter, err error) {
	slog.Warn("httpapi: internal error", "error", err)
	writeError(w, http.StatusInternalServerError, "Ocurrió un error interno")
}
