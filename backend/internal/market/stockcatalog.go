package market

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode"
)

// The stock catalog is the provider's list of US stocks and ETFs, loaded on first use and once a
// day after. Until it arrives, and while it cannot be loaded, the featured stocks stand in.
const (
	stockCatalogRefresh  = 24 * time.Hour
	stockCatalogRetry    = 5 * time.Minute
	stockCatalogTimeout  = time.Minute
	maxAlpacaAssetsBytes = 32 << 20
	maxStockNameRunes    = 100

	eventStockCatalogLoaded = "market.stock_catalog_loaded"
	eventStockCatalogFailed = "market.stock_catalog_failed"
)

// errNoTradingAPI means no host of the provider's trading API is configured, so only the featured
// stocks are listed.
var errNoTradingAPI = errors.New("no stock asset list configured")

// stockListing is one stock of the catalog. Aliases are extra search words.
type stockListing struct {
	symbol   string
	name     string
	aliases  []string
	featured bool
	// key and nameKey are symbol and name in capitals without spaces and punctuation, for search.
	key     string
	nameKey string
}

// featuredStocks lead the catalog: an empty search lists them, and they come first among equal
// matches. "NASDAQ" finds the Nasdaq-100 ETF QQQ.
var featuredStocks = []stockListing{
	{symbol: "QQQ", name: "Invesco QQQ Trust (Nasdaq-100)", aliases: []string{"NASDAQ", "NASDAQ100", "NDX"}},
	{symbol: "SPY", name: "SPDR S&P 500 ETF", aliases: []string{"SP500", "SPX"}},
	{symbol: "AAPL", name: "Apple"},
	{symbol: "MSFT", name: "Microsoft"},
	{symbol: "NVDA", name: "NVIDIA"},
	{symbol: "AMZN", name: "Amazon"},
	{symbol: "GOOGL", name: "Alphabet (Class A)"},
	{symbol: "META", name: "Meta Platforms"},
	{symbol: "TSLA", name: "Tesla"},
	{symbol: "AMD", name: "Advanced Micro Devices"},
}

// stockCatalog is one loaded list in search order: the featured stocks, then the others by symbol
// length and symbol, so "F" (Ford) comes before "FA" among the symbols starting with F.
type stockCatalog struct {
	listings []stockListing
	bySymbol map[string]SymbolInfo
}

func newStockCatalog(loaded []stockListing) *stockCatalog {
	listings := make([]stockListing, 0, len(featuredStocks)+len(loaded))
	bySymbol := make(map[string]SymbolInfo, cap(listings))
	add := func(listing stockListing) {
		if _, known := bySymbol[listing.symbol]; known {
			return
		}
		listing.key, listing.nameKey = searchKey(listing.symbol), searchKey(listing.name)
		listings = append(listings, listing)
		bySymbol[listing.symbol] = stockInfo(listing)
	}
	for _, listing := range featuredStocks {
		listing.featured = true
		add(listing)
	}
	others := slices.Clone(loaded)
	slices.SortFunc(others, func(a, b stockListing) int {
		if len(a.symbol) != len(b.symbol) {
			return len(a.symbol) - len(b.symbol)
		}
		return strings.Compare(a.symbol, b.symbol)
	})
	for _, listing := range others {
		add(listing)
	}
	return &stockCatalog{listings: listings, bySymbol: bySymbol}
}

func stockInfo(listing stockListing) SymbolInfo {
	return SymbolInfo{
		Symbol: listing.symbol, Base: listing.symbol, Quote: stockQuote, PricePrecision: stockPricePlaces,
		AssetClass: AssetClassStock, Name: listing.name,
	}
}

// searchKey keeps the letters and digits of s in capitals: "Circle Internet" and "BRK.B" become
// "CIRCLEINTERNET" and "BRKB".
func searchKey(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		}
		return -1
	}, s)
}

// rank says how well the listing matches the search key; false means no match.
func (l stockListing) rank(key string) (int, bool) {
	switch {
	case key == "":
		return rankFeatured, l.featured
	case l.key == key, slices.Contains(l.aliases, key):
		return rankExact, true
	case strings.HasPrefix(l.key, key):
		return rankSymbolPrefix, true
	case strings.HasPrefix(l.nameKey, key), slices.ContainsFunc(l.aliases, func(alias string) bool { return strings.HasPrefix(alias, key) }):
		return rankNamePrefix, true
	case strings.Contains(l.nameKey, key):
		return rankContains, true
	}
	return 0, false
}

// alpacaAsset is the part of an entry of the provider's asset list the catalog uses.
type alpacaAsset struct {
	Symbol   string `json:"symbol"`
	Name     string `json:"name"`
	Exchange string `json:"exchange"`
	Class    string `json:"class"`
	Status   string `json:"status"`
	Tradable bool   `json:"tradable"`
}

// listedStock turns an asset into a catalog entry. False for assets the market data feeds do not
// cover (over-the-counter stocks), inactive or untradable ones and symbols of another shape.
func listedStock(asset alpacaAsset) (stockListing, bool) {
	if asset.Class != "us_equity" || asset.Status != "active" || !asset.Tradable || asset.Exchange == "OTC" ||
		!ValidSymbolFormat(asset.Symbol) {
		return stockListing{}, false
	}
	return stockListing{symbol: asset.Symbol, name: stockName(asset.Name, asset.Symbol)}, true
}

