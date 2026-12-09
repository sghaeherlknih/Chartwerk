package market

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/logging"
)

// fakeProvider imitates the provider's REST API with synthetic data.
type fakeProvider struct {
	server        *httptest.Server
	klineCalls    atomic.Int32
	tickerCalls   atomic.Int32
	symbolCalls   atomic.Int32
	klineStatus   atomic.Int32
	symbolsStatus atomic.Int32
	lastQuery     atomic.Value
}

const syntheticExchangeInfo = `{"symbols":[
 {"symbol":"BTCUSDT","status":"TRADING","baseAsset":"BTC","quoteAsset":"USDT","filters":[{"filterType":"PRICE_FILTER","tickSize":"0.01000000"}]},
 {"symbol":"BTCEUR","status":"TRADING","baseAsset":"BTC","quoteAsset":"EUR","filters":[{"filterType":"PRICE_FILTER","tickSize":"0.10000000"}]},
 {"symbol":"ETHBTC","status":"TRADING","baseAsset":"ETH","quoteAsset":"BTC","filters":[{"filterType":"PRICE_FILTER","tickSize":"0.00001000"}]},
 {"symbol":"ETHUSDT","status":"TRADING","baseAsset":"ETH","quoteAsset":"USDT","filters":[{"filterType":"PRICE_FILTER","tickSize":"0.01000000"}]},
 {"symbol":"OLDCOIN","status":"BREAK","baseAsset":"OLD","quoteAsset":"USDT","filters":[]},
 {"symbol":"bad symbol","status":"TRADING","baseAsset":"X","quoteAsset":"Y","filters":[]}
]}`

func newFakeProvider(t *testing.T) *fakeProvider {
	t.Helper()
	provider := &fakeProvider{}
	provider.klineStatus.Store(http.StatusOK)
	provider.symbolsStatus.Store(http.StatusOK)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v3/exchangeInfo", func(w http.ResponseWriter, _ *http.Request) {
		provider.symbolCalls.Add(1)
		w.WriteHeader(int(provider.symbolsStatus.Load()))
		_, _ = w.Write([]byte(syntheticExchangeInfo))
	})
	mux.HandleFunc("/api/v3/klines", func(w http.ResponseWriter, r *http.Request) {
		provider.klineCalls.Add(1)
		provider.lastQuery.Store(r.URL.RawQuery)
		w.WriteHeader(int(provider.klineStatus.Load()))
		_, _ = w.Write([]byte(`[[1700000000000,"100.5","110","95","105.25","12.5",1700000059999,"0",1,"7.25","0","0"],
			[1700000060000,"105.25","106","104","105","3",1700000119999,"0",1,"0","0","0"]]`))
	})
	mux.HandleFunc("/api/v3/ticker/24hr", func(w http.ResponseWriter, r *http.Request) {
		provider.tickerCalls.Add(1)
		provider.lastQuery.Store(r.URL.RawQuery)
		_, _ = w.Write([]byte(`[{"symbol":"BTCUSDT","lastPrice":"105","openPrice":"100","highPrice":"110","lowPrice":"95",
			"volume":"1000","quoteVolume":"100000","priceChangePercent":"5.0"}]`))
	})
	provider.server = httptest.NewServer(mux)
	t.Cleanup(provider.server.Close)
	return provider
}

func newTestService(t *testing.T, provider *fakeProvider) (*Service, *bytes.Buffer) {
	t.Helper()
	logs := &bytes.Buffer{}
	return NewService(provider.server.URL, 2*time.Second, logging.New(logs, slog.LevelDebug)), logs
}

func TestSearchSymbolsRanksExactBaseAndPartialMatches(t *testing.T) {
	service, _ := newTestService(t, newFakeProvider(t))

	results, err := service.SearchSymbols(context.Background(), "btc", 10)

	require.NoError(t, err)
	symbols := make([]string, 0, len(results))
	for _, info := range results {
		symbols = append(symbols, info.Symbol)
	}
	assert.Equal(t, []string{"BTCUSDT", "BTCEUR", "ETHBTC"}, symbols, "base matches by quote rank, then partial matches")
}

func TestSearchSymbolsSkipsHaltedAndMalformedSymbols(t *testing.T) {
	service, _ := newTestService(t, newFakeProvider(t))

	results, err := service.SearchSymbols(context.Background(), "", 50)

	require.NoError(t, err)
	for _, info := range results {
		assert.NotEqual(t, "OLDCOIN", info.Symbol)
		assert.True(t, ValidSymbolFormat(info.Symbol))
	}
}

func TestSearchSymbolsHonoursTheLimit(t *testing.T) {
	service, _ := newTestService(t, newFakeProvider(t))

	results, err := service.SearchSymbols(context.Background(), "", 2)

	require.NoError(t, err)
	assert.Len(t, results, 2)
}

