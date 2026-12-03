package market

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/logging"
	"backend/internal/testsupport/fakestocks"
)

var testCredentials = Credentials{KeyID: fakestocks.KeyID, SecretKey: fakestocks.SecretKey}

func newTestStocks(t *testing.T) (*Stocks, *fakestocks.Provider) {
	t.Helper()
	stocks, provider, _ := newLoggedStocks(t, time.Date(2026, time.November, 30, 16, 40, 0, 0, time.UTC))
	return stocks, provider
}

// newLoggedStocks returns a stock provider reading from a fake provider at the fixed time now,
// with its log.
func newLoggedStocks(t *testing.T, now time.Time) (*Stocks, *fakestocks.Provider, *bytes.Buffer) {
	t.Helper()
	provider := fakestocks.New(t)
	var logs bytes.Buffer
	stocks := NewStocks(provider.REST.URL, []string{provider.Trading.URL}, []Credentials{testCredentials}, 5*time.Second, logging.New(&logs, slog.LevelDebug))
	stocks.now = func() time.Time { return now }
	return stocks, provider, &logs
}

func utc(year int, month time.Month, day, hour, minute int) int64 {
	return time.Date(year, month, day, hour, minute, 0, 0, time.UTC).Unix()
}

// barRequests returns the bar requests the fake received, as "timeframe feed start end".
func barRequests(provider *fakestocks.Provider) []string {
	var result []string
	for _, request := range provider.Requests() {
		if request.URL.Path == "/v2/stocks/snapshots" {
			continue
		}
		query := request.URL.Query()
		result = append(result, query.Get("timeframe")+" "+query.Get("feed")+" "+query.Get("start")+" "+query.Get("end"))
	}
	return result
}

func requestWithTimeframe(t *testing.T, provider *fakestocks.Provider, timeframe string) *http.Request {
	t.Helper()
	for _, request := range provider.Requests() {
		if request.URL.Query().Get("timeframe") == timeframe {
			return request
		}
	}
	t.Fatalf("no %s request", timeframe)
	return nil
}

func TestStockCandlesCoverRegularHoursFromTheOpen(t *testing.T) {
	stocks, provider := newTestStocks(t)

	page, err := stocks.Candles(context.Background(), "AAPL", "1h", 10, time.Time{})

	require.NoError(t, err)
	assert.True(t, page.HasMore, "older pages reach back to 2016")
	// The 09:00 pre-market bar is dropped; hours start at 09:30 New York (14:30 UTC).
	assert.Equal(t, []Candle{
		{Time: utc(2026, time.November, 30, 14, 30), Open: 100, High: 104, Low: 99, Close: 103, Volume: 1800},
		{Time: utc(2026, time.November, 30, 15, 30), Open: 103, High: 105, Low: 101, Close: 104, Volume: 1300},
	}, page.Candles)
	request := requestWithTimeframe(t, provider, "30Min")
	assert.Equal(t, "/v2/stocks/AAPL/bars", request.URL.Path)
	assert.Equal(t, "sip", request.URL.Query().Get("feed"), "history comes from all US exchanges")
	assert.Equal(t, "split", request.URL.Query().Get("adjustment"))
	assert.Equal(t, "desc", request.URL.Query().Get("sort"))
	// The free plan holds back the last 15 minutes of that feed: it is read up to 20 minutes before
	// now (16:40), the minutes after that from IEX.
	assert.Equal(t, "2026-11-30T16:19:59Z", request.URL.Query().Get("end"))
	assert.Contains(t, barRequests(provider), "1Min iex 2026-11-30T16:20:00Z 2026-11-30T16:40:00Z")
}

func TestStockCandlesAddTheLatestMinutesFromIEX(t *testing.T) {
	stocks, provider := newTestStocks(t)
	provider.Minutes = []string{
		`{"t":"2026-11-30T16:10:00Z","o":1,"h":1,"l":1,"c":1,"v":1}`, // read from the full market already
		`{"t":"2026-11-30T16:25:00Z","o":104,"h":108,"l":103,"c":107,"v":40}`,
	}

	hours, err := stocks.Candles(context.Background(), "AAPL", "1h", 10, time.Time{})
	require.NoError(t, err)
	days, err := stocks.Candles(context.Background(), "AAPL", "1d", 10, time.Time{})
	require.NoError(t, err)

	assert.Equal(t, Candle{Time: utc(2026, time.November, 30, 15, 30), Open: 103, High: 108, Low: 101, Close: 107, Volume: 1340}, hours.Candles[1])
	assert.Equal(t, Candle{Time: utc(2026, time.November, 30, 0, 0), Open: 100, High: 108, Low: 98, Close: 107, Volume: 6040}, days.Candles[1])
}

func TestStockHistoryPagesReadTheFullMarketOnly(t *testing.T) {
	stocks, provider := newTestStocks(t)

	page, err := stocks.Candles(context.Background(), "AAPL", "1h", 10, time.Unix(utc(2026, time.November, 30, 15, 30), 0).Add(-time.Millisecond))

	require.NoError(t, err)
	assert.Equal(t, []Candle{{Time: utc(2026, time.November, 30, 14, 30), Open: 100, High: 104, Low: 99, Close: 103, Volume: 1800}}, page.Candles)
	assert.True(t, page.HasMore)
	requests := barRequests(provider)
	require.Len(t, requests, 1)
	assert.Contains(t, requests[0], "30Min sip ")
}

