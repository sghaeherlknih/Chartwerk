package handlers_test

import (
	"bufio"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/config"
	"backend/internal/testsupport/fakemarket"
	"backend/internal/testsupport/testserver"
)

// marketServer starts the backend wired to a fake market data provider and signs in.
func marketServer(t *testing.T) (*testserver.Server, *testserver.Client, *fakemarket.Provider) {
	t.Helper()
	provider := fakemarket.New(t)
	server := testserver.NewServerWith(t, func(cfg *config.Config) {
		cfg.Market.RESTURL = provider.REST.URL
		cfg.Market.StreamURL = provider.StreamURL()
	})
	return server, server.AdminClient(), provider
}

func TestSymbolSearchReturnsCatalogMatches(t *testing.T) {
	_, client, _ := marketServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/symbols?query=btc&limit=5", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	assert.JSONEq(t, `{"items":[{"symbol":"BTCUSDT","base":"BTC","quote":"USDT","pricePrecision":2,"assetClass":"crypto"}]}`, string(response.Body))
}

func TestSymbolSearchValidatesItsInput(t *testing.T) {
	_, client, _ := marketServer(t)

	for _, query := range []string{"query=%3Cscript%3E", "query=%22x%22", "query=" + strings.Repeat("A", 41), "limit=0", "limit=51"} {
		response := client.Do(http.MethodGet, "/api/v1/market/symbols?"+query, nil)

		assert.Equal(t, http.StatusBadRequest, response.Status, query)
		assert.Equal(t, "request.validation_failed", response.ErrorCode(), query)
	}
}

