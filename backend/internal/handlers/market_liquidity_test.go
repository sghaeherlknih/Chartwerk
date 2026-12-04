package handlers_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/config"
	"backend/internal/testsupport/fakemarket"
	"backend/internal/testsupport/testserver"
)

// liquidityServer starts the backend wired to the fake provider for spot and futures data, with
// the order book of BTCUSDT recorded.
func liquidityServer(t *testing.T) *testserver.Client {
	t.Helper()
	return liquidityServerWith(t, fakemarket.New(t))
}

func liquidityServerWith(t *testing.T, provider *fakemarket.Provider) *testserver.Client {
	t.Helper()
	server := testserver.NewServerWith(t, func(cfg *config.Config) {
		cfg.Market.RESTURL = provider.REST.URL
		cfg.Market.StreamURL = provider.StreamURL()
		cfg.Market.FuturesURL = provider.REST.URL
		cfg.Market.OrderBookSymbols = []string{"BTCUSDT"}
	})
	return server.AdminClient()
}

func TestOpenInterestOfAPerpetual(t *testing.T) {
	client := liquidityServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/open-interest?symbol=btcusdt&period=15m&limit=2", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	assert.JSONEq(t, `{"symbol":"BTCUSDT","period":"15m","perpetual":"BTCUSDT","recorded":false,"points":[
		{"time":1700000000,"openInterest":1000,"value":105000},
		{"time":1700000900,"openInterest":1200,"value":127200}
	]}`, string(response.Body))
}

func TestPairsWithoutTheirOwnPerpetualUseTheBaseAssetsContract(t *testing.T) {
	provider := fakemarket.New(t)
	provider.ListPerpetual("1000ETHUSDT")
	client := liquidityServerWith(t, provider)

	response := client.Do(http.MethodGet, "/api/v1/market/open-interest?symbol=ETHUSDT&period=15m&limit=2", nil)

	// One contract stands for 1000 units: the open interest is given in units of the base asset.
	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	assert.JSONEq(t, `{"symbol":"ETHUSDT","period":"15m","perpetual":"1000ETHUSDT","recorded":false,"points":[
		{"time":1700000000,"openInterest":1000000,"value":105000},
		{"time":1700000900,"openInterest":1200000,"value":127200}
	]}`, string(response.Body))
}

func TestPairsWithoutAPerpetualAnswerAnEmptyHistory(t *testing.T) {
	client := liquidityServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/open-interest?symbol=ETHUSDT&period=1h", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	assert.JSONEq(t, `{"symbol":"ETHUSDT","period":"1h","perpetual":"","recorded":false,"points":[]}`, string(response.Body))
}

func TestRecordedContractsAnswerFromTheirRecording(t *testing.T) {
	provider := fakemarket.New(t)
	server := testserver.NewServerWith(t, func(cfg *config.Config) {
		cfg.Market.RESTURL = provider.REST.URL
		cfg.Market.StreamURL = provider.StreamURL()
		cfg.Market.FuturesURL = provider.REST.URL
		cfg.Market.FuturesSymbols = []string{"BTCUSDT"}
	})
	client := server.AdminClient()

	// The recorder stores the provider's hourly history right after the start. Four-hourly
	// readings are every fourth of them: 20:00 and midnight, which the provider's own answer for
	// that period does not contain.
	var answer struct {
		Recorded bool `json:"recorded"`
		Points   []struct {
			Time         int64   `json:"time"`
			OpenInterest float64 `json:"openInterest"`
			Value        float64 `json:"value"`
		} `json:"points"`
	}
	require.Eventually(t, func() bool {
		response := client.Do(http.MethodGet, "/api/v1/market/open-interest?symbol=BTCUSDT&period=4h&limit=10", nil)
		require.Equal(t, http.StatusOK, response.Status, string(response.Body))
		require.NoError(t, json.Unmarshal(response.Body, &answer))
		return len(answer.Points) > 0 && answer.Points[0].Time == 1699992000
	}, 10*time.Second, 50*time.Millisecond)

	assert.True(t, answer.Recorded)
	require.Len(t, answer.Points, 2)
	assert.InDelta(t, 900, answer.Points[0].OpenInterest, 1e-9)
	assert.Equal(t, int64(1700006400), answer.Points[1].Time)
	assert.InDelta(t, 1150, answer.Points[1].OpenInterest, 1e-9)
	assert.InDelta(t, 121900, answer.Points[1].Value, 1e-9)
}

func TestOpenInterestOnlyForPairsOfTheCatalog(t *testing.T) {
	client := liquidityServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/open-interest?symbol=XYZUSDT&period=1h", nil)

	assert.Equal(t, http.StatusNotFound, response.Status)
	assert.Equal(t, "market.unknown_symbol", response.ErrorCode())
}

func TestOpenInterestValidatesItsInput(t *testing.T) {
	client := liquidityServer(t)

	for _, query := range []string{"symbol=BTCUSDT&period=7m", "symbol=BTCUSDT&period=1h&limit=0", "symbol=BTCUSDT&period=1h&limit=1001", "symbol=%3Cx%3E&period=1h"} {
		response := client.Do(http.MethodGet, "/api/v1/market/open-interest?"+query, nil)

		assert.Equal(t, http.StatusBadRequest, response.Status, query)
		assert.Equal(t, "request.validation_failed", response.ErrorCode(), query)
	}
}

type orderBookAnswer struct {
	Recorded bool     `json:"recorded"`
	Symbols  []string `json:"symbols"`
	Columns  []struct {
		Time     int64     `json:"time"`
		Step     float64   `json:"step"`
		BidsFrom int64     `json:"bidsFrom"`
		Bids     []float64 `json:"bids"`
		AsksFrom int64     `json:"asksFrom"`
		Asks     []float64 `json:"asks"`
	} `json:"columns"`
}

func TestTheOrderBookHeatmapShowsTheRecordedBooks(t *testing.T) {
	client := liquidityServer(t)

	// The recorder reads the configured books right after the start.
	var answer orderBookAnswer
	require.Eventually(t, func() bool {
		response := client.Do(http.MethodGet, "/api/v1/market/orderbook?symbol=BTCUSDT&interval=1h", nil)
		require.Equal(t, http.StatusOK, response.Status, string(response.Body))
		require.NoError(t, json.Unmarshal(response.Body, &answer))
		return len(answer.Columns) > 0
	}, 10*time.Second, 50*time.Millisecond)

	assert.True(t, answer.Recorded)
	assert.Equal(t, []string{"BTCUSDT"}, answer.Symbols)
	require.Len(t, answer.Columns, 1)
	column := answer.Columns[0]
	assert.Zero(t, column.Time%3600, "the start of the hour")
	assert.InDelta(t, 0.05, column.Step, 1e-9)
	assert.Equal(t, int64(2090), column.BidsFrom, "104.50 lies in bucket 2090 of 0.05")
	require.Len(t, column.Bids, 9)
	assert.InDelta(t, 104.5, column.Bids[0], 1e-3)
	assert.InDelta(t, 209.8, column.Bids[8], 1e-3)
	assert.Equal(t, int64(2102), column.AsksFrom)
	require.Len(t, column.Asks, 19)
	assert.InDelta(t, 318, column.Asks[18], 1e-3)
}

func TestPairsWhoseBookIsNotRecordedSayWhichAre(t *testing.T) {
	client := liquidityServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/orderbook?symbol=ETHUSDT&interval=1m", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	assert.JSONEq(t, `{"recorded":false,"symbols":["BTCUSDT"],"columns":[]}`, string(response.Body))
}

// liquidationServer starts the backend with the liquidations of BTCUSDT recorded from the fake
// provider's stream, and waits until the recorder is connected.
func liquidationServer(t *testing.T, provider *fakemarket.Provider) *testserver.Client {
	t.Helper()
	server := testserver.NewServerWith(t, func(cfg *config.Config) {
		cfg.Market.RESTURL = provider.REST.URL
		cfg.Market.StreamURL = provider.StreamURL()
		cfg.Market.FuturesURL = provider.REST.URL
		cfg.Market.LiquidationStreamURL = provider.StreamURL() + "/market/stream"
		cfg.Market.FuturesSymbols = []string{"BTCUSDT"}
	})
	assert.Equal(t, "/market/stream?streams=btcusdt@forceOrder", provider.WaitForConnection(t))
	return server.AdminClient()
}

// forceOrder is a liquidation as the provider's stream sends it.
func forceOrder(symbol, side string, at time.Time, price, quantity string) string {
	tradeTime := strconv.FormatInt(at.UnixMilli(), 10)
	return `{"e":"forceOrder","E":` + tradeTime + `,"o":{"s":"` + symbol + `","S":"` + side + `","o":"LIMIT","f":"IOC","q":"` + quantity +
		`","p":"` + price + `","ap":"` + price + `","X":"FILLED","l":"` + quantity + `","z":"` + quantity + `","T":` + tradeTime + `}}`
}

type liquidationAnswer struct {
	Recorded  bool     `json:"recorded"`
	Perpetual string   `json:"perpetual"`
	SameQuote bool     `json:"sameQuote"`
	Symbols   []string `json:"symbols"`
	Bars      []struct {
		Time     int64   `json:"time"`
		Side     string  `json:"side"`
		Count    int64   `json:"count"`
		Quantity float64 `json:"quantity"`
		Value    float64 `json:"value"`
		Price    float64 `json:"price"`
	} `json:"bars"`
}

func TestRecordedLiquidationsAreSummedPerBarAndSide(t *testing.T) {
	provider := fakemarket.New(t)
	client := liquidationServer(t, provider)
	hour := time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)

	provider.Push(t, "btcusdt@forceOrder", forceOrder("BTCUSDT", "SELL", hour.Add(10*time.Second), "100", "2"))
	provider.Push(t, "btcusdt@forceOrder", forceOrder("BTCUSDT", "SELL", hour.Add(20*time.Minute), "110", "1"))
	provider.Push(t, "btcusdt@forceOrder", forceOrder("BTCUSDT", "BUY", hour.Add(70*time.Minute), "120", "0.5"))

	// The recorder writes what arrived every two seconds.
	var answer liquidationAnswer
	require.Eventually(t, func() bool {
		response := client.Do(http.MethodGet, "/api/v1/market/liquidations?symbol=BTCUSDT&interval=1h", nil)
		require.Equal(t, http.StatusOK, response.Status, string(response.Body))
		require.NoError(t, json.Unmarshal(response.Body, &answer))
		return len(answer.Bars) == 2 && answer.Bars[0].Count == 2
	}, 10*time.Second, 100*time.Millisecond)

	assert.True(t, answer.Recorded)
	assert.Equal(t, "BTCUSDT", answer.Perpetual)
	assert.True(t, answer.SameQuote)
	assert.Equal(t, []string{"BTCUSDT"}, answer.Symbols)
	long, short := answer.Bars[0], answer.Bars[1]
	assert.Equal(t, hour.Unix(), long.Time)
	assert.Equal(t, "long", long.Side, "forced sells liquidate longs")
	assert.InDelta(t, 3, long.Quantity, 1e-9)
	assert.InDelta(t, 310, long.Value, 1e-9)
	assert.InDelta(t, 310.0/3, long.Price, 1e-9)
	assert.Equal(t, hour.Add(time.Hour).Unix(), short.Time)
	assert.Equal(t, "short", short.Side)
	assert.EqualValues(t, 1, short.Count)

	// A range that ends before the second hour holds only the first.
	response := client.Do(http.MethodGet, "/api/v1/market/liquidations?symbol=BTCUSDT&interval=1h&to="+strconv.FormatInt(hour.Add(time.Hour).Unix(), 10), nil)
	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	var earlier liquidationAnswer
	response.Decode(t, &earlier)
	require.Len(t, earlier.Bars, 1)
	assert.Equal(t, "long", earlier.Bars[0].Side)
}

