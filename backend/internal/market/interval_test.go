package market

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseIntervalAcceptsNativeIntervals(t *testing.T) {
	for _, code := range []string{"1s", "1m", "3m", "1h", "12h", "1d", "3d", "1w", "1M"} {
		interval, ok := ParseInterval(code)

		require.True(t, ok, code)
		assert.Equal(t, Interval{Code: code, Base: code, Factor: 1, unit: interval.unit, count: interval.count}, interval)
		assert.False(t, interval.Aggregated(), code)
	}
}

func TestParseIntervalBuildsOthersFromTheLargestDividingBase(t *testing.T) {
	cases := map[string]struct {
		base   string
		factor int
	}{
		"5s":   {"1s", 5},
		"30s":  {"1s", 30},
		"2m":   {"1m", 2},
		"6m":   {"3m", 2},
		"10m":  {"5m", 2},
		"45m":  {"15m", 3},
		"90m":  {"30m", 3},
		"3h":   {"1h", 3},
		"10h":  {"2h", 5},
		"36h":  {"12h", 3},
		"2d":   {"1d", 2},
		"2w":   {"1w", 2},
		"3M":   {"1M", 3},
		"720m": {"30m", 24},
	}
	for code, want := range cases {
		interval, ok := ParseInterval(code)

		require.True(t, ok, code)
		assert.Equal(t, want.base, interval.Base, code)
		assert.Equal(t, want.factor, interval.Factor, code)
		assert.True(t, interval.Aggregated(), code)
	}
}

func TestParseIntervalRejectsInvalidCodes(t *testing.T) {
	for _, code := range []string{"", "0m", "01m", "60s", "97m", "721m", "169h", "61d", "53w", "13M", "1y", "5S", "1000m", "m", "1 m", "-5m", "5m;"} {
		_, ok := ParseInterval(code)

		assert.False(t, ok, code)
		assert.False(t, ValidInterval(code), code)
	}
}

func mustInterval(t *testing.T, code string) Interval {
	t.Helper()
	interval, ok := ParseInterval(code)
	require.True(t, ok, code)
	return interval
}

func unix(year int, month time.Month, day, hour, minute, second int) int64 {
	return time.Date(year, month, day, hour, minute, second, 0, time.UTC).Unix()
}

func TestBucketStartAlignsIntradayBarsToTheEpoch(t *testing.T) {
	assert.Equal(t, unix(2026, 12, 1, 14, 5, 5), mustInterval(t, "5s").BucketStart(unix(2026, 12, 1, 14, 5, 9)))
	assert.Equal(t, unix(2026, 12, 1, 13, 30, 0), mustInterval(t, "45m").BucketStart(unix(2026, 12, 1, 14, 5, 9)))
	assert.Equal(t, unix(2026, 12, 1, 12, 0, 0), mustInterval(t, "6h").BucketStart(unix(2026, 12, 1, 17, 59, 59)))
}

func TestBucketStartStartsWeeksOnMonday(t *testing.T) {
	interval := mustInterval(t, "2w")
	start := interval.BucketStart(unix(2026, 12, 3, 10, 0, 0))

	assert.Equal(t, time.Monday, time.Unix(start, 0).UTC().Weekday())
	assert.LessOrEqual(t, start, unix(2026, 12, 3, 10, 0, 0))
	assert.Greater(t, start+2*weekSeconds, unix(2026, 12, 3, 10, 0, 0))
	assert.Equal(t, start, interval.BucketStart(start+2*weekSeconds-1))
}

func TestBucketStartGroupsCalendarMonths(t *testing.T) {
	interval := mustInterval(t, "3M")

	assert.Equal(t, unix(2026, 10, 1, 0, 0, 0), interval.BucketStart(unix(2026, 12, 1, 14, 0, 0)))
	assert.Equal(t, unix(2027, 1, 1, 0, 0, 0), interval.BucketStart(unix(2027, 3, 31, 23, 59, 59)))
}

func bar(time int64, open, high, low, close, volume float64) Candle {
	return Candle{Time: time, Open: open, High: high, Low: low, Close: close, Volume: volume}
}

