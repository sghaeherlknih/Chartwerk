package market

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/logging"
)

// syntheticFuturesInfo lists made-up contracts in the futures provider's shape: two offered
// commodities, one offered commodity that is halted, a commodity that is not offered and a coin.
const syntheticFuturesInfo = `{"symbols":[
 {"symbol":"XAUUSDT","status":"TRADING","contractType":"TRADIFI_PERPETUAL","underlyingType":"COMMODITY","baseAsset":"XAU","quoteAsset":"USDT","filters":[{"filterType":"PRICE_FILTER","tickSize":"0.01"}]},
 {"symbol":"COPPERUSDT","status":"TRADING","contractType":"TRADIFI_PERPETUAL","underlyingType":"COMMODITY","baseAsset":"COPPER","quoteAsset":"USDT","filters":[{"filterType":"PRICE_FILTER","tickSize":"0.00100"}]},
 {"symbol":"XAGUSDT","status":"SETTLING","contractType":"TRADIFI_PERPETUAL","underlyingType":"COMMODITY","baseAsset":"XAG","quoteAsset":"USDT","filters":[]},
 {"symbol":"NATGASUSDT","status":"TRADING","contractType":"TRADIFI_PERPETUAL","underlyingType":"COMMODITY","baseAsset":"NATGAS","quoteAsset":"USDT","filters":[]},
 {"symbol":"BTCUSDT","status":"TRADING","contractType":"PERPETUAL","underlyingType":"COIN","baseAsset":"BTC","quoteAsset":"USDT","filters":[]}
]}`

// fakeCommodityProvider imitates the futures provider's REST API with synthetic data and records the paths
// and queries it was asked.
type fakeCommodityProvider struct {
	server *httptest.Server

	mu       sync.Mutex
	requests []string
}

func newFakeCommodityProvider(t *testing.T) *fakeCommodityProvider {
	t.Helper()
	fake := &fakeCommodityProvider{}
	mux := http.NewServeMux()
	mux.HandleFunc("/fapi/v1/exchangeInfo", func(w http.ResponseWriter, r *http.Request) {
		fake.record(r)
		_, _ = io.WriteString(w, syntheticFuturesInfo)
	})
	mux.HandleFunc("/fapi/v1/klines", func(w http.ResponseWriter, r *http.Request) {
		fake.record(r)
		_, _ = io.WriteString(w, `[[1700000000000,"20.5","21","20","20.75","3.5",1700000059999,"70",9,"1.25","25","0"],
			[1700000060000,"20.75","22","20.5","21.5","2",1700000119999,"43",4,"1","21","0"]]`)
	})
	mux.HandleFunc("/fapi/v1/ticker/24hr", func(w http.ResponseWriter, r *http.Request) {
		fake.record(r)
		symbol := r.URL.Query().Get("symbol")
		_, _ = io.WriteString(w, `{"symbol":"`+symbol+`","lastPrice":"21.5","openPrice":"20","highPrice":"22","lowPrice":"19.5",
			"volume":"100","quoteVolume":"2100","priceChangePercent":"7.5","count":42}`)
	})
	fake.server = httptest.NewServer(mux)
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *fakeCommodityProvider) record(r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.URL.Path+"?"+r.URL.RawQuery)
}

func (f *fakeCommodityProvider) asked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

func newTestCommodities(t *testing.T, fake *fakeCommodityProvider) *Service {
	t.Helper()
	return NewCommodities(fake.server.URL, 2*time.Second, logging.New(io.Discard, slog.LevelDebug))
}

func TestCommoditiesListOnlyTheOfferedContractsThatTrade(t *testing.T) {
	commodities := newTestCommodities(t, newFakeCommodityProvider(t))

	gold, err := commodities.Symbol(context.Background(), "XAUUSDT")
	require.NoError(t, err)
	assert.Equal(t, SymbolInfo{Symbol: "XAUUSDT", Base: "XAU", Quote: "USDT", PricePrecision: 2, AssetClass: AssetClassCommodity, Name: "Gold"}, gold)
	copper, err := commodities.Symbol(context.Background(), "COPPERUSDT")
	require.NoError(t, err)
	assert.Equal(t, 3, copper.PricePrecision, "decimals of the price tick")
	assert.Equal(t, "Copper", copper.Name)

	for _, symbol := range []string{"XAGUSDT", "NATGASUSDT", "BTCUSDT"} {
		_, err := commodities.Symbol(context.Background(), symbol)
		assert.ErrorIs(t, err, ErrUnknownSymbol, "%s: halted, not offered or no commodity", symbol)
	}
}