func TestSymbolReportsPrecisionAndRejectsUnknownSymbols(t *testing.T) {
	service, _ := newTestService(t, newFakeProvider(t))

	info, err := service.Symbol(context.Background(), "ETHBTC")
	require.NoError(t, err)
	assert.Equal(t, 5, info.PricePrecision)

	_, err = service.Symbol(context.Background(), "NOPEUSDT")
	assert.ErrorIs(t, err, ErrUnknownSymbol)
	_, err = service.Symbol(context.Background(), "btcusdt; DROP")
	assert.ErrorIs(t, err, ErrUnknownSymbol)
}

func TestCatalogIsLoadedOnceAndKeptWhenARefreshFails(t *testing.T) {
	provider := newFakeProvider(t)
	service, logs := newTestService(t, provider)
	ctx := context.Background()
	now := time.Now()
	service.now = func() time.Time { return now }

	_, err := service.Symbol(ctx, "BTCUSDT")
	require.NoError(t, err)
	_, err = service.Symbol(ctx, "ETHUSDT")
	require.NoError(t, err)
	assert.EqualValues(t, 1, provider.symbolCalls.Load(), "the catalog is cached")

	provider.symbolsStatus.Store(http.StatusInternalServerError)
	now = now.Add(2 * time.Hour)
	_, err = service.Symbol(ctx, "BTCUSDT")

	assert.NoError(t, err, "a failed refresh keeps the previous catalog")
	assert.Contains(t, logs.String(), "market.catalog_refresh_failed")
}

func TestCandlesAreParsedAndCached(t *testing.T) {
	provider := newFakeProvider(t)
	service, _ := newTestService(t, provider)
	ctx := context.Background()

	page, err := service.Candles(ctx, "BTCUSDT", "1m", 2, time.Time{})
	require.NoError(t, err)
	_, err = service.Candles(ctx, "BTCUSDT", "1m", 2, time.Time{})
	require.NoError(t, err)

	require.Len(t, page.Candles, 2)
	assert.True(t, page.HasMore, "a full page means older bars may exist")
	assert.Equal(t, Candle{Time: 1700000000, Open: 100.5, High: 110, Low: 95, Close: 105.25, Volume: 12.5, BuyVolume: ptr(7.25)}, page.Candles[0])
	assert.EqualValues(t, 1, provider.klineCalls.Load(), "identical requests within the cache time hit the provider once")
	assert.Contains(t, provider.lastQuery.Load(), "symbol=BTCUSDT")
	assert.Contains(t, provider.lastQuery.Load(), "interval=1m")
}

func TestCandlesPassTheEndTimeForHistory(t *testing.T) {
	provider := newFakeProvider(t)
	service, _ := newTestService(t, provider)

	_, err := service.Candles(context.Background(), "BTCUSDT", "1h", 500, time.UnixMilli(1700000000000))

	require.NoError(t, err)
	assert.Contains(t, provider.lastQuery.Load(), "endTime=1700000000000")
}

func TestCandlesForUnknownSymbolsNeverReachTheProvider(t *testing.T) {
	provider := newFakeProvider(t)
	service, _ := newTestService(t, provider)

	_, err := service.Candles(context.Background(), "NOPEUSDT", "1m", 10, time.Time{})

	assert.ErrorIs(t, err, ErrUnknownSymbol)
	assert.Zero(t, provider.klineCalls.Load())
}

func TestTickersAreFetchedInOneBatchAndCached(t *testing.T) {
	provider := newFakeProvider(t)
	service, _ := newTestService(t, provider)
	ctx := context.Background()

	tickers, err := service.Tickers(ctx, []string{"BTCUSDT"})
	require.NoError(t, err)
	_, err = service.Tickers(ctx, []string{"BTCUSDT"})
	require.NoError(t, err)

	require.Len(t, tickers, 1)
	assert.Equal(t, 105.0, tickers[0].LastPrice)
	assert.Equal(t, 5.0, tickers[0].ChangePercent)
	assert.EqualValues(t, 1, provider.tickerCalls.Load())
	assert.Contains(t, provider.lastQuery.Load(), "symbols=%5B%22BTCUSDT%22%5D")
}

func TestProviderFailuresOpenTheCircuitBreaker(t *testing.T) {
	provider := newFakeProvider(t)
	service, _ := newTestService(t, provider)
	ctx := context.Background()
	_, err := service.Symbol(ctx, "BTCUSDT")
	require.NoError(t, err)
	provider.klineStatus.Store(http.StatusBadGateway)

	for i := 0; i < breakerThreshold; i++ {
		_, err = service.Candles(ctx, "BTCUSDT", "5m", 10+i, time.Time{})
		require.ErrorIs(t, err, ErrUnavailable)
	}
	callsBefore := provider.klineCalls.Load()
	_, err = service.Candles(ctx, "BTCUSDT", "5m", 50, time.Time{})

	assert.ErrorIs(t, err, ErrUnavailable)
	assert.Equal(t, callsBefore, provider.klineCalls.Load(), "an open breaker stops calls to the failing provider")
}