func TestAggregateCandlesMergesBaseBarsIntoOHLCV(t *testing.T) {
	interval := mustInterval(t, "2m")
	base := []Candle{
		bar(0, 10, 12, 9, 11, 1),
		bar(60, 11, 15, 10, 14, 2),
		bar(120, 14, 14, 8, 9, 3),
	}

	assert.Equal(t, []Candle{bar(0, 10, 15, 9, 14, 3), bar(120, 14, 14, 8, 9, 3)}, aggregateCandles(base, interval))
}

func TestAggregateCandlesSumsTheTakerBuyVolume(t *testing.T) {
	interval := mustInterval(t, "2m")
	first, second := bar(0, 10, 12, 9, 11, 4), bar(60, 11, 15, 10, 14, 6)
	first.BuyVolume, second.BuyVolume = ptr(1.5), ptr(4)

	merged := aggregateCandles([]Candle{first, second}, interval)

	require.Len(t, merged, 1)
	require.NotNil(t, merged[0].BuyVolume)
	assert.InDelta(t, 5.5, *merged[0].BuyVolume, 1e-9, "the volume delta of the bar is that of its base bars together")
	assert.InDelta(t, 1.5, *first.BuyVolume, 1e-9, "the base bars stay as they were (they may be cached)")
}

func TestAggregatedBarsOfStocksHaveNoTakerBuyVolume(t *testing.T) {
	merged := aggregateCandles([]Candle{bar(0, 10, 12, 9, 11, 4), bar(60, 11, 15, 10, 14, 6)}, mustInterval(t, "2m"))

	require.Len(t, merged, 1)
	assert.Nil(t, merged[0].BuyVolume, "the stock provider does not split the volume")
}

func ptr(value float64) *float64 {
	return &value
}

func update(time int64, close, volume float64, closed bool) CandleUpdate {
	return CandleUpdate{Symbol: "BTCUSDT", Interval: "1m", Candle: bar(time, close, close, close, close, volume), Closed: closed}
}

func TestAggregatorCombinesSeedAndLiveUpdates(t *testing.T) {
	aggregator := NewAggregator(mustInterval(t, "3m").withBase(t), []Candle{bar(0, 10, 12, 9, 11, 5)}, true)

	first, ok := aggregator.Update(update(60, 13, 1, false))
	require.True(t, ok)
	assert.Equal(t, CandleUpdate{Symbol: "BTCUSDT", Interval: "3m", Candle: bar(0, 10, 13, 9, 13, 6)}, first)

	second, ok := aggregator.Update(update(60, 8, 2, true))
	require.True(t, ok)
	assert.Equal(t, bar(0, 10, 12, 8, 8, 7), second.Candle, "a newer update of the same base bar replaces it")
	assert.False(t, second.Closed, "the aggregated bar has one more base bar to go")

	last, ok := aggregator.Update(update(120, 9, 1, true))
	require.True(t, ok)
	assert.True(t, last.Closed, "the last base bar closes the aggregated bar")

	next, ok := aggregator.Update(update(180, 20, 4, false))
	require.True(t, ok)
	assert.Equal(t, bar(180, 20, 20, 20, 20, 4), next.Candle)

	_, ok = aggregator.Update(update(120, 9, 1, true))
	assert.False(t, ok, "updates of an older bar are dropped")
}

func TestAggregatorWithoutSeedWaitsForTheNextBar(t *testing.T) {
	aggregator := NewAggregator(mustInterval(t, "3m").withBase(t), nil, false)

	_, ok := aggregator.Update(update(60, 13, 1, false))
	assert.False(t, ok, "earlier base bars of this bar are unknown")

	next, ok := aggregator.Update(update(180, 20, 4, false))
	require.True(t, ok)
	assert.Equal(t, bar(180, 20, 20, 20, 20, 4), next.Candle)
}

// withBase turns a native interval into the same span built from 1m bars, for aggregator tests
// with simple minute timestamps.
func (i Interval) withBase(t *testing.T) Interval {
	t.Helper()
	i.Base = "1m"
	i.Factor = i.count
	return i
}
