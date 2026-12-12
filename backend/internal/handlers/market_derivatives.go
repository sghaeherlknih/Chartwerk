package handlers

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"backend/internal/apierror"
	"backend/internal/market"
	"backend/internal/security"
)

// The data of the derivatives indicators: the funding rates and the premium index of the
// perpetual that stands for a crypto pair (the pair's own, else the base asset's USDT contract)
// or of a commodity contract itself, and what the perpetuals of a crypto pair's base asset held on
// all venues. Pairs without such a contract answer an empty perpetual name and no data.

// derivativesRequest is a checked request for the data of the perpetual behind a pair.
type derivativesRequest struct {
	symbol    string
	perpetual market.Perpetual
	from, to  time.Time
}

// derivativesTarget validates symbol, from and to (plus whatever issues the caller found) and
// finds the perpetual behind the pair. ok is false when the response is already written.
func (h *MarketHandler) derivativesTarget(w http.ResponseWriter, r *http.Request, issues []apierror.FieldIssue) (derivativesRequest, bool) {
	query := r.URL.Query()
	symbol := strings.ToUpper(query.Get(fieldSymbol))
	now := time.Now()
	from, fromIssues := parseUnixSeconds(query.Get(fieldFrom), fieldFrom, now)
	to, toIssues := parseUnixSeconds(query.Get(fieldTo), fieldTo, now)
	issues = append(append(issues, fromIssues...), toIssues...)
	if !market.ValidSymbolFormat(symbol) {
		issues = append(issues, apierror.FieldIssue{Field: fieldSymbol, Code: security.IssueInvalidValue})
	}
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return derivativesRequest{}, false
	}
	if h.futures == nil {
		h.writeMarketError(w, r, "load derivatives", market.ErrUnavailable)
		return derivativesRequest{}, false
	}
	// Only pairs and commodities of the catalog: user input never reaches the provider unchecked.
	pair, err := h.perpetualPair(r.Context(), symbol)
	if err != nil {
		h.writeMarketError(w, r, "load symbol", err)
		return derivativesRequest{}, false
	}
	target := derivativesRequest{symbol: symbol, from: from, to: to}
	target.perpetual, err = h.futures.PerpetualFor(r.Context(), pair)
	if err != nil {
		h.writeMarketError(w, r, "find perpetual", err)
		return derivativesRequest{}, false
	}
	return target, true
}

// Funding returns the settled funding rates of the perpetual behind a crypto pair between from
// and to (Unix seconds; default: the newest settlements), oldest first, and, unless to is given,
// the rate the next settlement would apply now.
func (h *MarketHandler) Funding(w http.ResponseWriter, r *http.Request) {
	target, ok := h.derivativesTarget(w, r, nil)
	if !ok {
		return
	}
	answer := map[string]any{"symbol": target.symbol, "perpetual": target.perpetual.Symbol, "points": []market.FundingPoint{}, "estimate": nil}
	if target.perpetual.Symbol == "" {
		writeJSON(w, r, h.logger, http.StatusOK, answer)
		return
	}
	points, err := h.futures.Funding(r.Context(), target.perpetual.Symbol, target.from, target.to)
	if err != nil {
		h.writeMarketError(w, r, "load funding", err)
		return
	}
	answer["points"] = points
	if target.to.IsZero() {
		estimate, err := h.futures.FundingEstimate(r.Context(), target.perpetual.Symbol)
		if err != nil {
			h.writeMarketError(w, r, "load funding estimate", err)
			return
		}
		answer["estimate"] = estimate
	}
	writeJSON(w, r, h.logger, http.StatusOK, answer)
}

// Premium returns the premium index of the perpetual behind a crypto pair in bars of interval
// between from and to (Unix seconds; default: the newest bars), oldest first. Second bars are not
// offered.
func (h *MarketHandler) Premium(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get(fieldInterval)
	var issues []apierror.FieldIssue
	interval, valid := market.ParseInterval(code)
	if !valid {
		issues = append(issues, apierror.FieldIssue{Field: fieldInterval, Code: security.IssueInvalidValue})
	}
	target, ok := h.derivativesTarget(w, r, issues)
	if !ok {
		return
	}
	answer := map[string]any{"symbol": target.symbol, "interval": code, "perpetual": target.perpetual.Symbol, "bars": []market.PremiumBar{}}
	if target.perpetual.Symbol == "" {
		writeJSON(w, r, h.logger, http.StatusOK, answer)
		return
	}
	bars, err := h.futures.Premium(r.Context(), target.perpetual.Symbol, interval, target.from, target.to)
	if err != nil {
		h.writeMarketError(w, r, "load premium", err)
		return
	}
	answer["bars"] = bars
	writeJSON(w, r, h.logger, http.StatusOK, answer)
}

// derivativesReader reads the recorded readings of the venues.
type derivativesReader interface {
	DerivativesReadings(ctx context.Context, asset string, bin time.Duration, from, to time.Time, limit int) ([]market.VenueReading, error)
}

// maxDerivativesRows bounds the readings of one request: every contract once a bar, and the
// readings before the first bar that still stand for it.
const maxDerivativesRows = 16 * (market.MaxDerivativesBars + int(market.DerivativesStale/market.DerivativesInterval))

