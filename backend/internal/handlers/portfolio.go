package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"backend/internal/apierror"
	"backend/internal/logging"
	"backend/internal/portfolio"
	"backend/internal/security"
)

const (
	eventPortfolioRead         = "portfolio.lots_read"
	eventPortfolioUnavailable  = "portfolio.unavailable"
	eventPortfolioUnauthorized = "portfolio.token_refused"
)

// LotsSource returns the bitcoin purchases still held; portfolio.Client implements it.
type LotsSource interface {
	Lots(ctx context.Context) (portfolio.Snapshot, error)
}

// PortfolioHandler serves GET /api/v1/portfolio/lots: the owner's purchases from BTCTracker, to
// the one account named in BTCTRACKER_USER. Every other account, and every account while the
// bridge is off, gets the same 404 as an unknown route, so nobody learns that the bridge exists.
//
// Data classification: the lots are Confidential. Each read is logged with the user ID and the
// number of lots, never with amounts.
type PortfolioHandler struct {
	source   LotsSource
	username string
	logger   *logging.Logger
}

// NewPortfolioHandler returns the handler; a nil source turns the route off.
func NewPortfolioHandler(source LotsSource, username string, logger *logging.Logger) *PortfolioHandler {
	return &PortfolioHandler{source: source, username: username, logger: logger}
}

type lotsResponse struct {
	Lots      []portfolio.Lot `json:"lots"`
	FetchedAt time.Time       `json:"fetchedAt"`
	// Stale is true when BTCTracker did not answer just now and an earlier answer is shown.
	Stale bool `json:"stale"`
}

// Lots returns the purchases still held, oldest first.
func (h *PortfolioHandler) Lots(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
		return
	}
	if h.source == nil || h.username == "" || principal.Username != h.username {
		apierror.Write(w, r, http.StatusNotFound, apierror.CodeNotFound, "The requested route does not exist.")
		return
	}
	snapshot, err := h.source.Lots(r.Context())
	if err != nil {
		event, message := eventPortfolioUnavailable, "BTCTracker did not answer"
		if errors.Is(err, portfolio.ErrUnauthorized) {
			event, message = eventPortfolioUnauthorized, "BTCTracker refused the token: BTCTRACKER_TOKEN and BRIDGE_TOKEN differ"
		}
		h.logger.Warn(r.Context(), event, message, slog.String("error", err.Error()), slog.Bool("stale_answer", !snapshot.FetchedAt.IsZero()))
		if snapshot.FetchedAt.IsZero() {
			apierror.Write(w, r, http.StatusServiceUnavailable, apierror.CodePortfolioUnavailable, "BTCTracker is not reachable right now.")
			return
		}
	}
	lots := snapshot.Lots
	if lots == nil {
		lots = []portfolio.Lot{}
	}
	h.logger.Info(r.Context(), eventPortfolioRead, "purchases from BTCTracker read",
		slog.String("user_id", principal.UserID), slog.Int("lots", len(lots)), slog.Bool("stale", snapshot.Stale))
	writeJSON(w, r, h.logger, http.StatusOK, lotsResponse{Lots: lots, FetchedAt: snapshot.FetchedAt, Stale: snapshot.Stale})
}
