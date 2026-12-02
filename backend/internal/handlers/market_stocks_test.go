package handlers_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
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
			RESTURL: stocks.REST.URL, StreamURL: stocks.StreamURL(), TradingURLs: []string{stocks.Trading.URL},
			Keys: []config.AlpacaKey{{KeyID: fakestocks.KeyID, SecretKey: fakestocks.SecretKey}},
		}
	})
	return server, server.AdminClient(), stocks
}

func searchSymbols(t *testing.T, client *testserver.Client, query string) []string {
	t.Helper()
	response := client.Do(http.MethodGet, "/api/v1/market/symbols?"+url.Values{"query": {query}}.Encode(), nil)
	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	var body struct {
		Items []struct {
			Symbol string `json:"symbol"`
		} `json:"items"`
	}
	response.Decode(t, &body)
	symbols := make([]string, 0, len(body.Items))
	for _, item := range body.Items {
		symbols = append(symbols, item.Symbol)
	}
	return symbols
}

func TestSymbolSearchFindsStocksAndCryptoPairs(t *testing.T) {
	_, client, _ := stocksServer(t)

	nasdaq := client.Do(http.MethodGet, "/api/v1/market/symbols?query=nasdaq", nil)
	btc := client.Do(http.MethodGet, "/api/v1/market/symbols?query=btc", nil)

	require.Equal(t, http.StatusOK, nasdaq.Status, string(nasdaq.Body))
	assert.JSONEq(t, `{"items":[{"symbol":"QQQ","base":"QQQ","quote":"USD","pricePrecision":2,"assetClass":"stock",
		"name":"Invesco QQQ Trust (Nasdaq-100)"}]}`, string(nasdaq.Body))
	assert.JSONEq(t, `{"items":[{"symbol":"BTCUSDT","base":"BTC","quote":"USDT","pricePrecision":2,"assetClass":"crypto"}]}`, string(btc.Body))
	// Every listed US stock, by symbol or by name, also with a space or a dot.
	assert.Equal(t, []string{"CRCL"}, searchSymbols(t, client, "Circle Internet"))
	assert.Equal(t, []string{"IREN"}, searchSymbols(t, client, "iren"))
	assert.Equal(t, []string{"BRK.B"}, searchSymbols(t, client, "brk.b"))
	// The stock named like the crypto pair ETHUSDT stays hidden: the symbol means the pair.
	assert.Empty(t, searchSymbols(t, client, "ether tracking"))
	// An empty query lists the featured stocks, then crypto pairs.
	all := searchSymbols(t, client, "")
	require.Greater(t, len(all), 10)
	assert.Equal(t, "QQQ", all[0])
	assert.Equal(t, "BTCUSDT", all[10])
}

func TestStocksWithShortOrClassSymbolsWorkThroughout(t *testing.T) {
	_, client, _ := stocksServer(t)

	for _, symbol := range []string{"F", "BRK.B"} {
		candles := client.Do(http.MethodGet, "/api/v1/market/candles?symbol="+url.QueryEscape(symbol)+"&interval=1d", nil)
		require.Equal(t, http.StatusOK, candles.Status, symbol+": "+string(candles.Body))
	}
	watchlist := client.Do(http.MethodPost, "/api/v1/watchlists", map[string]any{"name": "US", "symbols": []string{"F", "BRK.B", "CRCL"}})
	require.Equal(t, http.StatusCreated, watchlist.Status, string(watchlist.Body))
	drawing := client.Do(http.MethodPut, "/api/v1/drawings/"+drawingA, trendLine("BRK.B", 500))
	require.Equal(t, http.StatusOK, drawing.Status, string(drawing.Body))
	assert.Len(t, listDrawings(t, client, "BRK.B").Items, 1)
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
		"hasMore":true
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
