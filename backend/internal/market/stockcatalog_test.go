package market

import (
	"bytes"
	"context"
	"fmt"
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
	"backend/internal/testsupport/fakestocks"
)

// waitCatalog waits until the catalog load in progress (if any) has ended.
func waitCatalog(t *testing.T, s *Stocks) {
	t.Helper()
	s.catalogMu.Lock()
	done := s.catalogDone
	s.catalogMu.Unlock()
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the stock catalog did not finish loading")
	}
}

func TestStockCatalogListsTheProvidersStocks(t *testing.T) {
	stocks, provider, logs := newLoggedStocks(t, sessionMoment)
	ctx := context.Background()

	circle, err := stocks.Symbol(ctx, "CRCL")
	require.NoError(t, err)
	assert.Equal(t, SymbolInfo{Symbol: "CRCL", Base: "CRCL", Quote: "USD", PricePrecision: 2, AssetClass: AssetClassStock, Name: "Circle Internet Group, Inc."}, circle)
	ford, err := stocks.Symbol(ctx, "F")
	require.NoError(t, err)
	assert.Equal(t, "Ford Motor Company", ford.Name, "the suffix Common Stock is cut")
	_, err = stocks.Symbol(ctx, "BRK.B")
	require.NoError(t, err)
	apple, err := stocks.Symbol(ctx, "AAPL")
	require.NoError(t, err)
	assert.Equal(t, "Apple", apple.Name, "featured stocks keep their own names")
	for _, left := range []string{"OTCX", "NOTR", "GONE", "BTCUSD"} {
		_, err := stocks.Symbol(ctx, left)
		assert.ErrorIs(t, err, ErrUnknownSymbol, left)
	}

	assert.Equal(t, 1, provider.AssetRequests(), "the list is loaded once")
	assert.Contains(t, logs.String(), eventStockCatalogLoaded)
	assert.Contains(t, logs.String(), `"stocks":6`)
	assert.NotContains(t, logs.String(), fakestocks.SecretKey)
}

func TestStockCatalogFallsBackToTheFeaturedStocks(t *testing.T) {
	now := sessionMoment
	stocks, provider, logs := newLoggedStocks(t, now)
	stocks.now = func() time.Time { return now }
	provider.SetAssets(nil, true)
	ctx := context.Background()

	_, err := stocks.Symbol(ctx, "CRCL")
	assert.ErrorIs(t, err, ErrUnknownSymbol)
	_, err = stocks.Symbol(ctx, "AAPL")
	require.NoError(t, err, "the featured stocks stand in")
	assert.Contains(t, logs.String(), eventStockCatalogFailed)
	assert.Equal(t, 1, provider.AssetRequests(), "no new attempt before the retry time")

	// The next attempt after the retry time succeeds; a lookup waits for it.
	now = now.Add(stockCatalogRetry)
	provider.SetAssets(fakestocks.DefaultAssets, false)
	_, err = stocks.Symbol(ctx, "CRCL")
	require.NoError(t, err)
	assert.Equal(t, 2, provider.AssetRequests())
}

func TestStockCatalogRefreshesDailyInTheBackground(t *testing.T) {
	now := sessionMoment
	stocks, provider, _ := newLoggedStocks(t, now)
	stocks.now = func() time.Time { return now }
	ctx := context.Background()
	_, err := stocks.Symbol(ctx, "CRCL")
	require.NoError(t, err)

	now = now.Add(stockCatalogRefresh)
	provider.SetAssets(append(fakestocks.DefaultAssets,
		`{"symbol":"NEWCO","name":"New Listing Corp","exchange":"NASDAQ","class":"us_equity","status":"active","tradable":true}`), false)
	_, err = stocks.Symbol(ctx, "NEWCO")
	assert.ErrorIs(t, err, ErrUnknownSymbol, "the previous list answers while the new one loads")
	waitCatalog(t, stocks)

	_, err = stocks.Symbol(ctx, "NEWCO")
	require.NoError(t, err)
	assert.Equal(t, 2, provider.AssetRequests())
}

func TestStockCatalogUsesTheTradingHostThatAcceptsTheKeys(t *testing.T) {
	var refused atomic.Int32
	paper := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		refused.Add(1)
		w.WriteHeader(http.StatusForbidden) // live trading keys on the paper trading host
	}))
	t.Cleanup(paper.Close)
	provider := fakestocks.New(t)
	now := sessionMoment
	stocks := NewStocks(provider.REST.URL, []string{paper.URL, provider.Trading.URL}, []Credentials{testCredentials}, 5*time.Second, logging.New(&bytes.Buffer{}, slog.LevelDebug))
	stocks.now = func() time.Time { return now }

	_, err := stocks.Symbol(context.Background(), "IREN")
	require.NoError(t, err)
	now = now.Add(stockCatalogRefresh)
	stocks.currentCatalog(context.Background(), false)
	waitCatalog(t, stocks)

	assert.Equal(t, int32(1), refused.Load(), "the refresh asks the host that worked first")
	assert.Equal(t, 2, provider.AssetRequests())
}

