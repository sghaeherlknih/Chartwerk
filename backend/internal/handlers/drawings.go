package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"backend/internal/apierror"
	"backend/internal/drawings"
	"backend/internal/logging"
	"backend/internal/market"
	"backend/internal/security"
	"backend/internal/store"
)

// URLParamDrawingID is the chi route parameter holding a drawing id.
const URLParamDrawingID = "drawingID"

// DrawingsHandler serves the signed-in user's chart drawings under /api/v1/drawings.
// Every query is scoped to the user from the session (object-level authorization).
type DrawingsHandler struct {
	store     *store.Store
	logger    *logging.Logger
	now       func() time.Time
	perSymbol int
	perUser   int
}

// NewDrawingsHandler returns the drawings handler with the standard limits.
func NewDrawingsHandler(st *store.Store, logger *logging.Logger) *DrawingsHandler {
	return &DrawingsHandler{
		store:     st,
		logger:    logger,
		now:       time.Now,
		perSymbol: drawings.MaxDrawingsPerSymbol,
		perUser:   drawings.MaxDrawingsPerUser,
	}
}

// List returns the user's drawings on one symbol.
func (h *DrawingsHandler) List(w http.ResponseWriter, r *http.Request) {
	principal, symbol, ok := h.principalAndSymbol(w, r)
	if !ok {
		return
	}
	rows, err := h.store.Queries().ListDrawings(r.Context(), principal.UserID, symbol, h.perSymbol)
	if err != nil {
		h.internalError(w, r, "list drawings", err)
		return
	}
	items := make([]json.RawMessage, 0, len(rows))
	for _, row := range rows {
		items = append(items, row.Data)
	}
	writeJSON(w, r, h.logger, http.StatusOK, map[string]any{"items": items})
}

// Put creates or replaces one drawing. The id comes from the client, so retries are idempotent.
func (h *DrawingsHandler) Put(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
		return
	}
	id, ok := h.drawingID(w, r)
	if !ok {
		return
	}
	var drawing drawings.Drawing
	if !decodeJSON(w, r, h.logger, &drawing) {
		return
	}
	drawing.ID = id
	drawing.Symbol = strings.ToUpper(drawing.Symbol)
	issues := drawing.Validate(h.now())
	if !market.ValidSymbolFormat(drawing.Symbol) {
		issues = append(issues, apierror.FieldIssue{Field: fieldSymbol, Code: security.IssueInvalidValue})
	}
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	if !h.withinLimits(w, r, principal.UserID, drawing) {
		return
	}
	data, err := json.Marshal(drawing)
	if err != nil {
		h.internalError(w, r, "encode drawing", err)
		return
	}
	err = h.store.Queries().SaveDrawing(r.Context(), principal.UserID, store.DrawingRow{ID: id, Symbol: drawing.Symbol, Data: data})
	if errors.Is(err, store.ErrNotFound) {
		h.notFound(w, r)
		return
	}
	if err != nil {
		h.internalError(w, r, "save drawing", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, drawing)
}

// Delete removes one drawing.
func (h *DrawingsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
		return
	}
	id, ok := h.drawingID(w, r)
	if !ok {
		return
	}
	err := h.store.Queries().DeleteDrawing(r.Context(), principal.UserID, id)
	if errors.Is(err, store.ErrNotFound) {
		h.notFound(w, r)
		return
	}
	if err != nil {
		h.internalError(w, r, "delete drawing", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Clear removes all of the user's drawings on one symbol.
func (h *DrawingsHandler) Clear(w http.ResponseWriter, r *http.Request) {
	principal, symbol, ok := h.principalAndSymbol(w, r)
	if !ok {
		return
	}
	deleted, err := h.store.Queries().DeleteSymbolDrawings(r.Context(), principal.UserID, symbol)
	if err != nil {
		h.internalError(w, r, "clear drawings", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, map[string]int64{"deleted": deleted})
}

// withinLimits refuses a new drawing once the user's per-symbol or total limit is reached.
// Replacing an existing drawing is always allowed.
func (h *DrawingsHandler) withinLimits(w http.ResponseWriter, r *http.Request, userID string, drawing drawings.Drawing) bool {
	queries := h.store.Queries()
	exists, err := queries.DrawingExists(r.Context(), userID, drawing.ID)
	if err != nil {
		h.internalError(w, r, "check drawing", err)
		return false
	}
	if exists {
		return true
	}
	total, forSymbol, err := queries.CountDrawings(r.Context(), userID, drawing.Symbol)
	if err != nil {
		h.internalError(w, r, "count drawings", err)
		return false
	}
	if total >= h.perUser || forSymbol >= h.perSymbol {
		reject(w, r, h.logger, http.StatusConflict, apierror.CodeDrawingLimit, "The maximum number of drawings is reached.")
		return false
	}
	return true
}

func (h *DrawingsHandler) principalAndSymbol(w http.ResponseWriter, r *http.Request) (security.Principal, string, bool) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
		return security.Principal{}, "", false
	}
	symbol := strings.ToUpper(r.URL.Query().Get(fieldSymbol))
	if !market.ValidSymbolFormat(symbol) {
		rejectFields(w, r, h.logger, []apierror.FieldIssue{{Field: fieldSymbol, Code: security.IssueInvalidValue}})
		return security.Principal{}, "", false
	}
	return principal, symbol, true
}

func (h *DrawingsHandler) drawingID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := strings.ToLower(chi.URLParam(r, URLParamDrawingID))
	if !uuidPattern.MatchString(id) {
		h.notFound(w, r)
		return "", false
	}
	return id, true
}

func (h *DrawingsHandler) notFound(w http.ResponseWriter, r *http.Request) {
	reject(w, r, h.logger, http.StatusNotFound, apierror.CodeDrawingNotFound, "The drawing does not exist.")
}

func (h *DrawingsHandler) internalError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	logInternalError(h.logger, r, operation, err)
	apierror.Internal(w, r)
}
