package market

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"backend/internal/logging"
)

// Cache lifetimes. Recent candles change every second, so their cache only absorbs bursts of
// identical requests (several charts, page reloads); closed history never changes.
const (
	catalogRefreshInterval = time.Hour
	latestCandlesTTL       = 2 * time.Second
	historyCandlesTTL      = 10 * time.Minute
	tickerTTL              = 3 * time.Second
	candleCacheEntries     = 512
	tickerCacheEntries     = 2048

	MaxSymbolResults     = 50
	DefaultSymbolResults = 20

	eventCatalogRefreshFailed = "market.catalog_refresh_failed"
)

// quoteRank orders search results so the most common quote currencies come first.
var quoteRank = map[string]int{"USDT": 0, "USDC": 1, "FDUSD": 2, "EUR": 3, "BTC": 4, "ETH": 5}

// Service answers market data requests with caching in front of the provider.
type Service struct {
	client  *binanceClient
	logger  *logging.Logger
	now     func() time.Time
	candles *ttlCache[[]Candle]
	history *ttlCache[[]Candle]
	tickers *ttlCache[Ticker]

	screener screenerCache

	catalogMu       sync.Mutex
	catalog         []SymbolInfo
	catalogBySymbol map[string]SymbolInfo
	catalogLoadedAt time.Time
}

// NewService returns a market data service reading from the provider at restURL.
func NewService(restURL string, timeout time.Duration, logger *logging.Logger) *Service {
	return &Service{
		client:  newBinanceClient(restURL, timeout),
		logger:  logger,
		now:     time.Now,
		candles: newTTLCache[[]Candle](latestCandlesTTL, candleCacheEntries),
		history: newTTLCache[[]Candle](historyCandlesTTL, candleCacheEntries),
		tickers: newTTLCache[Ticker](tickerTTL, tickerCacheEntries),
	}
}

// SearchSymbols returns up to limit symbols matching query, best matches first: exact symbol,
// then base asset, then symbols starting with or containing the query.
func (s *Service) SearchSymbols(ctx context.Context, query string, limit int) ([]SymbolInfo, error) {
	catalog, _, err := s.loadCatalog(ctx)
	if err != nil {
		return nil, err
	}
	needle := strings.ToUpper(strings.TrimSpace(query))
	type ranked struct {
		info  SymbolInfo
		score int
	}
	var matches []ranked
	for _, info := range catalog {
		if score, ok := matchScore(info, needle); ok {
			matches = append(matches, ranked{info, score})
		}
	}
	slices.SortStableFunc(matches, func(a, b ranked) int {
		if a.score != b.score {
			return a.score - b.score
		}
		return strings.Compare(a.info.Symbol, b.info.Symbol)
	})
	results := make([]SymbolInfo, 0, min(limit, len(matches)))
	for _, match := range matches[:min(limit, len(matches))] {
		results = append(results, match.info)
	}
	return results, nil
}

// Symbol returns the catalog entry for symbol, or ErrUnknownSymbol.
func (s *Service) Symbol(ctx context.Context, symbol string) (SymbolInfo, error) {
	if !ValidSymbolFormat(symbol) {
		return SymbolInfo{}, ErrUnknownSymbol
	}
	_, bySymbol, err := s.loadCatalog(ctx)
	if err != nil {
		return SymbolInfo{}, err
	}
	info, ok := bySymbol[symbol]
	if !ok {
		return SymbolInfo{}, ErrUnknownSymbol
	}
	return info, nil
}

// CandlePage is one page of bars, oldest first. HasMore tells whether older bars may exist.
type CandlePage struct {
	Candles []Candle
	HasMore bool
}

// Candles returns up to limit bars of symbol, ending at endTime (zero: the latest bars).
// Aggregated intervals read up to MaxBaseCandles native bars, so a page may hold fewer bars.
func (s *Service) Candles(ctx context.Context, symbol, code string, limit int, endTime time.Time) (CandlePage, error) {
	interval, ok := ParseInterval(code)
	if !ok {
		return CandlePage{}, fmt.Errorf("candles: unsupported interval %q", code)
	}
	if _, err := s.Symbol(ctx, symbol); err != nil {
		return CandlePage{}, err
	}
	if !interval.Aggregated() {
		candles, err := s.nativeCandles(ctx, symbol, code, limit, endTime)
		return CandlePage{Candles: candles, HasMore: len(candles) == limit}, err
	}
	// One extra bar's worth of base bars: the oldest bar is usually cut off and dropped.
	want := min((limit+1)*interval.Factor, MaxBaseCandles)
	base, reachedStart, err := s.baseCandles(ctx, symbol, interval.Base, want, endTime)
	if err != nil {
		return CandlePage{}, err
	}
	bars := aggregateCandles(base, interval)
	if !reachedStart && len(bars) > 0 && interval.BucketStart(base[0].Time) != base[0].Time {
		bars = bars[1:] // incomplete: its first base bars lie before this page
	}
	if len(bars) > limit {
		bars = bars[len(bars)-limit:]
	}
	return CandlePage{Candles: bars, HasMore: !reachedStart}, nil
}

