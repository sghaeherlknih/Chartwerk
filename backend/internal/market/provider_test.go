package market

import (
	"context"
	"errors"
	"strings"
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

func (p *listProvider) SearchSymbols(ctx context.Context, query string, limit int) ([]SymbolInfo, error) {
	matches, err := p.searchRanked(ctx, query, limit)
	return infosOf(matches), err
}

// searchRanked lists every symbol for an empty query (featured for stocks), else the symbols
// starting with the query.
func (p *listProvider) searchRanked(_ context.Context, query string, limit int) ([]rankedSymbol, error) {
	if p.err != nil {
		return nil, p.err
	}
	var result []rankedSymbol
	for order, symbol := range p.symbols {
		rank := rankSymbolPrefix
		switch {
		case query == "" && p.class == AssetClassStock:
			rank = rankFeatured
		case query == "":
			rank = rankListed
		case symbol == query:
			rank = rankExact
		case !strings.HasPrefix(symbol, query):
			continue
		}
		result = append(result, rankedSymbol{info: SymbolInfo{Symbol: symbol, AssetClass: p.class}, rank: rank, order: order})
	}
	sortRanked(result)
	return result[:min(limit, len(result))], nil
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
	markets := NewMarkets(crypto, stocks)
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
	assert.Equal(t, []string{"AAPL", "QQQ", "BTCUSDT"}, infoSymbols(found), "an empty query lists the featured stocks first")
}

func infoSymbols(infos []SymbolInfo) []string {
	result := make([]string, 0, len(infos))
	for _, info := range infos {
		result = append(result, info.Symbol)
	}
	return result
}

func TestMarketsMergeSearchResultsByRank(t *testing.T) {
	crypto := &listProvider{symbols: []string{"AAVEUSDT", "AUSDT"}, class: AssetClassCrypto}
	stocks := &listProvider{symbols: []string{"AA", "A", "AUSDT"}, class: AssetClassStock}
	markets := NewMarkets(crypto, stocks)

	found, err := markets.SearchSymbols(context.Background(), "A", 10)

	require.NoError(t, err)
	// The exact match first, then the prefixes provider by provider; the stock AUSDT is hidden by
	// the crypto pair of that name, which the symbol resolves to.
	assert.Equal(t, []string{"A", "AAVEUSDT", "AUSDT", "AA"}, infoSymbols(found))
	info, err := markets.Symbol(context.Background(), "AUSDT")
	require.NoError(t, err)
	assert.Equal(t, AssetClassCrypto, info.AssetClass)
}

func TestMarketsKeepServingWhenOneProviderFails(t *testing.T) {
	failing := &listProvider{err: errors.Join(ErrUnavailable, errors.New("down"))}
	markets := NewMarkets(failing, &listProvider{symbols: []string{"AAPL"}, class: AssetClassStock})
	ctx := context.Background()

	_, err := markets.Candles(ctx, "AAPL", "1m", 10, time.Time{})
	require.NoError(t, err, "the other provider still serves its symbols")
	found, err := markets.SearchSymbols(ctx, "AA", 10)
	require.NoError(t, err)
	assert.Equal(t, []string{"AAPL"}, infoSymbols(found))

	_, err = markets.Candles(ctx, "BTCUSDT", "1m", 10, time.Time{})
	assert.ErrorIs(t, err, ErrUnavailable, "a symbol nobody lists is not reported unknown while a provider is down")
	_, err = NewMarkets(failing).SearchSymbols(ctx, "BTC", 10)
	assert.ErrorIs(t, err, ErrUnavailable)
}