func TestStockCandlesStopPagingAt2016(t *testing.T) {
	stocks, _ := newTestStocks(t)

	page, err := stocks.Candles(context.Background(), "AAPL", "1d", 10, time.Date(2016, time.January, 20, 0, 0, 0, 0, time.UTC))

	require.NoError(t, err)
	assert.False(t, page.HasMore)
}

func TestStockCandlesFallBackToIEXWhenTheFullMarketIsRefused(t *testing.T) {
	stocks, provider := newTestStocks(t)
	provider.RefuseSIP = true

	page, err := stocks.Candles(context.Background(), "AAPL", "1h", 10, time.Time{})
	require.NoError(t, err)
	assert.Len(t, page.Candles, 2)
	// The refusal neither locks out the keys nor is asked again right away.
	_, err = stocks.Candles(context.Background(), "AAPL", "1d", 10, time.Time{})
	require.NoError(t, err)

	assert.Equal(t, []string{
		"1Min iex 2026-11-30T16:20:00Z 2026-11-30T16:40:00Z",
		"30Min sip " + requestWithTimeframe(t, provider, "30Min").URL.Query().Get("start") + " 2026-11-30T16:19:59Z",
		"30Min iex " + requestWithTimeframe(t, provider, "30Min").URL.Query().Get("start") + " 2026-11-30T16:40:00Z",
		"1Day iex " + requestWithTimeframe(t, provider, "1Day").URL.Query().Get("start") + " 2026-11-30T16:40:00Z",
	}, barRequests(provider))
}

func TestStockCandlesDropTheBarTheLimitCutOff(t *testing.T) {
	stocks, _ := newTestStocks(t)

	page, err := stocks.Candles(context.Background(), "AAPL", "1h", 1, time.Time{})

	require.NoError(t, err)
	assert.Equal(t, []Candle{{Time: utc(2026, time.November, 30, 15, 30), Open: 103, High: 105, Low: 101, Close: 104, Volume: 1300}}, page.Candles)
}

func TestStockDayBarsAreLabelledWithTheirTradingDay(t *testing.T) {
	stocks, _ := newTestStocks(t)

	page, err := stocks.Candles(context.Background(), "MSFT", "1d", 500, time.Time{})

	require.NoError(t, err)
	require.Len(t, page.Candles, 2)
	assert.Equal(t, utc(2026, time.November, 27, 0, 0), page.Candles[0].Time)
	assert.Equal(t, utc(2026, time.November, 30, 0, 0), page.Candles[1].Time)
}

func TestStockCandlesRejectUnknownSymbolsAndSecondBars(t *testing.T) {
	stocks, provider := newTestStocks(t)

	_, err := stocks.Candles(context.Background(), "BTCUSDT", "1h", 10, time.Time{})
	assert.ErrorIs(t, err, ErrUnknownSymbol)
	_, err = stocks.Candles(context.Background(), "AAPL", "1s", 10, time.Time{})
	assert.ErrorIs(t, err, ErrUnsupportedInterval)
	assert.Empty(t, provider.Requests())
}

func TestStockCandlesFailWithoutValidKeys(t *testing.T) {
	provider := fakestocks.New(t)
	stocks := NewStocks(provider.REST.URL, nil, []Credentials{{KeyID: "PKWRONGKEY000001", SecretKey: "wrong-secret-000000000"}}, 5*time.Second, logging.New(&bytes.Buffer{}, slog.LevelDebug))

	_, err := stocks.Candles(context.Background(), "AAPL", "1h", 10, time.Time{})

	require.ErrorIs(t, err, ErrUnavailable)
	assert.NotContains(t, err.Error(), "wrong-secret")
}

func TestStockSearchFindsSymbolsAliasesAndNames(t *testing.T) {
	stocks, _ := newTestStocks(t)
	symbols := func(query string) []string {
		found, err := stocks.SearchSymbols(context.Background(), query, 20)
		require.NoError(t, err)
		result := make([]string, 0, len(found))
		for _, info := range found {
			result = append(result, info.Symbol)
		}
		return result
	}

	assert.Equal(t, []string{"QQQ"}, symbols("NASDAQ"))
	assert.Equal(t, []string{"AAPL"}, symbols("app"))
	assert.Equal(t, []string{"MSFT", "AMD"}, symbols("MICRO"))
	assert.Len(t, symbols(""), len(featuredStocks))
	assert.Empty(t, symbols("BTC"))
	assert.Equal(t, []string{"CRCL"}, symbols("circle internet"))
	assert.Equal(t, []string{"BRK.B"}, symbols("brkb"))
	assert.Equal(t, []string{"F"}, symbols("ford"))
	assert.Empty(t, symbols("..."))

	info, err := stocks.Symbol(context.Background(), "NVDA")
	require.NoError(t, err)
	assert.Equal(t, SymbolInfo{Symbol: "NVDA", Base: "NVDA", Quote: "USD", PricePrecision: 2, AssetClass: AssetClassStock, Name: "NVIDIA"}, info)
}

