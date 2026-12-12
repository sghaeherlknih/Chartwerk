package handlers

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"backend/internal/apierror"
	"backend/internal/market"
	"backend/internal/security"
)

// The data of the liquidity heatmaps: the open interest of perpetual futures, from which the
// browser estimates the liquidation heatmap, and the recorded order books of the order book
// heatmap.
const (
	defaultOpenInterestPoints = 500

	fieldPeriod = "period"
	fieldFrom   = "from"
	fieldTo     = "to"
)

// orderBookReader reads recorded order books.
type orderBookReader interface {
	OrderBookColumns(ctx context.Context, symbol string, bin time.Duration, from, to time.Time, limit int) ([]market.OrderBookSnapshot, error)
}

// WithLiquidity adds the sources of the liquidity heatmaps. Without them both routes answer that
// market data is unavailable.
func (h *MarketHandler) WithLiquidity(futures *market.Futures, recorder *market.OrderBookRecorder, books orderBookReader) *MarketHandler {
	h.futures, h.recorder, h.books = futures, recorder, books
	return h
}

// OpenInterest returns the open interest history that stands for a crypto pair and the perpetual
// it comes from (the pair's own, else the base asset's USDT contract); the list and the name are
// empty when the provider lists no such perpetual. `recorded` tells whether the backend records
// that perpetual, so its history grows beyond the provider's month.
func (h *MarketHandler) OpenInterest(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	symbol := strings.ToUpper(query.Get(fieldSymbol))
	period := query.Get(fieldPeriod)
	limit, issues := queryInt(r, fieldLimit, defaultOpenInterestPoints, 1, market.MaxOpenInterestPoints)
	if !market.ValidSymbolFormat(symbol) {
		issues = append(issues, apierror.FieldIssue{Field: fieldSymbol, Code: security.IssueInvalidValue})
	}
	if !market.ValidOpenInterestPeriod(period) {
		issues = append(issues, apierror.FieldIssue{Field: fieldPeriod, Code: security.IssueInvalidValue})
	}
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	if h.futures == nil {
		h.writeMarketError(w, r, "load open interest", market.ErrUnavailable)
		return
	}
	// Only pairs and commodities of the catalog: user input never reaches the provider unchecked.
	pair, err := h.perpetualPair(r.Context(), symbol)
	if err != nil {
		h.writeMarketError(w, r, "load symbol", err)
		return
	}
	perpetual, points, err := h.futures.OpenInterestFor(r.Context(), pair, period, limit)
	if err != nil {
		h.writeMarketError(w, r, "load open interest", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, map[string]any{
		"symbol": symbol, "period": period, "perpetual": perpetual.Symbol,
		"recorded": h.futures.RecordsOpenInterest(perpetual.Symbol), "points": points,
	})
}

// orderBookColumn is one recorded book in the heatmap: see market.OrderBookSnapshot.
type orderBookColumn struct {
	Time     int64     `json:"time"`
	Step     float64   `json:"step"`
	BidsFrom int64     `json:"bidsFrom"`
	Bids     []float32 `json:"bids"`
	AsksFrom int64     `json:"asksFrom"`
	Asks     []float32 `json:"asks"`
}

// OrderBook returns the recorded books of a crypto pair, the newest of each bar of interval (at
// least one minute) between from and to (Unix seconds; default: the newest bars). Pairs that are
// not recorded answer recorded=false with the list of recorded pairs.
func (h *MarketHandler) OrderBook(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	symbol := strings.ToUpper(query.Get(fieldSymbol))
	code := query.Get(fieldInterval)
	issues := validateSymbolAndInterval(symbol, code)
	now := time.Now()
	from, fromIssues := parseUnixSeconds(query.Get(fieldFrom), fieldFrom, now)
	to, toIssues := parseUnixSeconds(query.Get(fieldTo), fieldTo, now)
	issues = append(append(issues, fromIssues...), toIssues...)
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	if h.books == nil {
		h.writeMarketError(w, r, "load order books", market.ErrUnavailable)
		return
	}
	if !h.recorder.Records(symbol) {
		writeJSON(w, r, h.logger, http.StatusOK, map[string]any{"recorded": false, "symbols": h.recorder.Symbols(), "columns": []orderBookColumn{}})
		return
	}
	interval, _ := market.ParseInterval(code)
	bin := max(interval.Duration(), time.Minute)
	if to.IsZero() {
		to = now.Add(time.Minute) // the minute recorded last
	}
	for _, earliest := range []time.Time{to.Add(-market.MaxOrderBookColumns * bin), now.Add(-market.OrderBookRetention)} {
		if from.Before(earliest) {
			from = earliest
		}
	}
	snapshots, err := h.books.OrderBookColumns(r.Context(), symbol, bin, from, to, market.MaxOrderBookColumns)
	if err != nil {
		logInternalError(h.logger, r, "load order books", err)
		apierror.Internal(w, r)
		return
	}
	columns := make([]orderBookColumn, 0, len(snapshots))
	for _, snapshot := range snapshots {
		columns = append(columns, orderBookColumn{
			Time: snapshot.Time.Unix(), Step: snapshot.Step,
			BidsFrom: snapshot.BidsFrom, Bids: snapshot.Bids, AsksFrom: snapshot.AsksFrom, Asks: snapshot.Asks,
		})
	}
	writeJSON(w, r, h.logger, http.StatusOK, map[string]any{"recorded": true, "symbols": h.recorder.Symbols(), "columns": columns})
}

// liquidationReader reads recorded liquidations.
type liquidationReader interface {
	LiquidationBins(ctx context.Context, symbol string, bin time.Duration, from, to time.Time, limit int) ([]market.LiquidationBin, error)
}

// WithLiquidations adds the source of the liquidation markers. Without it the route answers that
// market data is unavailable.
func (h *MarketHandler) WithLiquidations(recorder *market.LiquidationRecorder, liquidations liquidationReader) *MarketHandler {
	h.liquidator, h.liquidations = recorder, liquidations
	return h
}

// Liquidations returns the recorded liquidations that stand for a crypto pair, summed per bar of
// interval and liquidated side, between from and to (Unix seconds; default: the newest bars).
// They come from the closest recorded perpetual (the pair's own, else the base asset's USDT
// contract); sameQuote tells whether its prices are in the pair's quote currency. Pairs without a
// recorded contract answer recorded=false with the list of recorded contracts.
func (h *MarketHandler) Liquidations(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	symbol := strings.ToUpper(query.Get(fieldSymbol))
	code := query.Get(fieldInterval)
	issues := validateSymbolAndInterval(symbol, code)
	now := time.Now()
	from, fromIssues := parseUnixSeconds(query.Get(fieldFrom), fieldFrom, now)
	to, toIssues := parseUnixSeconds(query.Get(fieldTo), fieldTo, now)
	issues = append(append(issues, fromIssues...), toIssues...)
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	if h.liquidations == nil {
		h.writeMarketError(w, r, "load liquidations", market.ErrUnavailable)
		return
	}
	// Only crypto pairs of the catalog; their base and quote asset name the contract.
	pair, err := h.market.Symbol(r.Context(), symbol)
	if err != nil {
		h.writeMarketError(w, r, "load symbol", err)
		return
	}
	contract, recorded := h.liquidator.ContractFor(pair)
	if !recorded {
		writeJSON(w, r, h.logger, http.StatusOK, map[string]any{
			"recorded": false, "perpetual": "", "sameQuote": false, "symbols": h.liquidator.Symbols(), "bars": []market.LiquidationSummary{},
		})
		return
	}
	interval, _ := market.ParseInterval(code)
	bin := market.LiquidationBinSize(interval)
	if to.IsZero() {
		to = now.Add(time.Minute)
	}
	for _, earliest := range []time.Time{to.Add(-market.MaxLiquidationBins * bin), now.Add(-market.LiquidationRetention)} {
		if from.Before(earliest) {
			from = earliest
		}
	}
	// Two sides a period.
	bins, err := h.liquidations.LiquidationBins(r.Context(), contract.Symbol, bin, from, to, 2*market.MaxLiquidationBins)
	if err != nil {
		logInternalError(h.logger, r, "load liquidations", err)
		apierror.Internal(w, r)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, map[string]any{
		"recorded": true, "perpetual": contract.Symbol, "sameQuote": contract.SameQuote, "symbols": h.liquidator.Symbols(),
		"bars": market.SummarizeLiquidations(bins, contract, interval),
	})
}

// parseUnixSeconds reads an optional time in Unix seconds between 2010 and a day from now.
func parseUnixSeconds(raw, field string, now time.Time) (time.Time, []apierror.FieldIssue) {
	if raw == "" {
		return time.Time{}, nil
	}
	seconds, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || seconds < minEndTimeMillis/1000 || seconds > now.Add(endTimeSlack).Unix() {
		return time.Time{}, []apierror.FieldIssue{{Field: field, Code: security.IssueInvalidValue}}
	}
	return time.Unix(seconds, 0), nil
}
