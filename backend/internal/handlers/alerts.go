package handlers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"backend/internal/alerts"
	"backend/internal/apierror"
	"backend/internal/logging"
	"backend/internal/market"
	"backend/internal/security"
	"backend/internal/store"
)

// URLParamAlertID is the chi route parameter holding an alert id.
const URLParamAlertID = "alertID"

// Limits of the alert routes.
const (
	defaultEventLimit       = 50
	maxEventLimit           = alerts.MaxEventsPerUser
	maxAlertStreamsPerUser  = 6
	maxAlertStreamsTotal    = 200
	eventAlertStreamEnded   = "alerts.client_stream_ended"
	alertStreamEventName    = "alert"
	alertStreamConnectedMsg = ": connected\n\n"
	fieldMetric             = "metric"
)

// AlertsHandler serves the alerts of the signed-in user under /api/v1/alerts. Every query is
// scoped to the user from the session (object-level authorization).
type AlertsHandler struct {
	store   *store.Store
	market  symbolCatalog
	engine  *alerts.Engine
	broker  *alerts.Broker
	logger  *logging.Logger
	streams *streamLimiter
	limit   int
	// recorded tells whether a base asset's derivatives are recorded; nil: none are.
	recorded alerts.RecordedAssets
}

// symbolCatalog checks that an alert's symbol exists (market.Markets: crypto pairs and, with
// stock keys, US stocks).
type symbolCatalog interface {
	Symbol(ctx context.Context, symbol string) (market.SymbolInfo, error)
}

// NewAlertsHandler returns the alerts handler.
func NewAlertsHandler(st *store.Store, markets symbolCatalog, engine *alerts.Engine, broker *alerts.Broker, logger *logging.Logger) *AlertsHandler {
	return &AlertsHandler{
		store:   st,
		market:  markets,
		engine:  engine,
		broker:  broker,
		logger:  logger,
		streams: newStreamLimiterWith(maxAlertStreamsPerUser, maxAlertStreamsTotal),
		limit:   alerts.MaxAlertsPerUser,
	}
}

// WithDerivatives lets users create alerts on the derivatives figures of the base assets recorded
// reports as recorded.
func (h *AlertsHandler) WithDerivatives(recorded alerts.RecordedAssets) *AlertsHandler {
	h.recorded = recorded
	return h
}

// List returns all alerts of the user, newest first.
func (h *AlertsHandler) List(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	rows, err := h.store.Queries().ListAlerts(r.Context(), principal.UserID)
	if err != nil {
		h.internalError(w, r, "list alerts", err)
		return
	}
	items := make([]alerts.Alert, 0, len(rows))
	for _, row := range rows {
		items = append(items, alerts.FromRow(row))
	}
	writeJSON(w, r, h.logger, http.StatusOK, map[string]any{"items": items})
}

// Create stores a new active alert on a symbol of the catalog; one on a derivatives figure only for
// a crypto pair whose base asset is recorded.
func (h *AlertsHandler) Create(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	var input alerts.CreateInput
	if !decodeJSON(w, r, h.logger, &input) {
		return
	}
	input.Normalize()
	issues := input.Validate()
	if !market.ValidSymbolFormat(input.Symbol) {
		issues = append(issues, apierror.FieldIssue{Field: fieldSymbol, Code: security.IssueInvalidValue})
	}
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	info, err := h.market.Symbol(r.Context(), input.Symbol)
	if err != nil {
		if errors.Is(err, market.ErrUnknownSymbol) {
			rejectFields(w, r, h.logger, []apierror.FieldIssue{{Field: fieldSymbol, Code: security.IssueInvalidValue}})
			return
		}
		logInternalError(h.logger, r, "check alert symbol", err)
		apierror.Write(w, r, http.StatusServiceUnavailable, apierror.CodeMarketUnavailable, "Market data is temporarily unavailable.")
		return
	}
	if alerts.WatchesDerivatives(input.Metric) && (info.AssetClass != market.AssetClassCrypto || h.recorded == nil || !h.recorded.Records(info.Base)) {
		rejectFields(w, r, h.logger, []apierror.FieldIssue{{Field: fieldMetric, Code: security.IssueInvalidValue}})
		return
	}
	count, err := h.store.Queries().CountAlerts(r.Context(), principal.UserID)
	if err != nil {
		h.internalError(w, r, "count alerts", err)
		return
	}
	if count >= h.limit {
		reject(w, r, h.logger, http.StatusConflict, apierror.CodeAlertLimit, "The maximum number of alerts is reached.")
		return
	}
	row, err := h.store.Queries().CreateAlert(r.Context(), principal.UserID, store.NewAlert{
		Symbol: input.Symbol, Metric: input.Metric, Condition: input.Condition, Price: input.Price, Frequency: input.Frequency, Message: input.Message,
	})
	if err != nil {
		h.internalError(w, r, "create alert", err)
		return
	}
	h.engine.Refresh()
	writeJSON(w, r, h.logger, http.StatusCreated, alerts.FromRow(row))
}

// Update changes, pauses or resumes one alert.
func (h *AlertsHandler) Update(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	id, ok := h.alertID(w, r)
	if !ok {
		return
	}
	var input alerts.UpdateInput
	if !decodeJSON(w, r, h.logger, &input) {
		return
	}
	// The level's range depends on what the alert watches, which cannot change.
	current, err := h.store.Queries().GetAlert(r.Context(), principal.UserID, id)
	if errors.Is(err, store.ErrNotFound) {
		h.notFound(w, r)
		return
	}
	if err != nil {
		h.internalError(w, r, "get alert", err)
		return
	}
	if issues := input.Validate(current.Metric); len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	row, err := h.store.Queries().UpdateAlert(r.Context(), principal.UserID, id, input.Changes())
	if errors.Is(err, store.ErrNotFound) {
		h.notFound(w, r)
		return
	}
	if err != nil {
		h.internalError(w, r, "update alert", err)
		return
	}
	h.engine.Refresh()
	writeJSON(w, r, h.logger, http.StatusOK, alerts.FromRow(row))
}

