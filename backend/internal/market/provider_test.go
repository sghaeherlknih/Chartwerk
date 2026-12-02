package market

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// listProvider is a Provider with a fixed symbol list; every symbol's price is its list index.
type listProvider struct {
	symbols []string
	class   string
	err     error
	calls   [][]string
}

func (p *listProvider) SearchSymbols(_ context.Context, _ string, limit int) ([]SymbolInfo, error) {
	var result []SymbolInfo
	for _, symbol := range p.symbols[:min(limit, len(p.symbols))] {
		result = append(result, SymbolInfo{Symbol: symbol, AssetClass: p.class})
	}
	return result, nil
}

func (p *listProvider) Symbol(_ context.Context, symbol string) (SymbolInfo, error) {
	if p.err != nil {
		return SymbolInfo{}, p.err
	}
	for _, known := range p.symbols {
		if known == symbol {
			return SymbolInfo{Symbol: symbol, AssetClass: p.class}, nil
		}
	}
	return SymbolInfo{}, ErrUnknownSymbol
}

func (p *listProvider) Candles(_ context.Context, symbol, _ string, _ int, _ time.Time) (CandlePage, error) {
	return CandlePage{Candles: []Candle{{Close: float64(len(symbol))}}}, nil
}

func (p *listProvider) Tickers(_ context.Context, symbols []string) ([]Ticker, error) {
	p.calls = append(p.calls, symbols)
	result := make([]Ticker, 0, len(symbols))
	for _, symbol := range symbols {
		result = append(result, Ticker{Symbol: symbol, LastPrice: 1})
	}
	return result, nil
}

func TestMarketsRouteEachSymbolToItsProvider(t *testing.T) {
	stocks := &listProvider{symbols: []string{"AAPL", "QQQ"}, class: AssetClassStock}
	crypto := &listProvider{symbols: []string{"BTCUSDT", "ETHUSDT"}, class: AssetClassCrypto}
	markets := NewMarkets(stocks, crypto)
	ctx := context.Background()

	info, err := markets.Symbol(ctx, "ETHUSDT")
	require.NoError(t, err)
	assert.Equal(t, AssetClassCrypto, info.AssetClass)
	_, err = markets.Symbol(ctx, "NOPE")
	assert.ErrorIs(t, err, ErrUnknownSymbol)

	tickers, err := markets.Tickers(ctx, []string{"BTCUSDT", "AAPL", "ETHUSDT"})
	require.NoError(t, err)
	assert.Equal(t, []string{"BTCUSDT", "AAPL", "ETHUSDT"}, []string{tickers[0].Symbol, tickers[1].Symbol, tickers[2].Symbol})
	assert.Equal(t, [][]string{{"AAPL"}}, stocks.calls)
	assert.Equal(t, [][]string{{"BTCUSDT", "ETHUSDT"}}, crypto.calls)

	found, err := markets.SearchSymbols(ctx, "", 3)
	require.NoError(t, err)
	assert.Equal(t, []string{"AAPL", "QQQ", "BTCUSDT"}, []string{found[0].Symbol, found[1].Symbol, found[2].Symbol})
}

func TestMarketsReportProviderFailures(t *testing.T) {
	failing := &listProvider{err: errors.Join(ErrUnavailable, errors.New("down"))}
	markets := NewMarkets(failing, &listProvider{symbols: []string{"BTCUSDT"}})

	_, err := markets.Candles(context.Background(), "BTCUSDT", "1m", 10, time.Time{})

	assert.ErrorIs(t, err, ErrUnavailable, "a failing provider is not skipped as if it lacked the symbol")
}