// stockName cleans a provider name for display: control characters dropped, runs of spaces
// collapsed, the suffix " Common Stock" cut and at most maxStockNameRunes long. An empty name
// becomes the symbol.
func stockName(raw, symbol string) string {
	name := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, raw)), " ")
	if trimmed, ok := strings.CutSuffix(name, " Common Stock"); ok && trimmed != "" {
		name = trimmed
	}
	if runes := []rune(name); len(runes) > maxStockNameRunes {
		name = strings.TrimSpace(string(runes[:maxStockNameRunes]))
	}
	if name == "" {
		return symbol
	}
	return name
}

// currentCatalog returns the catalog in use and starts loading the provider's list when it is
// due. Until the first list has arrived, callers that wait block for the load in progress (bounded
// by ctx), so a stock opened right after a restart is not taken for an unknown symbol.
func (s *Stocks) currentCatalog(ctx context.Context, wait bool) *stockCatalog {
	s.catalogMu.Lock()
	if !s.catalogLoading && !s.now().Before(s.catalogNext) {
		s.catalogLoading = true
		s.catalogDone = make(chan struct{})
		go s.loadCatalog(s.catalogDone)
	}
	catalog, loaded, done := s.catalog, s.catalogLoaded, s.catalogDone
	s.catalogMu.Unlock()
	if loaded || !wait || done == nil {
		return catalog
	}
	select {
	case <-done:
	case <-ctx.Done():
	}
	s.catalogMu.Lock()
	defer s.catalogMu.Unlock()
	return s.catalog
}

// loadCatalog loads the provider's list once and closes done. After a failure the previous list
// (or the featured stocks) stays in use and the next attempt follows after stockCatalogRetry.
func (s *Stocks) loadCatalog(done chan struct{}) {
	defer close(done)
	ctx, cancel := context.WithTimeout(context.Background(), stockCatalogTimeout)
	defer cancel()
	listings, err := s.fetchListings(ctx)

	s.catalogMu.Lock()
	if err == nil {
		s.catalog, s.catalogLoaded, s.catalogNext = newStockCatalog(listings), true, s.now().Add(stockCatalogRefresh)
	} else {
		s.catalogNext = s.now().Add(stockCatalogRetry)
	}
	s.catalogLoading = false
	s.catalogMu.Unlock()

	switch {
	case err == nil:
		s.logger.Info(ctx, eventStockCatalogLoaded, "stock catalog loaded", slog.Int("stocks", len(listings)))
	case errors.Is(err, errNoTradingAPI):
	default:
		s.logger.Warn(ctx, eventStockCatalogFailed, "stock catalog could not be loaded; keeping the previous one",
			slog.String("error", err.Error()))
	}
}

// fetchListings reads the asset list from the first trading API host that accepts the keys: paper
// trading keys work on one host, live trading keys on the other. Only one load runs at a time,
// so assetHost needs no lock.
func (s *Stocks) fetchListings(ctx context.Context) ([]stockListing, error) {
	if len(s.assetClients) == 0 {
		return nil, errNoTradingAPI
	}
	var err error
	for i := range s.assetClients {
		host := (s.assetHost + i) % len(s.assetClients)
		var assets []alpacaAsset
		assets, err = s.assetClients[host].assets(ctx)
		if errors.Is(err, errCredentialsRejected) {
			continue
		}
		if err != nil {
			return nil, err
		}
		s.assetHost = host
		listings := make([]stockListing, 0, len(assets))
		for _, asset := range assets {
			if listing, ok := listedStock(asset); ok {
				listings = append(listings, listing)
			}
		}
		if len(listings) == 0 {
			return nil, fmt.Errorf("%w: the asset list holds no listed stocks", ErrInvalidResponse)
		}
		return listings, nil
	}
	return nil, err
}

// searchRanked matches the symbol, the aliases and the name; an empty query lists the featured
// stocks.
func (s *Stocks) searchRanked(ctx context.Context, query string, limit int) ([]rankedSymbol, error) {
	catalog := s.currentCatalog(ctx, true)
	key := searchKey(query)
	if key == "" && strings.TrimSpace(query) != "" {
		return nil, nil // only punctuation
	}
	var matches []rankedSymbol
	for order, listing := range catalog.listings {
		rank, ok := listing.rank(key)
		if !ok {
			continue
		}
		// Names that start with the query as whole words come first: "circle" finds Circle
		// Internet Group before Circle8 Group.
		if rank == rankNamePrefix && !wordPrefix(listing.name, key) {
			order += len(catalog.listings)
		}
		matches = append(matches, rankedSymbol{info: catalog.bySymbol[listing.symbol], rank: rank, order: order})
	}
	sortRanked(matches)
	return matches[:min(limit, len(matches))], nil
}

// wordPrefix reports whether the letters and digits of name start with key and a word ends
// right after them.
func wordPrefix(name, key string) bool {
	matched := 0
	for _, r := range name {
		alphanumeric := searchKey(string(r)) != ""
		if matched == len(key) {
			return !alphanumeric
		}
		if alphanumeric {
			matched++
		}
	}
	return matched == len(key)
}

// SearchSymbols returns up to limit stocks matching query, best matches first.
func (s *Stocks) SearchSymbols(ctx context.Context, query string, limit int) ([]SymbolInfo, error) {
	matches, err := s.searchRanked(ctx, query, limit)
	return infosOf(matches), err
}

// Symbol returns the catalog entry of symbol, or ErrUnknownSymbol.
func (s *Stocks) Symbol(ctx context.Context, symbol string) (SymbolInfo, error) {
	if !ValidSymbolFormat(symbol) {
		return SymbolInfo{}, ErrUnknownSymbol
	}
	if info, ok := s.currentCatalog(ctx, false).bySymbol[symbol]; ok {
		return info, nil
	}
	if info, ok := s.currentCatalog(ctx, true).bySymbol[symbol]; ok {
		return info, nil
	}
	return SymbolInfo{}, ErrUnknownSymbol
}