// Delete removes one alert; its log entries stay.
func (h *AlertsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	id, ok := h.alertID(w, r)
	if !ok {
		return
	}
	err := h.store.Queries().DeleteAlert(r.Context(), principal.UserID, id)
	if errors.Is(err, store.ErrNotFound) {
		h.notFound(w, r)
		return
	}
	if err != nil {
		h.internalError(w, r, "delete alert", err)
		return
	}
	h.engine.Refresh()
	w.WriteHeader(http.StatusNoContent)
}

// Events returns the newest log entries and the number of unseen ones.
func (h *AlertsHandler) Events(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	limit, issues := queryInt(r, fieldLimit, defaultEventLimit, 1, maxEventLimit)
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	rows, unseen, err := h.store.Queries().ListAlertEvents(r.Context(), principal.UserID, limit)
	if err != nil {
		h.internalError(w, r, "list alert log", err)
		return
	}
	items := make([]alerts.Event, 0, len(rows))
	for _, row := range rows {
		items = append(items, alerts.EventFromRow(row))
	}
	writeJSON(w, r, h.logger, http.StatusOK, map[string]any{"items": items, "unseen": unseen})
}

// MarkSeen marks every log entry as seen.
func (h *AlertsHandler) MarkSeen(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	var empty struct{}
	if !decodeJSON(w, r, h.logger, &empty) {
		return
	}
	if err := h.store.Queries().MarkAlertEventsSeen(r.Context(), principal.UserID); err != nil {
		h.internalError(w, r, "mark alert log seen", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ClearEvents empties the log.
func (h *AlertsHandler) ClearEvents(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	deleted, err := h.store.Queries().DeleteAlertEvents(r.Context(), principal.UserID)
	if err != nil {
		h.internalError(w, r, "clear alert log", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, map[string]int64{"deleted": deleted})
}

// Stream sends the user's fired alerts as Server-Sent Events ("alert": {event, alert}) while the
// app is open. After a reconnect the app reloads the log, so nothing fired meanwhile is lost.
func (h *AlertsHandler) Stream(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	if !h.streams.acquire(principal.UserID) {
		reject(w, r, h.logger, http.StatusTooManyRequests, apierror.CodeAlertTooManyStreams, "Too many open alert streams.")
		return
	}
	defer h.streams.release(principal.UserID)
	notifications, unsubscribe := h.broker.Subscribe(principal.UserID)
	defer unsubscribe()

	hello := func(out io.Writer) error {
		_, err := io.WriteString(out, alertStreamConnectedMsg)
		return err
	}
	err := pumpSSE(w, r, hello, notifications, alertStreamEventName)
	if err != nil {
		h.logger.Info(r.Context(), eventAlertStreamEnded, "alert stream ended by a write error", slog.String("error", err.Error()))
	}
}

func (h *AlertsHandler) principal(w http.ResponseWriter, r *http.Request) (security.Principal, bool) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
	}
	return principal, ok
}

func (h *AlertsHandler) alertID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := strings.ToLower(chi.URLParam(r, URLParamAlertID))
	if !uuidPattern.MatchString(id) {
		h.notFound(w, r)
		return "", false
	}
	return id, true
}

func (h *AlertsHandler) notFound(w http.ResponseWriter, r *http.Request) {
	reject(w, r, h.logger, http.StatusNotFound, apierror.CodeAlertNotFound, "The alert does not exist.")
}

func (h *AlertsHandler) internalError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	logInternalError(h.logger, r, operation, err)
	apierror.Internal(w, r)
}

// pumpSSE writes an event stream: headers, the retry hint and `hello`, then every value from
// events as an event called `name`, with heartbeats in between so proxies keep the idle stream
// open. It returns when the client leaves, after maxStreamDuration (the browser reconnects and the
// session is checked again) or when a write fails. All writes happen in this one goroutine.
func pumpSSE[T any](w http.ResponseWriter, r *http.Request, hello func(io.Writer) error, events <-chan T, name string) error {
	controller := http.NewResponseController(w)
	header := w.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-cache, no-transform")
	header.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	write := func(writeEvent func(io.Writer) error) error {
		// Each write gets its own deadline; the server-wide write timeout would end the stream.
		if err := controller.SetWriteDeadline(time.Now().Add(streamWriteTimeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
		if err := writeEvent(w); err != nil {
			return err
		}
		return controller.Flush()
	}
	if err := write(func(out io.Writer) error {
		if _, err := fmt.Fprintf(out, "retry: %d\n\n", streamRetryMillis); err != nil {
			return err
		}
		return hello(out)
	}); err != nil {
		return err
	}

	heartbeat := time.NewTicker(streamHeartbeat)
	defer heartbeat.Stop()
	deadline := time.NewTimer(maxStreamDuration)
	defer deadline.Stop()
	for {
		select {
		case <-r.Context().Done():
			return nil
		case <-deadline.C:
			return nil
		case <-heartbeat.C:
			if err := write(func(out io.Writer) error { _, err := io.WriteString(out, ": heartbeat\n\n"); return err }); err != nil {
				return err
			}
		case event := <-events:
			if err := write(func(out io.Writer) error { return writeSSE(out, name, event) }); err != nil {
				return err
			}
		}
	}
}