func TestPairsWithoutARecordedContractSayWhichAreRecorded(t *testing.T) {
	client := liquidationServer(t, fakemarket.New(t))

	response := client.Do(http.MethodGet, "/api/v1/market/liquidations?symbol=ETHUSDT&interval=15m", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	assert.JSONEq(t, `{"recorded":false,"perpetual":"","sameQuote":false,"symbols":["BTCUSDT"],"bars":[]}`, string(response.Body))
}

func TestLiquidationsOnlyForPairsOfTheCatalog(t *testing.T) {
	client := liquidationServer(t, fakemarket.New(t))

	response := client.Do(http.MethodGet, "/api/v1/market/liquidations?symbol=XYZUSDT&interval=1h", nil)

	assert.Equal(t, http.StatusNotFound, response.Status)
	assert.Equal(t, "market.unknown_symbol", response.ErrorCode())
}

func TestLiquidationRequestsAreValidated(t *testing.T) {
	client := liquidityServer(t)

	for _, query := range []string{"symbol=BTCUSDT&interval=7x", "symbol=BTCUSDT&interval=1h&from=abc", "symbol=BTCUSDT&interval=1h&to=99999999999", "symbol=%3Cx%3E&interval=1h"} {
		response := client.Do(http.MethodGet, "/api/v1/market/liquidations?"+query, nil)

		assert.Equal(t, http.StatusBadRequest, response.Status, query)
		assert.Equal(t, "request.validation_failed", response.ErrorCode(), query)
	}
}

func TestOrderBookRequestsAreValidated(t *testing.T) {
	client := liquidityServer(t)

	for _, query := range []string{"symbol=BTCUSDT&interval=7x", "symbol=BTCUSDT&interval=1h&from=abc", "symbol=BTCUSDT&interval=1h&to=99999999999", "symbol=%3Cx%3E&interval=1h"} {
		response := client.Do(http.MethodGet, "/api/v1/market/orderbook?"+query, nil)

		assert.Equal(t, http.StatusBadRequest, response.Status, query)
		assert.Equal(t, "request.validation_failed", response.ErrorCode(), query)
	}
}
