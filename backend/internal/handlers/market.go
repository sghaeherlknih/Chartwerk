package handlers

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"backend/internal/apierror"
	"backend/internal/logging"
	"backend/internal/market"
	"backend/internal/security"
)

// Query limits of the market routes.
const (
	maxSymbolQueryLength = 40
	maxTickerSymbols     = 50
	// endTime must lie between the start of crypto trading data and slightly in the future.
	minEndTimeMillis = 1_262_304_000_000 // 2010-01-01
	endTimeSlack     = 24 * time.Hour

	fieldQuery    = "query"
	fieldSymbol   = "symbol"
	fieldSymbols  = "symbols"
	fieldInterval = "interval"
	fieldEndTime  = "endTime"
)

// symbolQueryPattern limits search text to letters and digits.
var symbolQueryPattern = regexp.MustCompile(`^[A-Za-z0-9 .&-]*$`)

// MarketHandler serves the market data routes under /api/v1/market. They require a session (the
// router enforces it), so the instance is not an open proxy to the providers.
//
// Symbols, candles and tickers go through markets, which routes each symbol to its provider.
// The crypto service (market) and its hub serve crypto live data and the screener; stockHub
// serves stock live data and is nil while stock data is off; commodities and commodityHub serve
// the live data of the commodity contracts (WithCommodities). futures, recorder and books serve
// the liquidity heatmaps (WithLiquidity), liquidator and liquidations the liquidation markers
// (WithLiquidations).
type MarketHandler struct {
	markets      *market.Markets
	market       *market.Service
	hub          *market.Hub
	stockHub     *market.StockHub
	commodities  *market.Service
	commodityHub *market.Hub
	futures      *market.Futures
	recorder     *market.OrderBookRecorder
	books        orderBookReader
	liquidator   *market.LiquidationRecorder
	liquidations liquidationReader
	derivatives  *market.DerivativesRecorder
	venueData    derivativesReader
	coinbase     *market.CoinbasePremium
	logger       *logging.Logger
	streams      *streamLimiter
}

// NewMarketHandler returns the market data handler. stockHub may be nil.
func NewMarketHandler(markets *market.Markets, crypto *market.Service, hub *market.Hub, stockHub *market.StockHub, logger *logging.Logger) *MarketHandler {
	return &MarketHandler{markets: markets, market: crypto, hub: hub, stockHub: stockHub, logger: logger, streams: newStreamLimiter()}
}

// WithCommodities adds the live data of the commodity contracts (market.NewCommodities, a hub on
// the futures market stream) and their perpetuals' funding, premium and open interest. Without it
// a commodity of the catalog has no live updates.
func (h *MarketHandler) WithCommodities(commodities *market.Service, hub *market.Hub) *MarketHandler {
	h.commodities, h.commodityHub = commodities, hub
	return h
}

// perpetualPair returns the catalog entry of a crypto pair or commodity contract, whose perpetual
// the routes of the Binance futures data read (funding, premium, basis, open interest).
func (h *MarketHandler) perpetualPair(ctx context.Context, symbol string) (market.SymbolInfo, error) {
	pair, err := h.market.Symbol(ctx, symbol)
	if errors.Is(err, market.ErrUnknownSymbol) && h.commodities != nil {
		return h.commodities.Symbol(ctx, symbol)
	}
	return pair, err
}

