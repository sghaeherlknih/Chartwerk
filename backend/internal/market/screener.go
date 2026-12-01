package market

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
)

// Screener limits. One snapshot of all symbols costs the provider's heaviest ticker request, so
// it is fetched at most every screenerTTL, no matter how many users have the screener open.
const (
	screenerTTL = 30 * time.Second

	MaxScreenerResults     = 200
	DefaultScreenerResults = 50
	MaxScreenerOffset      = 10_000
	// maxScreenerQuotes caps the quote assets offered as filters (the rest are rare).
	maxScreenerQuotes = 12

	eventScreenerRefreshFailed = "market.screener_refresh_failed"
)

// Screener sort fields.
const (
	ScreenerSortSymbol        = "symbol"
	ScreenerSortLastPrice     = "lastPrice"
	ScreenerSortChange        = "changePercent"
	ScreenerSortQuoteVolume   = "quoteVolume"
	ScreenerSortRange         = "rangePercent"
	ScreenerSortRangePosition = "rangePosition"
	ScreenerSortTrades        = "trades"
)

// ScreenerSorts lists the accepted sort fields.
var ScreenerSorts = []string{
	ScreenerSortSymbol, ScreenerSortLastPrice, ScreenerSortChange, ScreenerSortQuoteVolume,
	ScreenerSortRange, ScreenerSortRangePosition, ScreenerSortTrades,
}

// ScreenerRow holds the 24h statistics of one trading symbol plus derived values.
type ScreenerRow struct {
	Symbol         string  `json:"symbol"`
	Base           string  `json:"base"`
	Quote          string  `json:"quote"`
	PricePrecision int     `json:"pricePrecision"`
	LastPrice      float64 `json:"lastPrice"`
	ChangePercent  float64 `json:"changePercent"`
	HighPrice      float64 `json:"highPrice"`
	LowPrice       float64 `json:"lowPrice"`
	QuoteVolume    float64 `json:"quoteVolume"`
	Trades         int64   `json:"trades"`
	// RangePercent is the 24h span, (high - low) / low, in percent.
	RangePercent float64 `json:"rangePercent"`
	// RangePosition is where the last price sits in the 24h span: 0 at the low, 100 at the high.
	RangePosition float64 `json:"rangePosition"`
}

// ScreenerQuery filters, sorts and pages the snapshot. Zero values mean "no filter".
type ScreenerQuery struct {
	Quote          string
	Search         string
	MinQuoteVolume float64
	MinChange      *float64
	MaxChange      *float64
	Sort           string
	Descending     bool
	Limit          int
	Offset         int
}

// ScreenerResult is one page of matching rows.
type ScreenerResult struct {
	Items []ScreenerRow `json:"items"`
	// Total counts every matching row, not just this page.
	Total int `json:"total"`
	// Quotes are the most common quote assets, most symbols first.
	Quotes    []string  `json:"quotes"`
	UpdatedAt time.Time `json:"updatedAt"`
	// Stale is true when the last refresh failed and an older snapshot is shown.
	Stale bool `json:"stale"`
}

type screenerSnapshot struct {
	rows   []ScreenerRow
	quotes []string
	at     time.Time
}

type screenerCache struct {
	mu       sync.Mutex
	snapshot *screenerSnapshot
}

// Screener returns the trading symbols matching query.
func (s *Service) Screener(ctx context.Context, query ScreenerQuery) (ScreenerResult, error) {
	snapshot, stale, err := s.screenerSnapshot(ctx)
	if err != nil {
		return ScreenerResult{}, err
	}
	matches := make([]ScreenerRow, 0, len(snapshot.rows))
	for _, row := range snapshot.rows {
		if query.matches(row) {
			matches = append(matches, row)
		}
	}
	slices.SortStableFunc(matches, screenerOrder(query.Sort, query.Descending))
	start := min(query.Offset, len(matches))
	end := min(start+query.Limit, len(matches))
	return ScreenerResult{
		Items:     slices.Clone(matches[start:end]),
		Total:     len(matches),
		Quotes:    snapshot.quotes,
		UpdatedAt: snapshot.at,
		Stale:     stale,
	}, nil
}