func TestRequestsTheCallerCanceledLeaveTheCircuitBreakerClosed(t *testing.T) {
	provider := newFakeProvider(t)
	service, _ := newTestService(t, provider)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	// A reload while the catalog loads, then quick symbol switches while candles load.
	for range breakerThreshold + 1 {
		_, err := service.Symbol(canceled, "BTCUSDT")
		require.Error(t, err)
	}
	_, err := service.Symbol(context.Background(), "BTCUSDT")
	require.NoError(t, err, "the catalog still loads for the next caller")
	for i := range breakerThreshold + 1 {
		_, err = service.Candles(canceled, "BTCUSDT", "5m", 10+i, time.Time{})
		require.Error(t, err)
	}
	callsBefore := provider.klineCalls.Load()
	_, err = service.Candles(context.Background(), "BTCUSDT", "5m", 50, time.Time{})

	require.NoError(t, err)
	assert.Equal(t, callsBefore+1, provider.klineCalls.Load(), "the provider is still asked")
}

func TestRateLimitResponsesPauseRequests(t *testing.T) {
	provider := newFakeProvider(t)
	service, _ := newTestService(t, provider)
	ctx := context.Background()
	_, err := service.Symbol(ctx, "BTCUSDT")
	require.NoError(t, err)
	provider.klineStatus.Store(http.StatusTooManyRequests)

	_, err = service.Candles(ctx, "BTCUSDT", "15m", 10, time.Time{})
	require.ErrorIs(t, err, ErrUnavailable)
	provider.klineStatus.Store(http.StatusOK)
	_, err = service.Candles(ctx, "BTCUSDT", "15m", 11, time.Time{})

	assert.ErrorIs(t, err, ErrUnavailable, "after a 429 the client waits before asking again")
}

func TestMalformedAndOversizedResponsesAreRejected(t *testing.T) {
	cases := map[string]string{
		"not json":          `<html>maintenance</html>`,
		"too few fields":    `[[1700000000000,"1","2"]]`,
		"price is not text": `[[1700000000000,1,"2","3","4","5",1700000059999,"0",1,"0","0","0"]]`,
		"price is nan":      `[[1700000000000,"NaN","2","3","4","5",1700000059999,"0",1,"0","0","0"]]`,
		"no taker volume":   `[[1700000000000,"1","2","3","4","5",1700000059999,"0",1]]`,
		"taker volume nan":  `[[1700000000000,"1","2","3","4","5",1700000059999,"0",1,"NaN","0","0"]]`,
		"oversized":         `[` + strings.Repeat(`[1,"1","1","1","1","1"],`, 120000) + `[1,"1","1","1","1","1"]]`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(body))
			}))
			defer server.Close()
			client := newBinanceClient(server.URL, 2*time.Second)

			_, err := client.candles(context.Background(), "BTCUSDT", "1m", 10, time.Time{})

			assert.ErrorIs(t, err, ErrInvalidResponse)
		})
	}
}

func TestSlowProvidersTimeOut(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
	}))
	defer server.Close()
	defer close(release)
	client := newBinanceClient(server.URL, 100*time.Millisecond)
	startedAt := time.Now()

	_, err := client.candles(context.Background(), "BTCUSDT", "1m", 10, time.Time{})

	assert.ErrorIs(t, err, ErrUnavailable)
	assert.Less(t, time.Since(startedAt), 2*time.Second)
}

func TestDecimalsOf(t *testing.T) {
	assert.Equal(t, 2, decimalsOf("0.01000000"))
	assert.Equal(t, 8, decimalsOf("0.00000001"))
	assert.Equal(t, 0, decimalsOf("1.00000000"))
	assert.Equal(t, 0, decimalsOf("10"))
}

func TestIntervalAndSymbolValidation(t *testing.T) {
	for _, valid := range []string{"1s", "1m", "15m", "4h", "1d", "1w", "1M", "2m", "10s", "3M"} {
		assert.True(t, ValidInterval(valid), valid)
	}
	for _, invalid := range []string{"", "97m", "1y", "1S", "60", "1m&x=1"} {
		assert.False(t, ValidInterval(invalid), invalid)
	}
	assert.True(t, ValidSymbolFormat("BTCUSDT"))
	for _, invalid := range []string{"", "b", "btcusdt", "BTC/USDT", "BTC USDT", strings.Repeat("A", 21), "../x"} {
		assert.False(t, ValidSymbolFormat(invalid), invalid)
	}
}
