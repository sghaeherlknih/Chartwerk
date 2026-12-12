package market

import (
	"cmp"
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
	source  marketSource
	logger  *logging.Logger
	now     func() time.Time
	candles *ttlCache[[]Candle]
	history *ttlCache[[]Candle]
	tickers *ttlCache[Ticker]

	// secondBars tells whether the provider has second bars; searchTerms are further search keys
	// of a symbol (names), matched like the start of a stock's name. offered, when set, holds every
	// symbol the catalog can list: others are unknown without asking the provider, so an outage of
	// it does not turn unknown symbols into unavailable ones (Markets.providerOf).
	secondBars  bool
	searchTerms map[string][]string
	offered     map[string]bool

	screener screenerCache

	catalogMu       sync.Mutex
	catalog         []SymbolInfo
	catalogBySymbol map[string]SymbolInfo
	catalogLoadedAt time.Time
}

// marketSource is where a Service reads its catalog, bars and statistics: the spot provider
// (binanceClient) or the futures provider's commodity contracts (commoditySource).
type marketSource interface {
	candles(ctx context.Context, symbol, interval string, limit int, endTime time.Time) ([]Candle, error)
	tickers(ctx context.Context, symbols []string) ([]Ticker, error)
	symbols(ctx context.Context) ([]SymbolInfo, error)
}

// NewService returns a market data service reading the crypto pairs from the provider at restURL.
func NewService(restURL string, timeout time.Duration, logger *logging.Logger) *Service {
	client := newBinanceClient(restURL, timeout)
	return &Service{
		client:     client,
		source:     client,
		logger:     logger,
		now:        time.Now,
		candles:    newTTLCache[[]Candle](latestCandlesTTL, candleCacheEntries),
		history:    newTTLCache[[]Candle](historyCandlesTTL, candleCacheEntries),
		tickers:    newTTLCache[Ticker](tickerTTL, tickerCacheEntries),
		secondBars: true,
	}
}

// SearchSymbols returns up to limit symbols matching query, best matches first: exact symbol or
// base asset, then symbols starting with or containing the query.
func (s *Service) SearchSymbols(ctx context.Context, query string, limit int) ([]SymbolInfo, error) {
	matches, err := s.searchRanked(ctx, query, limit)
	return infosOf(matches), err
}

func (s *Service) searchRanked(ctx context.Context, query string, limit int) ([]rankedSymbol, error) {
	catalog, _, err := s.loadCatalog(ctx)
	if err != nil {
		return nil, err
	}
	needle := searchKey(query)
	if needle == "" && strings.TrimSpace(query) != "" {
		return nil, nil // only punctuation
	}
	type scored struct {
		info        SymbolInfo
		rank, quote int
	}
	var matches []scored
	for _, info := range catalog {
		if rank, quote, ok := matchScore(info, needle); ok {
			matches = append(matches, scored{info, rank, quote})
		} else if s.matchesTerm(info.Symbol, needle) {
			matches = append(matches, scored{info, rankNamePrefix, 0})
		}
	}
	slices.SortFunc(matches, func(a, b scored) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(a.quote, b.quote), strings.Compare(a.info.Symbol, b.info.Symbol))
	})
	results := make([]rankedSymbol, 0, min(limit, len(matches)))
	for order, match := range matches[:min(limit, len(matches))] {
		results = append(results, rankedSymbol{info: match.info, rank: match.rank, order: order})
	}
	return results, nil
}

// matchesTerm reports whether one of symbol's search terms starts with needle.
func (s *Service) matchesTerm(symbol, needle string) bool {
	if needle == "" {
		return false
	}
	return slices.ContainsFunc(s.searchTerms[symbol], func(term string) bool { return strings.HasPrefix(term, needle) })
}

// Symbol returns the catalog entry for symbol, or ErrUnknownSymbol.
func (s *Service) Symbol(ctx context.Context, symbol string) (SymbolInfo, error) {
	if !ValidSymbolFormat(symbol) || (s.offered != nil && !s.offered[symbol]) {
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
	if !s.secondBars && interval.Base == secondInterval {
		return CandlePage{}, ErrUnsupportedInterval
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
	candles, err := s.source.candles(ctx, symbol, interval, limit, endTime)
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
		fetched, err := s.source.tickers(ctx, missing)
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
	symbols, err := s.source.symbols(ctx)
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

// matchScore ranks how well info matches needle (a search key) and orders pairs of one rank by
// their quote currency, the most common first. An empty needle lists the pairs quoted in the
// common currencies; the exact symbol and the base asset (BTC finds BTCUSDT) rank alike.
func matchScore(info SymbolInfo, needle string) (rank, quote int, ok bool) {
	quote, known := quoteRank[info.Quote]
	if !known {
		quote = len(quoteRank)
	}
	switch {
	case needle == "":
		return rankListed, quote, known
	case info.Symbol == needle:
		return rankExact, -1, true
	case info.Base == needle:
		return rankExact, quote, true
	case strings.HasPrefix(info.Symbol, needle):
		return rankSymbolPrefix, quote, true
	case strings.Contains(info.Symbol, needle):
		return rankContains, quote, true
	}
	return 0, 0, false
}
