package handlers

import (
	"net/http"
	"strings"
	"time"

	"backend/internal/apierror"
	"backend/internal/market"
	"backend/internal/security"
)

// The data of the derivatives indicators: the funding rates and the premium index of the
// perpetual that stands for a crypto pair (the pair's own, else the base asset's USDT contract).
// Pairs without such a contract, and stocks, answer an empty perpetual name and no data.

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
	// Only pairs of the catalog: user input never reaches the provider unchecked.
	pair, err := h.market.Symbol(r.Context(), symbol)
	if err != nil {
		h.writeMarketError(w, r, "load symbol", err)
		return derivativesRequest{}, false
	}
	target := derivativesRequest{symbol: symbol, from: from, to: to}
	if pair.AssetClass == market.AssetClassStock {
		return target, true
	}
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
