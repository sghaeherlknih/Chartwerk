package handlers

import (
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"backend/internal/apierror"
	"backend/internal/logging"
	"backend/internal/market"
	"backend/internal/paper"
	"backend/internal/security"
)

// Route parameters of the paper trading routes.
const (
	URLParamPaperOrderID = "orderID"
	URLParamPaperSymbol  = "symbol"
)

const (
	defaultFillLimit       = 100
	maxPaperStreamsPerUser = 6
	maxPaperStreamsTotal   = 200
	paperStreamEventName   = "paper"
	eventPaperStreamEnded  = "paper.client_stream_ended"
)

// PaperHandler serves paper trading under /api/v1/paper. Every action is scoped to the user
// from the session; the service locks the user's account for every fill.
type PaperHandler struct {
	service *paper.Service
	broker  *paper.Broker
	logger  *logging.Logger
	streams *streamLimiter
}

// NewPaperHandler returns the paper trading handler.
func NewPaperHandler(service *paper.Service, broker *paper.Broker, logger *logging.Logger) *PaperHandler {
	return &PaperHandler{service: service, broker: broker, logger: logger, streams: newStreamLimiterWith(maxPaperStreamsPerUser, maxPaperStreamsTotal)}
}

// Account returns balance, positions and open orders (creating the account on first use).
func (h *PaperHandler) Account(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	snapshot, err := h.service.Snapshot(r.Context(), principal.UserID)
	if err != nil {
		h.writeError(w, r, "load paper account", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, snapshot)
}

// History returns the newest fills.
func (h *PaperHandler) History(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	limit, issues := queryInt(r, fieldLimit, defaultFillLimit, 1, paper.MaxFills)
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	fills, err := h.service.Fills(r.Context(), principal.UserID, limit)
	if err != nil {
		h.writeError(w, r, "load paper fills", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, map[string]any{"items": fills})
}

// PlaceOrder places an order; market orders (and orders whose price is already reached) fill at
// once and the fill is returned with the order.
func (h *PaperHandler) PlaceOrder(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	var input paper.OrderInput
	if !decodeJSON(w, r, h.logger, &input) {
		return
	}
	order, fill, err := h.service.PlaceOrder(r.Context(), principal.UserID, input)
	if err != nil {
		h.writeError(w, r, "place paper order", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusCreated, map[string]any{"order": order, "fill": fill})
}

// CancelOrder cancels an open order.
func (h *PaperHandler) CancelOrder(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	id := strings.ToLower(chi.URLParam(r, URLParamPaperOrderID))
	if !uuidPattern.MatchString(id) {
		h.writeError(w, r, "cancel paper order", paper.ErrNotFound)
		return
	}
	order, err := h.service.Cancel(r.Context(), principal.UserID, id)
	if err != nil {
		h.writeError(w, r, "cancel paper order", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, order)
}

// ClosePosition closes a whole position at the last price.
func (h *PaperHandler) ClosePosition(w http.ResponseWriter, r *http.Request) {
	principal, symbol, ok := h.principalAndSymbol(w, r)
	if !ok {
		return
	}
	fill, err := h.service.ClosePosition(r.Context(), principal.UserID, symbol)
	if err != nil {
		h.writeError(w, r, "close paper position", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, fill)
}

type bracketsBody struct {
	TakeProfit *float64 `json:"takeProfit"`
	StopLoss   *float64 `json:"stopLoss"`
}

// SetBrackets replaces take-profit and stop-loss of a position (null removes one).
func (h *PaperHandler) SetBrackets(w http.ResponseWriter, r *http.Request) {
	principal, symbol, ok := h.principalAndSymbol(w, r)
	if !ok {
		return
	}
	var body bracketsBody
	if !decodeJSON(w, r, h.logger, &body) {
		return
	}
	position, err := h.service.SetBrackets(r.Context(), principal.UserID, symbol, body.TakeProfit, body.StopLoss)
	if err != nil {
		h.writeError(w, r, "set paper brackets", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, position)
}

type resetBody struct {
	StartingBalance float64 `json:"startingBalance"`
}

// Reset starts the account over with a new balance.
func (h *PaperHandler) Reset(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	var body resetBody
	if !decodeJSON(w, r, h.logger, &body) {
		return
	}
	if math.IsNaN(body.StartingBalance) || body.StartingBalance < paper.MinStartingBalance || body.StartingBalance > paper.MaxStartingBalance {
		rejectFields(w, r, h.logger, []apierror.FieldIssue{{Field: "startingBalance", Code: security.IssueInvalidValue}})
		return
	}
	account, err := h.service.Reset(r.Context(), principal.UserID, body.StartingBalance)
	if err != nil {
		h.writeError(w, r, "reset paper account", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, account)
}

// Stream sends background executions ("paper": {kind, fill, order}) while the app is open; the
// app reloads the account on each one and after reconnecting.
func (h *PaperHandler) Stream(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	if !h.streams.acquire(principal.UserID) {
		reject(w, r, h.logger, http.StatusTooManyRequests, apierror.CodePaperTooManyStreams, "Too many open trading streams.")
		return
	}
	defer h.streams.release(principal.UserID)
	notifications, unsubscribe := h.broker.Subscribe(principal.UserID)
	defer unsubscribe()
	hello := func(out io.Writer) error {
		_, err := io.WriteString(out, ": connected\n\n")
		return err
	}
	if err := pumpSSE(w, r, hello, notifications, paperStreamEventName); err != nil {
		h.logger.Info(r.Context(), eventPaperStreamEnded, "paper stream ended by a write error", slog.String("error", err.Error()))
	}
}

func (h *PaperHandler) principal(w http.ResponseWriter, r *http.Request) (security.Principal, bool) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
	}
	return principal, ok
}

func (h *PaperHandler) principalAndSymbol(w http.ResponseWriter, r *http.Request) (security.Principal, string, bool) {
	principal, ok := h.principal(w, r)
	if !ok {
		return security.Principal{}, "", false
	}
	symbol := strings.ToUpper(chi.URLParam(r, URLParamPaperSymbol))
	if !market.ValidSymbolFormat(symbol) {
		h.writeError(w, r, "paper position", paper.ErrNotFound)
		return security.Principal{}, "", false
	}
	return principal, symbol, true
}

func (h *PaperHandler) writeError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	var validation *paper.ValidationError
	switch {
	case errors.As(err, &validation):
		rejectFields(w, r, h.logger, validation.Issues)
	case errors.Is(err, paper.ErrNotFound):
		reject(w, r, h.logger, http.StatusNotFound, apierror.CodePaperNotFound, "The order or position does not exist.")
	case errors.Is(err, paper.ErrInsufficientFunds):
		reject(w, r, h.logger, http.StatusConflict, apierror.CodePaperInsufficientFunds, "The balance does not cover this order.")
	case errors.Is(err, paper.ErrTooManyOrders):
		reject(w, r, h.logger, http.StatusConflict, apierror.CodePaperTooManyOrders, "Too many open orders.")
	case errors.Is(err, paper.ErrUnsupportedSymbol):
		reject(w, r, h.logger, http.StatusBadRequest, apierror.CodePaperUnsupportedSymbol, "Only symbols quoted in USDT can be traded.")
	case errors.Is(err, market.ErrUnknownSymbol):
		reject(w, r, h.logger, http.StatusNotFound, apierror.CodeMarketUnknownSymbol, "The symbol is not traded.")
	case errors.Is(err, market.ErrUnavailable), errors.Is(err, market.ErrInvalidResponse):
		logInternalError(h.logger, r, operation, err)
		apierror.Write(w, r, http.StatusServiceUnavailable, apierror.CodeMarketUnavailable, "Market data is temporarily unavailable.")
	default:
		logInternalError(h.logger, r, operation, err)
		apierror.Internal(w, r)
	}
}
