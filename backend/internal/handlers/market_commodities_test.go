package handlers_test

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/config"
	"backend/internal/testsupport/fakemarket"
	"backend/internal/testsupport/testserver"
)

// commodityServer starts the backend with the fake provider as the spot and the futures provider.
// The crypto stream leads nowhere, so live data of a commodity can only come from the commodity
// stream.
func commodityServer(t *testing.T) (*testserver.Client, *fakemarket.Provider) {
	t.Helper()
	provider := fakemarket.New(t)
	server := testserver.NewServerWith(t, func(cfg *config.Config) {
		cfg.Market.RESTURL = provider.REST.URL
		cfg.Market.StreamURL = "ws://127.0.0.1:1"
		cfg.Market.FuturesURL = provider.REST.URL
		cfg.Market.CommodityStreamURL = provider.StreamURL()
	})
	return server.AdminClient(), provider
}

// goldKline is a one-minute bar update of the gold contract as the futures stream sends it.
func goldKline(closePrice, high, low float64) string {
	return fmt.Sprintf(`{"e":"kline","E":1700000041000,"s":"XAUUSDT","k":{"t":1700000040000,"T":1700000099999,"s":"XAUUSDT","i":"1m",`+
		`"f":1,"L":2,"o":"2005","c":"%g","h":"%g","l":"%g","v":"2","n":2,"x":false,"q":"1","V":"1","Q":"1","B":"0"}}`, closePrice, high, low)
}

func TestCommoditiesAreFoundByNameAndChartedFromTheFuturesProvider(t *testing.T) {
	client, _ := commodityServer(t)

	search := client.Do(http.MethodGet, "/api/v1/market/symbols?query=gold&limit=5", nil)
	require.Equal(t, http.StatusOK, search.Status, string(search.Body))
	assert.JSONEq(t, `{"items":[{"symbol":"XAUUSDT","base":"XAU","quote":"USDT","pricePrecision":2,"assetClass":"commodity","name":"Gold"}]}`, string(search.Body))

	candles := client.Do(http.MethodGet, "/api/v1/market/candles?symbol=xauusdt&interval=1m&limit=1", nil)
	require.Equal(t, http.StatusOK, candles.Status, string(candles.Body))
	assert.JSONEq(t, `{
		"symbol":{"symbol":"XAUUSDT","base":"XAU","quote":"USDT","pricePrecision":2,"assetClass":"commodity","name":"Gold"},
		"interval":"1m",
		"candles":[{"time":1700000000,"open":2000,"high":2010,"low":1990,"close":2005,"volume":3,"buyVolume":2}],
		"hasMore":true
	}`, string(candles.Body))

	tickers := client.Do(http.MethodGet, "/api/v1/market/tickers?symbols=BTCUSDT,XAUUSDT", nil)
	require.Equal(t, http.StatusOK, tickers.Status, string(tickers.Body))
	assert.Contains(t, string(tickers.Body), `"symbol":"BTCUSDT","lastPrice":105`)
	assert.Contains(t, string(tickers.Body), `"symbol":"XAUUSDT","lastPrice":2005`)

	for _, path := range []string{"/api/v1/market/candles?symbol=XAUUSDT&interval=1s", "/api/v1/market/stream?symbol=XAUUSDT&interval=15s"} {
		seconds := client.Do(http.MethodGet, path, nil)
		assert.Equal(t, http.StatusBadRequest, seconds.Status, path)
		assert.Equal(t, "market.unsupported_interval", seconds.ErrorCode(), "the futures provider has no second bars: %s", path)
	}
	unknown := client.Do(http.MethodGet, "/api/v1/market/candles?symbol=NATGASUSDT&interval=1m", nil)
	assert.Equal(t, http.StatusNotFound, unknown.Status, "only the offered commodities")
}

func TestCommodityLiveDataComesFromTheFuturesStream(t *testing.T) {
	client, provider := commodityServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	response := client.OpenStream(ctx, "/api/v1/market/stream?symbol=XAUUSDT&interval=1m")
	defer func() { _ = response.Body.Close() }()

	require.Equal(t, http.StatusOK, response.StatusCode)
	reader := bufio.NewReader(response.Body)
	assert.ElementsMatch(t, []string{"xauusdt@kline_1m", "xauusdt@miniTicker"}, provider.WaitForSubscribe(t))
	provider.Push(t, "xauusdt@kline_1m", goldKline(2006, 2007, 2004))

	for {
		name, data := readEvent(t, reader)
		if name != "candle" {
			continue
		}
		assert.JSONEq(t, `{"symbol":"XAUUSDT","interval":"1m","closed":false,
			"candle":{"time":1700000040,"open":2005,"high":2007,"low":2004,"close":2006,"volume":2,"buyVolume":1}}`, data)
		return
	}
}

func TestCommodityAlertsWatchTheFuturesStream(t *testing.T) {
	client, provider := commodityServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stream := client.OpenStream(ctx, "/api/v1/alerts/stream")
	defer func() { _ = stream.Body.Close() }()
	require.Equal(t, http.StatusOK, stream.StatusCode)
	reader := bufio.NewReader(stream.Body)

	alert := createAlert(t, client, map[string]any{"symbol": "xauusdt", "condition": "crossingUp", "price": 2010, "frequency": "once"})
	assert.Equal(t, "XAUUSDT", alert.Symbol)
	assert.Contains(t, provider.WaitForSubscribe(t), "xauusdt@kline_1m", "the engine watches the contract on the futures stream")

	// Within the minute the price moves from 2006 to 2012: the alert at 2010 fires.
	provider.Push(t, "xauusdt@kline_1m", goldKline(2006, 2007, 2004))
	provider.Push(t, "xauusdt@kline_1m", goldKline(2012, 2012.5, 2004))

	name, data := readEvent(t, reader)
	for name != "alert" {
		name, data = readEvent(t, reader)
	}
	assert.Contains(t, data, `"level":2010`)
	assert.Contains(t, data, `"price":2012`)
	assert.Contains(t, data, `"id":"`+alert.ID+`"`)
}

func TestCommodityPerpetualsHaveFundingButNoVenueRecording(t *testing.T) {
	client, provider := commodityServer(t)
	provider.ListPerpetual("XAUUSDT")

	funding := client.Do(http.MethodGet, "/api/v1/market/funding?symbol=XAUUSDT", nil)
	require.Equal(t, http.StatusOK, funding.Status, string(funding.Body))
	assert.Contains(t, string(funding.Body), `"perpetual":"XAUUSDT"`, "the contract is its own perpetual")
	interest := client.Do(http.MethodGet, "/api/v1/market/open-interest?symbol=XAUUSDT&period=1h&limit=5", nil)
	require.Equal(t, http.StatusOK, interest.Status, string(interest.Body))
	assert.Contains(t, string(interest.Body), `"perpetual":"XAUUSDT"`)

	venues := client.Do(http.MethodGet, "/api/v1/market/derivatives?symbol=XAUUSDT&interval=1h", nil)
	assert.Equal(t, http.StatusNotFound, venues.Status, "the venues are recorded for crypto pairs only")
}