func TestStockNamesAreCleanedForDisplay(t *testing.T) {
	assert.Equal(t, "Apple Inc.", stockName("Apple Inc. Common Stock", "AAPL"))
	assert.Equal(t, "Odd Name Inc", stockName("  Odd\tName\n\x00 Inc ", "ODD"))
	assert.Equal(t, "ODD", stockName(" \x07 ", "ODD"))
	assert.Equal(t, "Common Stock", stockName("Common Stock", "CS"))
	long := stockName(strings.Repeat("x", 300), "LONG")
	assert.Len(t, []rune(long), maxStockNameRunes)
}

func TestSymbolFormatAcceptsStocksAndPairs(t *testing.T) {
	for _, symbol := range []string{"F", "BRK.B", "TXCP.PRB", "BTCUSDT", "1000SATSUSDT", strings.Repeat("A", 20), strings.Repeat("A", 15) + ".ABCD"} {
		assert.True(t, ValidSymbolFormat(symbol), symbol)
	}
	for _, symbol := range []string{"", "brk.b", "BRK..B", ".B", "BRK.", "BRK.B.C", "A-B", "BTC/USD", strings.Repeat("A", 21), "BRK.ABCDE", strings.Repeat("A", 16) + ".B"} {
		assert.False(t, ValidSymbolFormat(symbol), symbol)
	}
}

func TestStockTickersAreReadInGroupsOfTheProvidersLimit(t *testing.T) {
	stocks, provider := newTestStocks(t)
	assets := make([]string, 0, maxAlpacaSymbols+1)
	symbols := make([]string, 0, maxAlpacaSymbols+1)
	for i := range maxAlpacaSymbols + 1 {
		symbol := fmt.Sprintf("S%02d", i)
		symbols = append(symbols, symbol)
		assets = append(assets, `{"symbol":"`+symbol+`","name":"Stock","exchange":"NYSE","class":"us_equity","status":"active","tradable":true}`)
	}
	provider.SetAssets(assets, false)

	tickers, err := stocks.Tickers(context.Background(), symbols)

	require.NoError(t, err)
	assert.Len(t, tickers, len(symbols))
	var groups []int
	for _, request := range provider.Requests() {
		if request.URL.Path == "/v2/stocks/snapshots" {
			groups = append(groups, len(strings.Split(request.URL.Query().Get("symbols"), ",")))
		}
	}
	assert.Equal(t, []int{maxAlpacaSymbols, 1}, groups)
}

func nextPolled(t *testing.T, poll *StockPoll) Event {
	t.Helper()
	select {
	case event := <-poll.Events():
		return event
	case <-time.After(5 * time.Second):
		t.Fatal("no event from the poll")
		return Event{}
	}
}

func TestPollChartReadsTheBarAndTickerWhileTheMarketIsOpen(t *testing.T) {
	stocks, _ := newTestStocks(t)
	stocks.pollEvery = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	interval, _ := ParseInterval("30m")

	poll := stocks.PollChart(ctx, "AAPL", interval)

	assert.Equal(t, StatusLimited, poll.Status().Status)
	candle := nextPolled(t, poll)
	require.Equal(t, EventCandle, candle.Kind)
	assert.Equal(t, CandleUpdate{Symbol: "AAPL", Interval: "30m", Candle: Candle{Time: utc(2026, time.November, 30, 16, 0), Open: 102, High: 105, Low: 101.5, Close: 104, Volume: 700}}, candle.Candle)
	ticker := nextPolled(t, poll)
	require.Equal(t, EventTicker, ticker.Kind)
	assert.Equal(t, 104.5, ticker.Ticker.LastPrice)
	assert.Equal(t, EventCandle, nextPolled(t, poll).Kind, "the next read follows")
}

func TestPollChartOnlyReportsAClosedMarket(t *testing.T) {
	saturday := time.Date(2026, time.December, 5, 15, 0, 0, 0, time.UTC)
	stocks, provider, _ := newLoggedStocks(t, saturday)
	stocks.pollEvery = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	interval, _ := ParseInterval("1h")

	poll := stocks.PollChart(ctx, "AAPL", interval)

	status := poll.Status()
	assert.Equal(t, StatusClosed, status.Status)
	assert.Equal(t, time.Date(2026, time.December, 7, 14, 30, 0, 0, time.UTC).Unix(), status.NextOpen)
	select {
	case event := <-poll.Events():
		t.Fatalf("unexpected event %+v", event)
	case <-time.After(100 * time.Millisecond):
	}
	assert.Empty(t, provider.Requests())
}

func TestPollTickersReadTheGivenStocks(t *testing.T) {
	stocks, _ := newTestStocks(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	poll := stocks.PollTickers(ctx, []string{"AAPL", "QQQ"})

	assert.Equal(t, "AAPL", nextPolled(t, poll).Ticker.Symbol)
	assert.Equal(t, "QQQ", nextPolled(t, poll).Ticker.Symbol)
}
