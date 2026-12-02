package handlers_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/config"
	"backend/internal/testsupport/fakemarket"
	"backend/internal/testsupport/fakestocks"
	"backend/internal/testsupport/testserver"
)

// stocksServer starts the backend with both fake providers (crypto and stocks) and signs in.
func stocksServer(t *testing.T) (*testserver.Server, *testserver.Client, *fakestocks.Provider) {
	t.Helper()
	crypto := fakemarket.New(t)
	stocks := fakestocks.New(t)
	server := testserver.NewServerWith(t, func(cfg *config.Config) {
		cfg.Market.RESTURL = crypto.REST.URL
		cfg.Market.StreamURL = crypto.StreamURL()
		cfg.Market.Stocks = config.StocksConfig{
			RESTURL: stocks.REST.URL, StreamURL: stocks.StreamURL(), KeyID: fakestocks.KeyID, SecretKey: fakestocks.SecretKey,
		}
	})
	return server, server.AdminClient(), stocks
}

func TestSymbolSearchListsStocksBeforeCryptoPairs(t *testing.T) {
	_, client, _ := stocksServer(t)

	nasdaq := client.Do(http.MethodGet, "/api/v1/market/symbols?query=nasdaq", nil)
	btc := client.Do(http.MethodGet, "/api/v1/market/symbols?query=btc", nil)

	require.Equal(t, http.StatusOK, nasdaq.Status, string(nasdaq.Body))
	assert.JSONEq(t, `{"items":[{"symbol":"QQQ","base":"QQQ","quote":"USD","pricePrecision":2,"assetClass":"stock",
		"name":"Invesco QQQ Trust (Nasdaq-100)"}]}`, string(nasdaq.Body))
	assert.JSONEq(t, `{"items":[{"symbol":"BTCUSDT","base":"BTC","quote":"USDT","pricePrecision":2,"assetClass":"crypto"}]}`, string(btc.Body))
}

func TestStockCandlesComeFromTheStockProvider(t *testing.T) {
	_, client, _ := stocksServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/candles?symbol=aapl&interval=1h&limit=1000", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	assert.JSONEq(t, `{
		"symbol":{"symbol":"AAPL","base":"AAPL","quote":"USD","pricePrecision":2,"assetClass":"stock","name":"Apple"},
		"interval":"1h",
		"candles":[
			{"time":1796049000,"open":100,"high":104,"low":99,"close":103,"volume":1800},
			{"time":1796052600,"open":103,"high":105,"low":101,"close":104,"volume":1300}
		],
		"hasMore":false
	}`, string(response.Body))
}

func TestStocksHaveNoSecondBars(t *testing.T) {
	_, client, _ := stocksServer(t)

	candles := client.Do(http.MethodGet, "/api/v1/market/candles?symbol=AAPL&interval=1s", nil)
	stream := client.Do(http.MethodGet, "/api/v1/market/stream?symbol=AAPL&interval=5s", nil)

	assert.Equal(t, http.StatusBadRequest, candles.Status)
	assert.Equal(t, "market.unsupported_interval", candles.ErrorCode())
	assert.Equal(t, http.StatusBadRequest, stream.Status)
	assert.Equal(t, "market.unsupported_interval", stream.ErrorCode())
}

func TestTickersMixStocksAndCryptoInTheRequestedOrder(t *testing.T) {
	_, client, _ := stocksServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/tickers?symbols=AAPL,BTCUSDT", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	var body struct {
		Items []struct {
			Symbol    string  `json:"symbol"`
			LastPrice float64 `json:"lastPrice"`
		} `json:"items"`
	}
	response.Decode(t, &body)
	require.Len(t, body.Items, 2)
	assert.Equal(t, "AAPL", body.Items[0].Symbol)
	assert.Equal(t, 104.5, body.Items[0].LastPrice)
	assert.Equal(t, "BTCUSDT", body.Items[1].Symbol)
}

func TestStockStreamStartsWithTheMarketState(t *testing.T) {
	_, client, _ := stocksServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	response := client.OpenStream(ctx, "/api/v1/market/stream?symbol=NVDA&interval=1m")
	defer func() { _ = response.Body.Close() }()

	require.Equal(t, http.StatusOK, response.StatusCode)
	name, data := readEvent(t, bufio.NewReader(response.Body))
	require.Equal(t, "status", name)
	var status struct {
		State    string `json:"state"`
		NextOpen int64  `json:"nextOpen"`
	}
	require.NoError(t, json.Unmarshal([]byte(data), &status))
	// The real clock decides: outside US trading hours the stream says when the market opens.
	assert.Contains(t, []string{"closed", "live", "reconnecting"}, status.State)
	if status.State == "closed" {
		assert.Greater(t, status.NextOpen, time.Now().Unix())
	}
}

func TestWatchlistsAcceptStocksButAlertsAndPaperOrdersDoNot(t *testing.T) {
	_, client, _ := stocksServer(t)

	watchlist := client.Do(http.MethodPost, "/api/v1/watchlists", map[string]any{"name": "Aktien", "symbols": []string{"AAPL", "QQQ", "BTCUSDT"}})
	alert := client.Do(http.MethodPost, "/api/v1/alerts", map[string]any{
		"symbol": "AAPL", "condition": "crossingUp", "price": 200, "frequency": "once", "message": "",
	})
	order := client.Do(http.MethodPost, "/api/v1/paper/orders", map[string]any{"symbol": "AAPL", "side": "buy", "type": "market", "quantity": 1})

	assert.Equal(t, http.StatusCreated, watchlist.Status, string(watchlist.Body))
	assert.Equal(t, http.StatusBadRequest, alert.Status, string(alert.Body))
	assert.Contains(t, fieldIssues(t, alert), "symbol")
	assert.GreaterOrEqual(t, order.Status, http.StatusBadRequest, string(order.Body))
	assert.Less(t, order.Status, http.StatusInternalServerError, string(order.Body))
}

func TestStocksStayHiddenWithoutKeys(t *testing.T) {
	_, client, _ := marketServer(t)

	search := client.Do(http.MethodGet, "/api/v1/market/symbols?query=aapl", nil)
	candles := client.Do(http.MethodGet, "/api/v1/market/candles?symbol=AAPL&interval=1h", nil)

	assert.JSONEq(t, `{"items":[]}`, string(search.Body))
	assert.Equal(t, http.StatusNotFound, candles.Status)
}