func TestCommoditiesAreFoundByTheirNamesInBothLanguages(t *testing.T) {
	commodities := newTestCommodities(t, newFakeCommodityProvider(t))
	find := func(query string) []string {
		t.Helper()
		results, err := commodities.SearchSymbols(context.Background(), query, 10)
		require.NoError(t, err)
		symbols := []string{}
		for _, info := range results {
			symbols = append(symbols, info.Symbol)
		}
		return symbols
	}

	assert.Equal(t, []string{"XAUUSDT"}, find("Gold"))
	assert.Equal(t, []string{"XAUUSDT"}, find("go"), "the start of a name is enough")
	assert.Equal(t, []string{"XAUUSDT"}, find("xau"), "the base asset")
	assert.Equal(t, []string{"COPPERUSDT"}, find("Kupfer"))
	assert.Equal(t, []string{"COPPERUSDT"}, find("copper"))
	assert.Empty(t, find("old"), "names match from their start only")
	assert.Empty(t, find("silber"), "silver is halted in the synthetic catalog")
}

func TestCommodityBarsComeFromTheFuturesProviderWithoutSecondBars(t *testing.T) {
	fake := newFakeCommodityProvider(t)
	commodities := newTestCommodities(t, fake)

	page, err := commodities.Candles(context.Background(), "XAUUSDT", "1m", 2, time.Time{})

	require.NoError(t, err)
	require.Len(t, page.Candles, 2)
	assert.Equal(t, Candle{Time: 1700000000, Open: 20.5, High: 21, Low: 20, Close: 20.75, Volume: 3.5, BuyVolume: ptr(1.25)}, page.Candles[0])
	assert.Contains(t, fake.asked(), "/fapi/v1/klines?"+url.Values{"interval": {"1m"}, "limit": {"2"}, "symbol": {"XAUUSDT"}}.Encode())

	_, err = commodities.Candles(context.Background(), "XAUUSDT", "1s", 2, time.Time{})
	assert.ErrorIs(t, err, ErrUnsupportedInterval)
	_, err = commodities.Candles(context.Background(), "XAUUSDT", "10s", 2, time.Time{})
	assert.ErrorIs(t, err, ErrUnsupportedInterval, "built from second bars")
	assert.False(t, CommodityIntervalSupported(mustInterval(t, "30s")))
	assert.True(t, CommodityIntervalSupported(mustInterval(t, "45m")))
}

func TestCommodityTickersAreReadOneSymbolAtATime(t *testing.T) {
	fake := newFakeCommodityProvider(t)
	commodities := newTestCommodities(t, fake)

	tickers, err := commodities.Tickers(context.Background(), []string{"XAUUSDT", "COPPERUSDT"})

	require.NoError(t, err)
	require.Len(t, tickers, 2)
	assert.Equal(t, Ticker{Symbol: "XAUUSDT", LastPrice: 21.5, OpenPrice: 20, HighPrice: 22, LowPrice: 19.5, Volume: 100, QuoteVolume: 2100, ChangePercent: 7.5}, tickers[0])
	assert.Equal(t, "COPPERUSDT", tickers[1].Symbol)
	assert.Contains(t, fake.asked(), "/fapi/v1/ticker/24hr?symbol=XAUUSDT")
	assert.Contains(t, fake.asked(), "/fapi/v1/ticker/24hr?symbol=COPPERUSDT")

	_, err = commodities.Tickers(context.Background(), []string{"BTCUSDT"})
	assert.ErrorIs(t, err, ErrUnknownSymbol, "only contracts of the catalog reach the provider")
}

func TestMarketsRouteCommoditiesToTheirProvider(t *testing.T) {
	crypto, _ := newTestService(t, newFakeProvider(t))
	markets := NewMarkets(crypto, newTestCommodities(t, newFakeCommodityProvider(t)))

	gold, err := markets.Symbol(context.Background(), "XAUUSDT")
	require.NoError(t, err)
	assert.Equal(t, AssetClassCommodity, gold.AssetClass)
	pair, err := markets.Symbol(context.Background(), "BTCUSDT")
	require.NoError(t, err)
	assert.Equal(t, AssetClassCrypto, pair.AssetClass, "the coin's perpetual is no commodity")

	found, err := markets.SearchSymbols(context.Background(), "gold", 10)
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, "XAUUSDT", found[0].Symbol)
}

func TestAnOutageOfTheFuturesProviderLeavesOtherSymbolsAlone(t *testing.T) {
	crypto, _ := newTestService(t, newFakeProvider(t))
	down := NewCommodities("http://127.0.0.1:1", 2*time.Second, logging.New(io.Discard, slog.LevelDebug))
	markets := NewMarkets(crypto, down)

	_, err := markets.Symbol(context.Background(), "NOPEUSDT")
	assert.ErrorIs(t, err, ErrUnknownSymbol, "no commodity has that name, so the futures provider is not asked")
	_, err = markets.Symbol(context.Background(), "XAUUSDT")
	assert.ErrorIs(t, err, ErrUnavailable, "the gold contract may exist")
	found, err := markets.SearchSymbols(context.Background(), "btc", 10)
	require.NoError(t, err)
	assert.NotEmpty(t, found, "the crypto pairs are still found")
}