func TestCandlesReturnSymbolInfoAndBars(t *testing.T) {
	_, client, _ := marketServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/candles?symbol=btcusdt&interval=1m&limit=1", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	assert.JSONEq(t, `{
		"symbol":{"symbol":"BTCUSDT","base":"BTC","quote":"USDT","pricePrecision":2,"assetClass":"crypto"},
		"interval":"1m",
		"candles":[{"time":1700000000,"open":100,"high":110,"low":90,"close":105,"volume":12,"buyVolume":7}],
		"hasMore":true
	}`, string(response.Body))
}

func TestCandlesBuildCustomIntervalsFromNativeBars(t *testing.T) {
	_, client, _ := marketServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/candles?symbol=BTCUSDT&interval=45m&limit=10", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	// The fake provider has a single bar, so the start of data is reached.
	assert.JSONEq(t, `{
		"symbol":{"symbol":"BTCUSDT","base":"BTC","quote":"USDT","pricePrecision":2,"assetClass":"crypto"},
		"interval":"45m",
		"candles":[{"time":1699998300,"open":100,"high":110,"low":90,"close":105,"volume":12,"buyVolume":7}],
		"hasMore":false
	}`, string(response.Body))
}

func TestCandlesRejectIntervalsThatCannotBeBuilt(t *testing.T) {
	_, client, _ := marketServer(t)

	for _, interval := range []string{"97m", "60s", "1y", "13M"} {
		response := client.Do(http.MethodGet, "/api/v1/market/candles?symbol=BTCUSDT&interval="+interval, nil)

		assert.Equal(t, http.StatusBadRequest, response.Status, interval)
		assert.Equal(t, "request.validation_failed", response.ErrorCode(), interval)
	}
}

func TestCandlesValidateSymbolIntervalLimitAndEndTime(t *testing.T) {
	_, client, _ := marketServer(t)
	cases := map[string]string{
		"symbol=BTC/USDT&interval=1m":                       "symbol",
		"symbol=BTCUSDT&interval=97m":                       "interval",
		"symbol=BTCUSDT&interval=1m&limit=1001":             "limit",
		"symbol=BTCUSDT&interval=1m&endTime=yesterday":      "endTime",
		"symbol=BTCUSDT&interval=1m&endTime=1000":           "endTime",
		"symbol=BTCUSDT&interval=1m&endTime=99999999999999": "endTime",
	}
	for query, field := range cases {
		response := client.Do(http.MethodGet, "/api/v1/market/candles?"+query, nil)

		assert.Equal(t, http.StatusBadRequest, response.Status, query)
		assert.Contains(t, fieldIssues(t, response), field, query)
	}
}

func TestCandlesOfUnknownSymbolsAre404(t *testing.T) {
	_, client, _ := marketServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/candles?symbol=NOPEUSDT&interval=1m", nil)

	assert.Equal(t, http.StatusNotFound, response.Status)
	assert.Equal(t, "market.unknown_symbol", response.ErrorCode())
}

func TestTickersValidateTheSymbolList(t *testing.T) {
	_, client, _ := marketServer(t)
	tooMany := strings.TrimSuffix(strings.Repeat("BTCUSDT,", 51), ",")

	ok := client.Do(http.MethodGet, "/api/v1/market/tickers?symbols=BTCUSDT", nil)
	invalid := client.Do(http.MethodGet, "/api/v1/market/tickers?symbols=BTCUSDT,../x", nil)
	excessive := client.Do(http.MethodGet, "/api/v1/market/tickers?symbols="+tooMany, nil)

	require.Equal(t, http.StatusOK, ok.Status, string(ok.Body))
	assert.Contains(t, string(ok.Body), `"lastPrice":105`)
	assert.Equal(t, http.StatusBadRequest, invalid.Status)
	assert.Equal(t, http.StatusBadRequest, excessive.Status)
}

func TestProviderOutagesAre503WithoutDetails(t *testing.T) {
	server, client, provider := marketServer(t)
	provider.FailREST()

	response := client.Do(http.MethodGet, "/api/v1/market/candles?symbol=BTCUSDT&interval=1m", nil)

	assert.Equal(t, http.StatusServiceUnavailable, response.Status)
	assert.Equal(t, "market.unavailable", response.ErrorCode())
	assert.NotContains(t, string(response.Body), "127.0.0.1", "provider addresses must not leak")
	assert.Contains(t, server.Logs(), "request.internal_error")
}

func TestMarketDataRequiresSignIn(t *testing.T) {
	server, _, _ := marketServer(t)

	response := server.NewClient().Do(http.MethodGet, "/api/v1/market/symbols?query=btc", nil)

	assert.Equal(t, http.StatusUnauthorized, response.Status)
}

// readEvent reads one Server-Sent Event (name and data) from the stream.
func readEvent(t *testing.T, reader *bufio.Reader) (string, string) {
	t.Helper()
	var name, data string
	for {
		line, err := reader.ReadString('\n')
		require.NoError(t, err)
		line = strings.TrimRight(line, "\n")
		switch {
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		case line == "" && name != "":
			return name, data
		}
	}
}

func TestLiveStreamSendsStatusThenCandleUpdates(t *testing.T) {
	_, client, provider := marketServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	response := client.OpenStream(ctx, "/api/v1/market/stream?symbol=BTCUSDT&interval=1m")
	defer func() { _ = response.Body.Close() }()

	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.Equal(t, "text/event-stream", response.Header.Get("Content-Type"))
	assert.Contains(t, response.Header.Get("Cache-Control"), "no-transform")
	reader := bufio.NewReader(response.Body)
	name, _ := readEvent(t, reader)
	assert.Equal(t, "status", name)

	assert.ElementsMatch(t, []string{"btcusdt@kline_1m", "btcusdt@miniTicker"}, provider.WaitForSubscribe(t))
	provider.Push(t, "btcusdt@kline_1m",
		`{"e":"kline","E":1700000061000,"s":"BTCUSDT","k":{"t":1700000060000,"T":1700000119999,"s":"BTCUSDT","i":"1m",`+
			`"f":1,"L":2,"o":"105","c":"107.5","h":"108","l":"104","v":"2","n":2,"x":false,"q":"1","V":"1","Q":"1","B":"0"}}`)

	for {
		name, data := readEvent(t, reader)
		if name != "candle" {
			continue
		}
		assert.JSONEq(t, `{"symbol":"BTCUSDT","interval":"1m","closed":false,
			"candle":{"time":1700000060,"open":105,"high":108,"low":104,"close":107.5,"volume":2,"buyVolume":1}}`, data)
		return
	}
}

func TestLiveStreamAggregatesCustomIntervalsFromTheBaseStream(t *testing.T) {
	_, client, provider := marketServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	response := client.OpenStream(ctx, "/api/v1/market/stream?symbol=BTCUSDT&interval=4m")
	defer func() { _ = response.Body.Close() }()

	require.Equal(t, http.StatusOK, response.StatusCode)
	reader := bufio.NewReader(response.Body)
	assert.ElementsMatch(t, []string{"btcusdt@kline_1m", "btcusdt@miniTicker"}, provider.WaitForSubscribe(t))
	// The forming four-minute bar opened at 1699999920; the provider's REST bar at 1700000000
	// (open 100, high 110, low 90, volume 12, of it 7 bought by takers) was loaded as its first
	// base bar.
	provider.Push(t, "btcusdt@kline_1m",
		`{"e":"kline","E":1700000061000,"s":"BTCUSDT","k":{"t":1700000060000,"T":1700000119999,"s":"BTCUSDT","i":"1m",`+
			`"f":1,"L":2,"o":"105","c":"107.5","h":"108","l":"104","v":"2","n":2,"x":false,"q":"1","V":"1","Q":"1","B":"0"}}`)

	for {
		name, data := readEvent(t, reader)
		if name != "candle" {
			continue
		}
		assert.JSONEq(t, `{"symbol":"BTCUSDT","interval":"4m","closed":false,
			"candle":{"time":1699999920,"open":100,"high":110,"low":90,"close":107.5,"volume":14,"buyVolume":8}}`, data)
		return
	}
}

func TestLiveStreamRejectsUnknownSymbolsBeforeSubscribing(t *testing.T) {
	_, client, _ := marketServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/stream?symbol=NOPEUSDT&interval=1m", nil)

	assert.Equal(t, http.StatusNotFound, response.Status)
	assert.Equal(t, "market.unknown_symbol", response.ErrorCode())
}