// WithDerivatives adds the recording of all venues. Without it the route answers that market data
// is unavailable.
func (h *MarketHandler) WithDerivatives(recorder *market.DerivativesRecorder, readings derivativesReader) *MarketHandler {
	h.derivatives, h.venueData = recorder, readings
	return h
}

// Derivatives returns what the perpetuals of a crypto pair's base asset held on all venues, per
// bar of interval between from and to (Unix seconds; default: the newest bars): the open interest
// per venue and in all, and the funding weighted by open interest. Assets that are not recorded
// answer recorded=false with the list of recorded ones.
func (h *MarketHandler) Derivatives(w http.ResponseWriter, r *http.Request) {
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
	if h.venueData == nil {
		h.writeMarketError(w, r, "load derivatives of all venues", market.ErrUnavailable)
		return
	}
	// Only crypto pairs of the catalog; their base asset names the recording.
	pair, err := h.market.Symbol(r.Context(), symbol)
	if err != nil {
		h.writeMarketError(w, r, "load symbol", err)
		return
	}
	answer := map[string]any{"recorded": false, "asset": pair.Base, "assets": h.derivatives.Assets(), "bars": []market.DerivativesBar{}}
	if !h.derivatives.Records(pair.Base) {
		writeJSON(w, r, h.logger, http.StatusOK, answer)
		return
	}
	interval, _ := market.ParseInterval(code)
	// The periods of the liquidation markers, but never shorter than the recording's interval.
	bin := max(market.LiquidationBinSize(interval), market.DerivativesInterval)
	if to.IsZero() {
		to = now.Add(time.Minute)
	}
	for _, earliest := range []time.Time{to.Add(-market.MaxDerivativesBars * bin), now.Add(-market.DerivativesRetention)} {
		if from.Before(earliest) {
			from = earliest
		}
	}
	readings, err := h.venueData.DerivativesReadings(r.Context(), pair.Base, bin, from.Add(-market.DerivativesStale), to, maxDerivativesRows)
	if err != nil {
		logInternalError(h.logger, r, "load derivatives of all venues", err)
		apierror.Internal(w, r)
		return
	}
	bars := market.SummarizeDerivatives(readings, interval)
	first := interval.BucketStart(from.Unix())
	for len(bars) > 0 && bars[0].Time < first {
		bars = bars[1:]
	}
	answer["recorded"], answer["bars"] = true, bars
	writeJSON(w, r, h.logger, http.StatusOK, answer)
}

// Basis returns the basis of the quarterly futures contract behind a crypto pair between from and
// to (Unix seconds; default: the newest readings), oldest first, in the provider's period that fits
// bars of interval (periodSeconds). Pairs without such a contract answer an empty pair name.
func (h *MarketHandler) Basis(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get(fieldInterval)
	var issues []apierror.FieldIssue
	interval, valid := market.ParseInterval(code)
	if !valid {
		issues = append(issues, apierror.FieldIssue{Field: fieldInterval, Code: security.IssueInvalidValue})
	}
	target, ok := h.derivativesTarget(w, r, issues)
	if !ok {
		return
	}
	period, every := market.BasisPeriod(interval)
	answer := map[string]any{"symbol": target.symbol, "interval": code, "pair": "", "periodSeconds": int64(every / time.Second), "points": []market.BasisPoint{}}
	if target.perpetual.Symbol == "" {
		writeJSON(w, r, h.logger, http.StatusOK, answer)
		return
	}
	points, err := h.futures.Basis(r.Context(), target.perpetual.Symbol, period, target.from, target.to)
	if errors.Is(err, market.ErrUnknownSymbol) {
		// The pair has a perpetual but no quarterly contract.
		writeJSON(w, r, h.logger, http.StatusOK, answer)
		return
	}
	if err != nil {
		h.writeMarketError(w, r, "load basis", err)
		return
	}
	answer["pair"], answer["points"] = target.perpetual.Symbol, points
	writeJSON(w, r, h.logger, http.StatusOK, answer)
}

// WithCoinbase adds the source of the Coinbase premium. Without it the route answers that market
// data is unavailable.
func (h *MarketHandler) WithCoinbase(coinbase *market.CoinbasePremium) *MarketHandler {
	h.coinbase = coinbase
	return h
}

// CoinbasePremium returns the closing prices of a crypto pair's base asset on Coinbase (in US
// dollars) and on Binance (in USDT) per bar of interval between from and to (Unix seconds; default:
// the newest bars), oldest first. Assets without both markets answer an empty product name. Second
// bars are not offered.
func (h *MarketHandler) CoinbasePremium(w http.ResponseWriter, r *http.Request) {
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
	if h.coinbase == nil {
		h.writeMarketError(w, r, "load coinbase premium", market.ErrUnavailable)
		return
	}
	// Only crypto pairs of the catalog; their base asset names both markets.
	pair, err := h.market.Symbol(r.Context(), symbol)
	if err != nil {
		h.writeMarketError(w, r, "load symbol", err)
		return
	}
	interval, _ := market.ParseInterval(code)
	premium, err := h.coinbase.Points(r.Context(), pair.Base, interval, from, to)
	if err != nil {
		h.writeMarketError(w, r, "load coinbase premium", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, map[string]any{
		"symbol": symbol, "interval": code, "product": premium.Product, "binance": premium.Binance, "points": premium.Points,
	})
}
