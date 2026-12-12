package market

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"
)

// Asset classes of the catalog.
const (
	AssetClassCrypto    = "crypto"
	AssetClassStock     = "stock"
	AssetClassCommodity = "commodity"
)

// Provider is one source of market data. Every provider delivers the app's common formats
// (SymbolInfo, Candle, Ticker), so charts, indicators, drawings and watchlists work the same for
// every source. Service serves crypto pairs (Binance) and, made by NewCommodities, the commodity
// contracts (Binance futures); Stocks serves US stocks (Alpaca).
type Provider interface {
	// SearchSymbols returns up to limit catalog entries matching query, best matches first.
	SearchSymbols(ctx context.Context, query string, limit int) ([]SymbolInfo, error)
	// Symbol returns the catalog entry of symbol, or ErrUnknownSymbol.
	Symbol(ctx context.Context, symbol string) (SymbolInfo, error)
	// Candles returns up to limit bars ending at endTime (zero: the latest bars), oldest first.
	Candles(ctx context.Context, symbol, interval string, limit int, endTime time.Time) (CandlePage, error)
	// Tickers returns the current statistics of the given symbols.
	Tickers(ctx context.Context, symbols []string) ([]Ticker, error)
	// searchRanked is SearchSymbols with the rank of each match, so Markets can merge providers.
	searchRanked(ctx context.Context, query string, limit int) ([]rankedSymbol, error)
}

var (
	_ Provider = (*Service)(nil)
	_ Provider = (*Stocks)(nil)
)

// Search ranks shared by the providers, best first.
const (
	// rankFeatured: an empty query lists the featured stocks first.
	rankFeatured = iota
	// rankExact: the symbol, a crypto base asset (BTC) or a stock alias (NASDAQ).
	rankExact
	rankSymbolPrefix
	// rankNamePrefix: a stock or commodity whose name or alias starts with the query.
	rankNamePrefix
	rankContains
	// rankListed: an empty query then lists the crypto pairs of the common quote currencies.
	rankListed
)

// rankedSymbol is one search match: its rank and its place in the provider's own order.
type rankedSymbol struct {
	info     SymbolInfo
	rank     int
	order    int
	provider int
}

// sortRanked orders matches by rank, then by provider, then by the provider's own order.
func sortRanked(matches []rankedSymbol) {
	slices.SortStableFunc(matches, func(a, b rankedSymbol) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(a.provider, b.provider), cmp.Compare(a.order, b.order))
	})
}

func infosOf(matches []rankedSymbol) []SymbolInfo {
	infos := make([]SymbolInfo, 0, len(matches))
	for _, match := range matches {
		infos = append(infos, match.info)
	}
	return infos
}

// Markets routes requests to the provider that lists the symbol. Providers are asked in the
// order given; the first that knows a symbol serves it. A symbol two providers list (a stock
// named like a crypto pair, e.g. ETHU) therefore belongs to the first, and the other's entry is
// left out of search results.
type Markets struct {
	providers []Provider
}

// NewMarkets combines the configured providers.
func NewMarkets(providers ...Provider) *Markets {
	return &Markets{providers: providers}
}

// SearchSymbols merges the matches of every provider by rank, up to limit. A provider that fails
// is left out while another one answers.
func (m *Markets) SearchSymbols(ctx context.Context, query string, limit int) ([]SymbolInfo, error) {
	var matches []rankedSymbol
	var failure error
	answered := false
	for index, provider := range m.providers {
		found, err := provider.searchRanked(ctx, query, limit)
		if err != nil {
			failure = cmp.Or(failure, err)
			continue
		}
		answered = true
		for _, match := range found {
			match.provider = index
			matches = append(matches, match)
		}
	}
	if !answered && failure != nil {
		return nil, failure
	}
	sortRanked(matches)
	results := make([]SymbolInfo, 0, min(limit, len(matches)))
	for _, match := range matches {
		if len(results) == limit {
			break
		}
		if m.listedBefore(ctx, match.info.Symbol, match.provider) {
			continue
		}
		results = append(results, match.info)
	}
	return results, nil
}

// listedBefore reports whether a provider ahead of index lists symbol, which then serves it.
func (m *Markets) listedBefore(ctx context.Context, symbol string, index int) bool {
	for _, provider := range m.providers[:index] {
		if _, err := provider.Symbol(ctx, symbol); err == nil {
			return true
		}
	}
	return false
}

// Symbol returns the catalog entry of symbol from the first provider that lists it.
func (m *Markets) Symbol(ctx context.Context, symbol string) (SymbolInfo, error) {
	_, info, err := m.providerOf(ctx, symbol)
	return info, err
}

// Candles returns bars of symbol from its provider.
func (m *Markets) Candles(ctx context.Context, symbol, interval string, limit int, endTime time.Time) (CandlePage, error) {
	provider, _, err := m.providerOf(ctx, symbol)
	if err != nil {
		return CandlePage{}, err
	}
	return provider.Candles(ctx, symbol, interval, limit, endTime)
}

// Tickers returns the statistics of symbols in the given order, each from its provider.
func (m *Markets) Tickers(ctx context.Context, symbols []string) ([]Ticker, error) {
	groups := make(map[Provider][]string)
	for _, symbol := range symbols {
		provider, _, err := m.providerOf(ctx, symbol)
		if err != nil {
			return nil, err
		}
		groups[provider] = append(groups[provider], symbol)
	}
	bySymbol := make(map[string]Ticker, len(symbols))
	for provider, group := range groups {
		tickers, err := provider.Tickers(ctx, group)
		if err != nil {
			return nil, err
		}
		for _, ticker := range tickers {
			bySymbol[ticker.Symbol] = ticker
		}
	}
	result := make([]Ticker, 0, len(symbols))
	for _, symbol := range symbols {
		if ticker, ok := bySymbol[symbol]; ok {
			result = append(result, ticker)
		}
	}
	return result, nil
}

// providerOf returns the first provider that lists symbol. A provider that cannot answer (its
// catalog does not load) does not hide the symbols of the others; when no provider lists the
// symbol, its failure is reported rather than an unknown symbol.
func (m *Markets) providerOf(ctx context.Context, symbol string) (Provider, SymbolInfo, error) {
	var failure error
	for _, provider := range m.providers {
		info, err := provider.Symbol(ctx, symbol)
		if err == nil {
			return provider, info, nil
		}
		if !errors.Is(err, ErrUnknownSymbol) {
			failure = cmp.Or(failure, err)
		}
	}
	if failure != nil {
		return nil, SymbolInfo{}, failure
	}
	return nil, SymbolInfo{}, ErrUnknownSymbol
}