// Symbols searches the symbol catalog.
func (h *MarketHandler) Symbols(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get(fieldQuery)
	limit, issues := queryInt(r, fieldLimit, market.DefaultSymbolResults, 1, market.MaxSymbolResults)
	if len(query) > maxSymbolQueryLength || !symbolQueryPattern.MatchString(query) {
		issues = append(issues, apierror.FieldIssue{Field: fieldQuery, Code: security.IssueInvalidValue})
	}
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	symbols, err := h.markets.SearchSymbols(r.Context(), query, limit)
	if err != nil {
		h.writeMarketError(w, r, "search symbols", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, map[string]any{"items": symbols})
}

// Candles returns historical bars for one symbol and interval (native or aggregated).
func (h *MarketHandler) Candles(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	symbol := strings.ToUpper(query.Get(fieldSymbol))
	interval := query.Get(fieldInterval)
	limit, issues := queryInt(r, fieldLimit, market.DefaultCandles, 1, market.MaxCandles)
	issues = append(issues, validateSymbolAndInterval(symbol, interval)...)
	endTime, endTimeIssues := parseEndTime(query.Get(fieldEndTime))
	issues = append(issues, endTimeIssues...)
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	page, err := h.markets.Candles(r.Context(), symbol, interval, limit, endTime)
	if err != nil {
		h.writeMarketError(w, r, "load candles", err)
		return
	}
	info, err := h.markets.Symbol(r.Context(), symbol)
	if err != nil {
		h.writeMarketError(w, r, "load symbol", err)
		return
	}
	candles := page.Candles
	if candles == nil {
		candles = []market.Candle{}
	}
	writeJSON(w, r, h.logger, http.StatusOK, map[string]any{"symbol": info, "interval": interval, "candles": candles, "hasMore": page.HasMore})
}

// Tickers returns the 24h statistics of up to maxTickerSymbols symbols.
func (h *MarketHandler) Tickers(w http.ResponseWriter, r *http.Request) {
	symbols := strings.Split(strings.ToUpper(r.URL.Query().Get(fieldSymbols)), ",")
	if len(symbols) == 0 || len(symbols) > maxTickerSymbols || !allValidSymbols(symbols) {
		rejectFields(w, r, h.logger, []apierror.FieldIssue{{Field: fieldSymbols, Code: security.IssueInvalidValue}})
		return
	}
	tickers, err := h.markets.Tickers(r.Context(), symbols)
	if err != nil {
		h.writeMarketError(w, r, "load tickers", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, map[string]any{"items": tickers})
}

func (h *MarketHandler) writeMarketError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	switch {
	case errors.Is(err, market.ErrUnknownSymbol):
		reject(w, r, h.logger, http.StatusNotFound, apierror.CodeMarketUnknownSymbol, "The symbol is not traded.")
	case errors.Is(err, market.ErrUnsupportedInterval):
		reject(w, r, h.logger, http.StatusBadRequest, apierror.CodeMarketUnsupportedInterval, "This timeframe is not offered for the symbol.")
	case errors.Is(err, market.ErrTooManyStreams):
		reject(w, r, h.logger, http.StatusTooManyRequests, apierror.CodeMarketTooManyStreams, "Too many live charts are open.")
	case errors.Is(err, market.ErrUnavailable), errors.Is(err, market.ErrInvalidResponse):
		logInternalError(h.logger, r, operation, err)
		apierror.Write(w, r, http.StatusServiceUnavailable, apierror.CodeMarketUnavailable, "Market data is temporarily unavailable.")
	default:
		logInternalError(h.logger, r, operation, err)
		apierror.Internal(w, r)
	}
}

func validateSymbolAndInterval(symbol, interval string) []apierror.FieldIssue {
	var issues []apierror.FieldIssue
	if !market.ValidSymbolFormat(symbol) {
		issues = append(issues, apierror.FieldIssue{Field: fieldSymbol, Code: security.IssueInvalidValue})
	}
	if !market.ValidInterval(interval) {
		issues = append(issues, apierror.FieldIssue{Field: fieldInterval, Code: security.IssueInvalidValue})
	}
	return issues
}

// parseEndTime reads an optional Unix timestamp in milliseconds.
func parseEndTime(raw string) (time.Time, []apierror.FieldIssue) {
	if raw == "" {
		return time.Time{}, nil
	}
	millis, err := strconv.ParseInt(raw, 10, 64)
	latest := time.Now().Add(endTimeSlack).UnixMilli()
	if err != nil || millis < minEndTimeMillis || millis > latest {
		return time.Time{}, []apierror.FieldIssue{{Field: fieldEndTime, Code: security.IssueInvalidValue}}
	}
	return time.UnixMilli(millis), nil
}

func allValidSymbols(symbols []string) bool {
	for _, symbol := range symbols {
		if !market.ValidSymbolFormat(symbol) {
			return false
		}
	}
	return true
}
