package market

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newYorkTime(year int, month time.Month, day, hour, minute int) time.Time {
	return time.Date(year, month, day, hour, minute, 0, 0, newYork)
}

func TestMarketOpenFollowsRegularHours(t *testing.T) {
	monday := func(hour, minute int) time.Time { return newYorkTime(2026, time.November, 30, hour, minute) }

	assert.False(t, MarketOpen(monday(9, 29)))
	assert.True(t, MarketOpen(monday(9, 30)))
	assert.True(t, MarketOpen(monday(15, 59)))
	assert.False(t, MarketOpen(monday(16, 0)))
	assert.False(t, MarketOpen(newYorkTime(2026, time.December, 5, 12, 0)), "Saturday")
	assert.False(t, MarketOpen(newYorkTime(2026, time.December, 6, 12, 0)), "Sunday")
	// Daylight saving time: 09:30 New York is 13:30 UTC in summer, 14:30 UTC in winter.
	assert.True(t, MarketOpen(time.Date(2026, time.March, 9, 13, 30, 0, 0, time.UTC)))
	assert.False(t, MarketOpen(time.Date(2026, time.March, 6, 14, 0, 0, 0, time.UTC)))
}

func TestMarketIsClosedOnExchangeHolidays(t *testing.T) {
	closed := []time.Time{
		newYorkTime(2026, time.January, 1, 12, 0),
		newYorkTime(2026, time.January, 19, 12, 0),
		newYorkTime(2026, time.February, 16, 12, 0),
		newYorkTime(2026, time.April, 3, 12, 0), // Good Friday
		newYorkTime(2026, time.May, 25, 12, 0),
		newYorkTime(2026, time.June, 19, 12, 0),
		newYorkTime(2026, time.July, 3, 12, 0), // July 4 is a Saturday
		newYorkTime(2026, time.September, 7, 12, 0),
		newYorkTime(2026, time.November, 26, 12, 0),
		newYorkTime(2026, time.December, 25, 12, 0),
		newYorkTime(2027, time.March, 26, 12, 0), // Good Friday
		newYorkTime(2027, time.June, 18, 12, 0),  // Juneteenth is a Saturday
		newYorkTime(2027, time.July, 5, 12, 0),   // July 4 is a Sunday
		newYorkTime(2027, time.December, 24, 12, 0),
	}
	for _, moment := range closed {
		assert.False(t, MarketOpen(moment), moment.Format(time.DateOnly))
	}
	// New Year's Day 2022 fell on a Saturday and was not moved to Friday.
	assert.True(t, MarketOpen(newYorkTime(2021, time.December, 31, 12, 0)))
	assert.True(t, MarketOpen(newYorkTime(2026, time.July, 2, 15, 0)))
}

func TestMarketClosesEarlyAroundHolidays(t *testing.T) {
	for _, day := range []time.Time{
		newYorkTime(2026, time.November, 27, 0, 0), // day after Thanksgiving
		newYorkTime(2026, time.December, 24, 0, 0),
		newYorkTime(2025, time.July, 3, 0, 0),
	} {
		closeAt, ok := MarketClose(day.Add(10 * time.Hour))
		require.True(t, ok, day.Format(time.DateOnly))
		assert.Equal(t, 13, closeAt.In(newYork).Hour(), day.Format(time.DateOnly))
		assert.False(t, MarketOpen(day.Add(13*time.Hour)), day.Format(time.DateOnly))
	}
	closeAt, ok := MarketClose(newYorkTime(2026, time.December, 23, 12, 0))
	require.True(t, ok)
	assert.Equal(t, 16, closeAt.In(newYork).Hour())
}

func TestNextMarketOpenSkipsWeekendsAndHolidays(t *testing.T) {
	assert.Equal(t, newYorkTime(2026, time.December, 7, 9, 30), NextMarketOpen(newYorkTime(2026, time.December, 4, 17, 0)))
	assert.Equal(t, newYorkTime(2026, time.December, 28, 9, 30), NextMarketOpen(newYorkTime(2026, time.December, 24, 14, 0)))
	assert.Equal(t, newYorkTime(2026, time.December, 2, 9, 30), NextMarketOpen(newYorkTime(2026, time.December, 2, 6, 0)))
	opening := newYorkTime(2026, time.December, 2, 9, 30)
	assert.Equal(t, opening, NextMarketOpen(opening))
}

func TestEasterSunday(t *testing.T) {
	assert.Equal(t, time.Date(2024, time.March, 31, 0, 0, 0, 0, time.UTC), easterSunday(2024))
	assert.Equal(t, time.Date(2025, time.April, 20, 0, 0, 0, 0, time.UTC), easterSunday(2025))
	assert.Equal(t, time.Date(2026, time.April, 5, 0, 0, 0, 0, time.UTC), easterSunday(2026))
	assert.Equal(t, time.Date(2027, time.March, 28, 0, 0, 0, 0, time.UTC), easterSunday(2027))
}

func TestStockPlansStartIntradayBarsAtTheOpen(t *testing.T) {
	plan := func(code string) stockPlan {
		interval, ok := ParseInterval(code)
		require.True(t, ok, code)
		result, ok := stockPlanFor(interval)
		require.True(t, ok, code)
		return result
	}
	hour := plan("1h")
	assert.Equal(t, "30Min", hour.timeframe)
	assert.Equal(t, 2, hour.factor)
	assert.Equal(t, "15Min", plan("45m").timeframe)
	assert.Equal(t, "1Min", plan("3m").timeframe)
	assert.Equal(t, "1Day", plan("2d").timeframe)

	bucket := func(p stockPlan, at time.Time) time.Time {
		start, ok := p.bucket(at)
		require.True(t, ok)
		return time.Unix(start, 0).In(newYork)
	}
	assert.Equal(t, newYorkTime(2026, time.November, 30, 10, 30), bucket(hour, newYorkTime(2026, time.November, 30, 10, 45)))
	assert.Equal(t, newYorkTime(2026, time.November, 30, 9, 30), bucket(hour, newYorkTime(2026, time.November, 30, 9, 30)))
	assert.Equal(t, newYorkTime(2026, time.November, 30, 13, 30), bucket(plan("4h"), newYorkTime(2026, time.November, 30, 15, 0)))
	// Bars longer than the session are one bar per day.
	assert.Equal(t, newYorkTime(2026, time.November, 30, 9, 30), bucket(plan("12h"), newYorkTime(2026, time.November, 30, 15, 0)))
	assert.Equal(t, time.Date(2026, time.November, 30, 0, 0, 0, 0, time.UTC).Unix(), bucket(plan("1d"), newYorkTime(2026, time.November, 30, 15, 0)).Unix())
	assert.Equal(t, time.Date(2026, time.November, 30, 0, 0, 0, 0, time.UTC).Unix(), bucket(plan("1w"), newYorkTime(2026, time.December, 3, 15, 0)).Unix())

	_, ok := hour.bucket(newYorkTime(2026, time.November, 30, 8, 0))
	assert.False(t, ok, "pre-market")
	seconds, _ := ParseInterval("1s")
	assert.False(t, StockIntervalSupported(seconds))
}
