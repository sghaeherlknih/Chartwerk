package handlers

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"backend/internal/apierror"
	"backend/internal/logging"
	"backend/internal/market"
	"backend/internal/security"
	"backend/internal/store"
	"backend/internal/watchlists"
)

// URLParamWatchlistID is the chi route parameter holding a watchlist id.
const URLParamWatchlistID = "watchlistID"

const (
	fieldName        = "name"
	fieldSymbolsList = "symbols"
)

// WatchlistsHandler serves the signed-in user's watchlists under /api/v1/watchlists. Every
// query is scoped to the user from the session (object-level authorization).
type WatchlistsHandler struct {
	store  *store.Store
	market *market.Markets
	logger *logging.Logger
	limit  int
}

// NewWatchlistsHandler returns the watchlists handler.
func NewWatchlistsHandler(st *store.Store, marketService *market.Markets, logger *logging.Logger) *WatchlistsHandler {
	return &WatchlistsHandler{store: st, market: marketService, logger: logger, limit: watchlists.MaxWatchlistsPerUser}
}

// List returns the user's watchlists.
func (h *WatchlistsHandler) List(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	rows, err := h.store.Queries().ListWatchlists(r.Context(), principal.UserID)
	if err != nil {
		h.internalError(w, r, "list watchlists", err)
		return
	}
	items := make([]watchlists.Watchlist, 0, len(rows))
	for _, row := range rows {
		items = append(items, watchlists.FromRow(row))
	}
	writeJSON(w, r, h.logger, http.StatusOK, map[string]any{"items": items})
}

// Create stores a new watchlist.
func (h *WatchlistsHandler) Create(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	var input watchlists.CreateInput
	if !decodeJSON(w, r, h.logger, &input) {
		return
	}
	name := watchlists.NormalizeName(input.Name)
	symbols := watchlists.NormalizeSymbols(input.Symbols)
	issues := append(watchlists.Issue(fieldName, watchlists.ValidateName(name)), watchlists.Issue(fieldSymbolsList, watchlists.SymbolsIssue(symbols))...)
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	if !h.symbolsExist(w, r, symbols) {
		return
	}
	count, err := h.store.Queries().CountWatchlists(r.Context(), principal.UserID)
	if err != nil {
		h.internalError(w, r, "count watchlists", err)
		return
	}
	if count >= h.limit {
		reject(w, r, h.logger, http.StatusConflict, apierror.CodeWatchlistLimit, "The maximum number of watchlists is reached.")
		return
	}
	row, err := h.store.Queries().CreateWatchlist(r.Context(), principal.UserID, name, symbols)
	if err != nil {
		h.internalError(w, r, "create watchlist", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusCreated, watchlists.FromRow(row))
}

// Update renames a watchlist or replaces its ordered symbols.
func (h *WatchlistsHandler) Update(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	id, ok := h.watchlistID(w, r)
	if !ok {
		return
	}
	var input watchlists.UpdateInput
	if !decodeJSON(w, r, h.logger, &input) {
		return
	}
	var changes store.WatchlistChanges
	var issues []apierror.FieldIssue
	if input.Name != nil {
		name := watchlists.NormalizeName(*input.Name)
		changes.Name = &name
		issues = append(issues, watchlists.Issue(fieldName, watchlists.ValidateName(name))...)
	}
	if input.Symbols != nil {
		changes.Symbols = watchlists.NormalizeSymbols(input.Symbols)
		issues = append(issues, watchlists.Issue(fieldSymbolsList, watchlists.SymbolsIssue(changes.Symbols))...)
	}
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	if !h.symbolsExist(w, r, changes.Symbols) {
		return
	}
	row, err := h.store.Queries().UpdateWatchlist(r.Context(), principal.UserID, id, changes)
	if errors.Is(err, store.ErrNotFound) {
		h.notFound(w, r)
		return
	}
	if err != nil {
		h.internalError(w, r, "update watchlist", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, watchlists.FromRow(row))
}

// Delete removes one watchlist.
func (h *WatchlistsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	id, ok := h.watchlistID(w, r)
	if !ok {
		return
	}
	err := h.store.Queries().DeleteWatchlist(r.Context(), principal.UserID, id)
	if errors.Is(err, store.ErrNotFound) {
		h.notFound(w, r)
		return
	}
	if err != nil {
		h.internalError(w, r, "delete watchlist", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// symbolsExist checks every symbol against the catalog and answers the request when one is not
// traded (400) or the catalog is unavailable (503).
func (h *WatchlistsHandler) symbolsExist(w http.ResponseWriter, r *http.Request, symbols []string) bool {
	for _, symbol := range symbols {
		_, err := h.market.Symbol(r.Context(), symbol)
		if errors.Is(err, market.ErrUnknownSymbol) {
			rejectFields(w, r, h.logger, []apierror.FieldIssue{{Field: fieldSymbolsList, Code: security.IssueInvalidValue}})
			return false
		}
		if err != nil {
			logInternalError(h.logger, r, "check watchlist symbols", err)
			apierror.Write(w, r, http.StatusServiceUnavailable, apierror.CodeMarketUnavailable, "Market data is temporarily unavailable.")
			return false
		}
	}
	return true
}

func (h *WatchlistsHandler) principal(w http.ResponseWriter, r *http.Request) (security.Principal, bool) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
	}
	return principal, ok
}

func (h *WatchlistsHandler) watchlistID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := strings.ToLower(chi.URLParam(r, URLParamWatchlistID))
	if !uuidPattern.MatchString(id) {
		h.notFound(w, r)
		return "", false
	}
	return id, true
}

func (h *WatchlistsHandler) notFound(w http.ResponseWriter, r *http.Request) {
	reject(w, r, h.logger, http.StatusNotFound, apierror.CodeWatchlistNotFound, "The watchlist does not exist.")
}

func (h *WatchlistsHandler) internalError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	logInternalError(h.logger, r, operation, err)
	apierror.Internal(w, r)
}