// CurrentBars returns the native bars of the aggregated bar that is forming now, used to start
// live aggregation with the complete bar.
func (s *Service) CurrentBars(ctx context.Context, symbol string, interval Interval) ([]Candle, error) {
	latest, err := s.nativeCandles(ctx, symbol, interval.Base, interval.Factor, time.Time{})
	if err != nil || len(latest) == 0 {
		return nil, err
	}
	current := interval.BucketStart(latest[len(latest)-1].Time)
	first := slices.IndexFunc(latest, func(bar Candle) bool { return interval.BucketStart(bar.Time) == current })
	return latest[first:], nil
}

// baseCandles reads up to want native bars ending at endTime, newest page first, and returns
// them oldest first. reachedStart is true when the provider has no older bars.
func (s *Service) baseCandles(ctx context.Context, symbol, interval string, want int, endTime time.Time) ([]Candle, bool, error) {
	var pages [][]Candle
	total := 0
	end := endTime
	for total < want {
		size := min(MaxCandles, want-total)
		page, err := s.nativeCandles(ctx, symbol, interval, size, end)
		if err != nil {
			return nil, false, err
		}
		if len(page) > 0 {
			pages = append(pages, page)
			total += len(page)
		}
		if len(page) < size {
			return joinPages(pages), true, nil
		}
		end = time.Unix(page[0].Time, 0).Add(-time.Millisecond)
	}
	return joinPages(pages), false, nil
}

// joinPages concatenates pages that were read newest first into one ascending slice.
func joinPages(pages [][]Candle) []Candle {
	var result []Candle
	for i := len(pages) - 1; i >= 0; i-- {
		result = append(result, pages[i]...)
	}
	return result
}

// nativeCandles reads bars of a provider interval through the cache.
func (s *Service) nativeCandles(ctx context.Context, symbol, interval string, limit int, endTime time.Time) ([]Candle, error) {
	cache := s.candles
	if !endTime.IsZero() {
		cache = s.history
	}
	key := symbol + "|" + interval + "|" + strconv.Itoa(limit) + "|" + strconv.FormatInt(endTime.UnixMilli(), 10)
	if cached, ok := cache.get(key); ok {
		return cached, nil
	}
	candles, err := s.client.candles(ctx, symbol, interval, limit, endTime)
	if err != nil {
		return nil, err
	}
	cache.set(key, candles)
	return candles, nil
}

// Tickers returns the 24h statistics of the given symbols; unknown symbols are rejected.
func (s *Service) Tickers(ctx context.Context, symbols []string) ([]Ticker, error) {
	var missing []string
	cached := make(map[string]Ticker, len(symbols))
	for _, symbol := range symbols {
		if _, err := s.Symbol(ctx, symbol); err != nil {
			return nil, err
		}
		if ticker, ok := s.tickers.get(symbol); ok {
			cached[symbol] = ticker
			continue
		}
		missing = append(missing, symbol)
	}
	if len(missing) > 0 {
		fetched, err := s.client.tickers(ctx, missing)
		if err != nil {
			return nil, err
		}
		for _, ticker := range fetched {
			s.tickers.set(ticker.Symbol, ticker)
			cached[ticker.Symbol] = ticker
		}
	}
	result := make([]Ticker, 0, len(symbols))
	for _, symbol := range symbols {
		if ticker, ok := cached[symbol]; ok {
			result = append(result, ticker)
		}
	}
	return result, nil
}

// loadCatalog returns the symbol catalog, refreshing it hourly. When a refresh fails, the
// previous catalog stays in use, so a provider hiccup does not break symbol validation.
func (s *Service) loadCatalog(ctx context.Context) ([]SymbolInfo, map[string]SymbolInfo, error) {
	s.catalogMu.Lock()
	defer s.catalogMu.Unlock()
	if s.catalog != nil && s.now().Sub(s.catalogLoadedAt) < catalogRefreshInterval {
		return s.catalog, s.catalogBySymbol, nil
	}
	symbols, err := s.client.symbols(ctx)
	if err != nil {
		if s.catalog != nil {
			s.logger.Warn(ctx, eventCatalogRefreshFailed, "symbol catalog refresh failed; keeping the previous one",
				slog.String("error", err.Error()))
			return s.catalog, s.catalogBySymbol, nil
		}
		return nil, nil, err
	}
	bySymbol := make(map[string]SymbolInfo, len(symbols))
	for _, info := range symbols {
		bySymbol[info.Symbol] = info
	}
	s.catalog, s.catalogBySymbol, s.catalogLoadedAt = symbols, bySymbol, s.now()
	return s.catalog, s.catalogBySymbol, nil
}

// matchScore ranks how well info matches needle; lower is better. An empty needle lists the
// symbols quoted in the most common currencies.
func matchScore(info SymbolInfo, needle string) (int, bool) {
	quote, known := quoteRank[info.Quote]
	if !known {
		quote = len(quoteRank)
	}
	switch {
	case needle == "":
		return quote, known
	case info.Symbol == needle:
		return 0, true
	case info.Base == needle:
		return 10 + quote, true
	case strings.HasPrefix(info.Symbol, needle):
		return 30 + quote, true
	case strings.Contains(info.Symbol, needle):
		return 60 + quote, true
	}
	return 0, false
}