// screenerSnapshot returns the cached snapshot, refreshing it once it is older than screenerTTL.
// The lock is held during the refresh, so concurrent requests share one provider call. When a
// refresh fails, the previous snapshot is returned and marked stale.
func (s *Service) screenerSnapshot(ctx context.Context) (*screenerSnapshot, bool, error) {
	s.screener.mu.Lock()
	defer s.screener.mu.Unlock()
	current := s.screener.snapshot
	if current != nil && s.now().Sub(current.at) < screenerTTL {
		return current, false, nil
	}
	fresh, err := s.loadScreener(ctx)
	if err != nil {
		if current != nil {
			s.logger.Warn(ctx, eventScreenerRefreshFailed, "screener refresh failed; showing the previous snapshot",
				slog.String("error", err.Error()))
			return current, true, nil
		}
		return nil, false, err
	}
	s.screener.snapshot = fresh
	return fresh, false, nil
}

func (s *Service) loadScreener(ctx context.Context) (*screenerSnapshot, error) {
	_, bySymbol, err := s.loadCatalog(ctx)
	if err != nil {
		return nil, err
	}
	tickers, trades, err := s.client.allTickers(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]ScreenerRow, 0, len(bySymbol))
	quoteCounts := map[string]int{}
	for i, ticker := range tickers {
		info, ok := bySymbol[ticker.Symbol]
		if !ok {
			continue // halted, delisted or malformed symbols are not offered
		}
		rows = append(rows, newScreenerRow(info, ticker, trades[i]))
		quoteCounts[info.Quote]++
	}
	slices.SortFunc(rows, func(a, b ScreenerRow) int { return strings.Compare(a.Symbol, b.Symbol) })
	quotes := make([]string, 0, len(quoteCounts))
	for quote := range quoteCounts {
		quotes = append(quotes, quote)
	}
	slices.SortFunc(quotes, func(a, b string) int {
		return cmp.Or(cmp.Compare(quoteCounts[b], quoteCounts[a]), strings.Compare(a, b))
	})
	if len(quotes) > maxScreenerQuotes {
		quotes = quotes[:maxScreenerQuotes]
	}
	return &screenerSnapshot{rows: rows, quotes: quotes, at: s.now()}, nil
}

func newScreenerRow(info SymbolInfo, ticker Ticker, trades int64) ScreenerRow {
	row := ScreenerRow{
		Symbol: info.Symbol, Base: info.Base, Quote: info.Quote, PricePrecision: info.PricePrecision,
		LastPrice: ticker.LastPrice, ChangePercent: ticker.ChangePercent, HighPrice: ticker.HighPrice,
		LowPrice: ticker.LowPrice, QuoteVolume: ticker.QuoteVolume, Trades: trades, RangePosition: 50,
	}
	if span := ticker.HighPrice - ticker.LowPrice; span > 0 {
		row.RangePosition = min(max((ticker.LastPrice-ticker.LowPrice)/span*100, 0), 100)
		if ticker.LowPrice > 0 {
			row.RangePercent = span / ticker.LowPrice * 100
		}
	}
	return row
}

func (q ScreenerQuery) matches(row ScreenerRow) bool {
	switch {
	case q.Quote != "" && row.Quote != q.Quote:
		return false
	case q.Search != "" && !strings.Contains(row.Symbol, q.Search):
		return false
	case row.QuoteVolume < q.MinQuoteVolume:
		return false
	case q.MinChange != nil && row.ChangePercent < *q.MinChange:
		return false
	case q.MaxChange != nil && row.ChangePercent > *q.MaxChange:
		return false
	}
	return true
}

// screenerOrder compares rows by field; ties fall back to the symbol, so pages are stable.
func screenerOrder(field string, descending bool) func(a, b ScreenerRow) int {
	value := func(row ScreenerRow) float64 {
		switch field {
		case ScreenerSortLastPrice:
			return row.LastPrice
		case ScreenerSortChange:
			return row.ChangePercent
		case ScreenerSortRange:
			return row.RangePercent
		case ScreenerSortRangePosition:
			return row.RangePosition
		case ScreenerSortTrades:
			return float64(row.Trades)
		default:
			return row.QuoteVolume
		}
	}
	direction := 1
	if descending {
		direction = -1
	}
	return func(a, b ScreenerRow) int {
		if field == ScreenerSortSymbol {
			return direction * strings.Compare(a.Symbol, b.Symbol)
		}
		return cmp.Or(direction*cmp.Compare(value(a), value(b)), strings.Compare(a.Symbol, b.Symbol))
	}
}