func TestStockSearchPrefersNamesStartingWithWholeWords(t *testing.T) {
	stocks, provider := newTestStocks(t)
	provider.SetAssets([]string{
		`{"symbol":"CIRC","name":"Circle8 Group, Inc.","exchange":"NASDAQ","class":"us_equity","status":"active","tradable":true}`,
		`{"symbol":"CRCL","name":"Circle Internet Group, Inc.","exchange":"NYSE","class":"us_equity","status":"active","tradable":true}`,
	}, false)

	found, err := stocks.SearchSymbols(context.Background(), "circle", 5)

	require.NoError(t, err)
	require.Len(t, found, 2)
	assert.Equal(t, []string{"CRCL", "CIRC"}, []string{found[0].Symbol, found[1].Symbol})
	assert.False(t, wordPrefix("Circle Internet", "CIRCLEINT"))
	assert.True(t, wordPrefix("Circle Internet", "CIRCLEINTERNET"))
}

func TestStockTickersCompareWithThePreviousClose(t *testing.T) {
	stocks, _ := newTestStocks(t)

	tickers, err := stocks.Tickers(context.Background(), []string{"AAPL", "QQQ"})

	require.NoError(t, err)
	require.Len(t, tickers, 2)
	assert.Equal(t, "AAPL", tickers[0].Symbol)
	assert.Equal(t, 104.5, tickers[0].LastPrice)
	assert.Equal(t, 97.0, tickers[0].OpenPrice)
	assert.InDelta(t, (104.5-97)/97*100, tickers[0].ChangePercent, 1e-9)
	assert.Equal(t, 6000.0, tickers[0].Volume)
	assert.Equal(t, "QQQ", tickers[1].Symbol)
}

func TestDayBarsReadTheFormingDayOfStocksInOneRequest(t *testing.T) {
	stocks, provider := newTestStocks(t)

	bars, err := stocks.DayBars(context.Background(), []string{"AAPL", "NOPE", "QQQ"})

	require.NoError(t, err)
	// The latest trade (104.5) is the close; the day's range comes from the day bar.
	day := Candle{Time: utc(2026, time.November, 30, 0, 0), High: 105, Low: 98, Close: 104.5, Volume: 6000}
	assert.Equal(t, map[string]Candle{"AAPL": day, "QQQ": day}, bars, "an unknown symbol is skipped")
	var asked []string
	for _, request := range provider.Requests() {
		if request.URL.Path == "/v2/stocks/snapshots" {
			asked = append(asked, request.URL.Query().Get("symbols"))
		}
	}
	assert.Equal(t, []string{"AAPL,QQQ"}, asked)
}

func TestFormingBarHoldsTheCompletedMinutesOfTheBar(t *testing.T) {
	stocks, provider := newTestStocks(t)
	provider.Minutes = []string{
		`{"t":"2026-11-30T15:29:00Z","o":90,"h":90,"l":90,"c":90,"v":1}`, // previous hour bar
		`{"t":"2026-11-30T15:30:00Z","o":103,"h":104,"l":102,"c":103.5,"v":10}`,
		`{"t":"2026-11-30T15:46:00Z","o":103.5,"h":106,"l":103,"c":105,"v":20}`,
		`{"t":"2026-11-30T15:47:00Z","o":105,"h":107,"l":105,"c":106,"v":5}`, // still forming
	}
	hour, _ := ParseInterval("1h")
	plan, _ := stockPlanFor(hour)

	seed, err := stocks.formingBar(context.Background(), "AAPL", plan, time.Date(2026, time.November, 30, 15, 47, 30, 0, time.UTC))

	require.NoError(t, err)
	assert.Equal(t, utc(2026, time.November, 30, 15, 30), seed.bucket)
	assert.Equal(t, utc(2026, time.November, 30, 15, 46), seed.through)
	assert.Equal(t, Candle{Time: seed.bucket, Open: 103, High: 106, Low: 102, Close: 105, Volume: 30}, seed.bar)
}

func TestFormingDayBarAddsTheEarlierDaysOfTheWeek(t *testing.T) {
	stocks, provider := newTestStocks(t)
	provider.Minutes = []string{`{"t":"2026-12-01T14:30:00Z","o":104,"h":108,"l":103,"c":107,"v":50}`}
	week, _ := ParseInterval("1w")
	plan, _ := stockPlanFor(week)

	seed, err := stocks.formingBar(context.Background(), "AAPL", plan, time.Date(2026, time.December, 1, 14, 35, 0, 0, time.UTC))

	require.NoError(t, err)
	assert.Equal(t, utc(2026, time.November, 30, 0, 0), seed.bucket)
	// Monday's day bar (the fake also sends the previous Friday, which is left out) plus Tuesday's
	// minutes.
	assert.Equal(t, Candle{Time: seed.bucket, Open: 100, High: 108, Low: 98, Close: 107, Volume: 6050}, seed.bar)
	assert.Equal(t, utc(2026, time.December, 1, 14, 30), seed.through)
}
