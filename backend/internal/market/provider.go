package market

import (
	"context"
	"errors"
	"time"
)

// Asset classes of the catalog.
const (
	AssetClassCrypto = "crypto"
	AssetClassStock  = "stock"
)

// Provider is one source of market data. Every provider delivers the app's common formats
// (SymbolInfo, Candle, Ticker), so charts, indicators, drawings and watchlists work the same for
// every source. Service serves crypto pairs (Binance); Stocks serves US stocks (Alpaca).
type Provider interface {
	// SearchSymbols returns up to limit catalog entries matching query, best matches first.
	SearchSymbols(ctx context.Context, query string, limit int) ([]SymbolInfo, error)
	// Symbol returns the catalog entry of symbol, or ErrUnknownSymbol.
	Symbol(ctx context.Context, symbol string) (SymbolInfo, error)
	// Candles returns up to limit bars ending at endTime (zero: the latest bars), oldest first.
	Candles(ctx context.Context, symbol, interval string, limit int, endTime time.Time) (CandlePage, error)
	// Tickers returns the current statistics of the given symbols.
	Tickers(ctx context.Context, symbols []string) ([]Ticker, error)
}

var (
	_ Provider = (*Service)(nil)
	_ Provider = (*Stocks)(nil)
)

// Markets routes requests to the provider that lists the symbol. Providers are asked in the
// order given; the first that knows a symbol serves it, and search results keep that order.
type Markets struct {
	providers []Provider
}

// NewMarkets combines the configured providers.
func NewMarkets(providers ...Provider) *Markets {
	return &Markets{providers: providers}
}

// SearchSymbols lists the matches of every provider, provider by provider, up to limit.
func (m *Markets) SearchSymbols(ctx context.Context, query string, limit int) ([]SymbolInfo, error) {
	results := make([]SymbolInfo, 0, limit)
	for _, provider := range m.providers {
		if len(results) >= limit {
			break
		}
		found, err := provider.SearchSymbols(ctx, query, limit-len(results))
		if err != nil {
			return nil, err
		}
		results = append(results, found...)
	}
	return results, nil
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

func (m *Markets) providerOf(ctx context.Context, symbol string) (Provider, SymbolInfo, error) {
	for _, provider := range m.providers {
		info, err := provider.Symbol(ctx, symbol)
		if err == nil {
			return provider, info, nil
		}
		if !errors.Is(err, ErrUnknownSymbol) {
			return nil, SymbolInfo{}, err
		}
	}
	return nil, SymbolInfo{}, ErrUnknownSymbol
}
