package market

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/testsupport/fakestocks"
)

var testCredentials = Credentials{KeyID: fakestocks.KeyID, SecretKey: fakestocks.SecretKey}

func newTestStocks(t *testing.T) (*Stocks, *fakestocks.Provider) {
	t.Helper()
	provider := fakestocks.New(t)
	stocks := NewStocks(provider.REST.URL, testCredentials, 5*time.Second)
	stocks.now = func() time.Time { return time.Date(2026, time.November, 30, 16, 40, 0, 0, time.UTC) }
	return stocks, provider
}

func utc(year int, month time.Month, day, hour, minute int) int64 {
	return time.Date(year, month, day, hour, minute, 0, 0, time.UTC).Unix()
}

func TestStockCandlesCoverRegularHoursFromTheOpen(t *testing.T) {
	stocks, provider := newTestStocks(t)

	page, err := stocks.Candles(context.Background(), "AAPL", "1h", 10, time.Time{})

	require.NoError(t, err)
	assert.False(t, page.HasMore, "stock charts keep a fixed window")
	// The 09:00 pre-market bar is dropped; hours start at 09:30 New York (14:30 UTC).
	assert.Equal(t, []Candle{
		{Time: utc(2026, time.November, 30, 14, 30), Open: 100, High: 104, Low: 99, Close: 103, Volume: 1800},
		{Time: utc(2026, time.November, 30, 15, 30), Open: 103, High: 105, Low: 101, Close: 104, Volume: 1300},
	}, page.Candles)
	request := provider.Requests()[0]
	assert.Equal(t, "/v2/stocks/AAPL/bars", request.URL.Path)
	assert.Equal(t, "30Min", request.URL.Query().Get("timeframe"))
	assert.Equal(t, "iex", request.URL.Query().Get("feed"))
	assert.Equal(t, "split", request.URL.Query().Get("adjustment"))
	assert.Equal(t, "desc", request.URL.Query().Get("sort"))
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
	stocks := NewStocks(provider.REST.URL, Credentials{KeyID: "PKWRONGKEY000001", SecretKey: "wrong-secret-000000000"}, 5*time.Second)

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
	assert.Len(t, symbols(""), len(stockListings))
	assert.Empty(t, symbols("BTC"))

	info, err := stocks.Symbol(context.Background(), "NVDA")
	require.NoError(t, err)
	assert.Equal(t, SymbolInfo{Symbol: "NVDA", Base: "NVDA", Quote: "USD", PricePrecision: 2, AssetClass: AssetClassStock, Name: "NVIDIA"}, info)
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
