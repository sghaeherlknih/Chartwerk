package handlers

import (
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"backend/internal/apierror"
	"backend/internal/market"
	"backend/internal/security"
)

// Screener query limits.
const (
	maxScreenerVolume = 1e15
	minScreenerChange = -100
	maxScreenerChange = 1e6

	fieldQuote     = "quote"
	fieldMinVolume = "minVolume"
	fieldMinChange = "minChange"
	fieldMaxChange = "maxChange"
	fieldSort      = "sort"
	fieldOrder     = "order"

	orderAscending  = "asc"
	orderDescending = "desc"
)

// quoteAssetPattern accepts asset codes such as USDT or EUR.
var quoteAssetPattern = regexp.MustCompile(`^[A-Z0-9]{2,10}$`)

// Screener lists the trading symbols by their 24h statistics, filtered and sorted.
func (h *MarketHandler) Screener(w http.ResponseWriter, r *http.Request) {
	query, issues := parseScreenerQuery(r)
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	result, err := h.market.Screener(r.Context(), query)
	if err != nil {
		h.writeMarketError(w, r, "load screener", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, result)
}

func parseScreenerQuery(r *http.Request) (market.ScreenerQuery, []apierror.FieldIssue) {
	values := r.URL.Query()
	invalid := func(field string) apierror.FieldIssue {
		return apierror.FieldIssue{Field: field, Code: security.IssueInvalidValue}
	}
	var issues []apierror.FieldIssue
	query := market.ScreenerQuery{
		Quote:      strings.ToUpper(values.Get(fieldQuote)),
		Search:     strings.ToUpper(values.Get(fieldQuery)),
		Sort:       values.Get(fieldSort),
		Descending: values.Get(fieldOrder) != orderAscending,
	}
	if query.Quote != "" && !quoteAssetPattern.MatchString(query.Quote) {
		issues = append(issues, invalid(fieldQuote))
	}
	if len(query.Search) > maxSymbolQueryLength || !symbolQueryPattern.MatchString(query.Search) {
		issues = append(issues, invalid(fieldQuery))
	}
	if query.Sort == "" {
		query.Sort = market.ScreenerSortQuoteVolume
	} else if !slices.Contains(market.ScreenerSorts, query.Sort) {
		issues = append(issues, invalid(fieldSort))
	}
	if order := values.Get(fieldOrder); order != "" && order != orderAscending && order != orderDescending {
		issues = append(issues, invalid(fieldOrder))
	}
	var limitIssues, offsetIssues []apierror.FieldIssue
	query.Limit, limitIssues = queryInt(r, fieldLimit, market.DefaultScreenerResults, 1, market.MaxScreenerResults)
	query.Offset, offsetIssues = queryInt(r, fieldOffset, 0, 0, market.MaxScreenerOffset)
	issues = append(append(issues, limitIssues...), offsetIssues...)

	minVolume, ok := queryFloat(values.Get(fieldMinVolume), 0, maxScreenerVolume)
	if !ok {
		issues = append(issues, invalid(fieldMinVolume))
	} else if minVolume != nil {
		query.MinQuoteVolume = *minVolume
	}
	if query.MinChange, ok = queryFloat(values.Get(fieldMinChange), minScreenerChange, maxScreenerChange); !ok {
		issues = append(issues, invalid(fieldMinChange))
	}
	if query.MaxChange, ok = queryFloat(values.Get(fieldMaxChange), minScreenerChange, maxScreenerChange); !ok {
		issues = append(issues, invalid(fieldMaxChange))
	}
	if query.MinChange != nil && query.MaxChange != nil && *query.MinChange > *query.MaxChange {
		issues = append(issues, invalid(fieldMaxChange))
	}
	return query, issues
}

// queryFloat reads an optional finite number within [minValue, maxValue]; nil when absent.
func queryFloat(raw string, minValue, maxValue float64) (*float64, bool) {
	if raw == "" {
		return nil, true
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || value < minValue || value > maxValue {
		return nil, false
	}
	return &value, true
}
