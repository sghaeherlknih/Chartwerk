package market

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Times of an hour bar opening at 1000 with minutes at 1000, 1060, ...
const (
	barOpen   = int64(1000)
	minute1   = barOpen
	minute2   = barOpen + 60
	minute3   = barOpen + 120
	nextBar   = barOpen + 3600
	nextFirst = nextBar
)

func TestRunningBarWaitsForItsSeed(t *testing.T) {
	bar := newRunningBar()

	assert.True(t, bar.trade(barOpen, minute3, 105, 1))
	_, ok := bar.current()
	assert.False(t, ok, "earlier minutes of the bar are unknown")

	require.True(t, bar.seedWith(formingBar{
		bucket: barOpen, has: true, through: minute2,
		bar: Candle{Time: barOpen, Open: 100, High: 104, Low: 99, Close: 103, Volume: 10},
	}))
	current, ok := bar.current()
	require.True(t, ok)
	assert.Equal(t, Candle{Time: barOpen, Open: 100, High: 105, Low: 99, Close: 105, Volume: 11}, current)
}

func TestRunningBarCountsEveryMinuteOnce(t *testing.T) {
	bar := newRunningBar()
	bar.seedWith(formingBar{bucket: barOpen, has: true, through: minute1, bar: Candle{Open: 100, High: 101, Low: 99, Close: 100, Volume: 5}})

	assert.False(t, bar.trade(barOpen, minute1, 200, 100), "the seed already holds this minute")
	assert.True(t, bar.trade(barOpen, minute2, 102, 1))
	assert.True(t, bar.trade(barOpen, minute2, 98, 2))
	// The minute bar replaces the trades of its minute (it is the provider's final value).
	assert.True(t, bar.minuteBar(barOpen, Candle{Time: minute2, Open: 101, High: 102, Low: 98, Close: 99, Volume: 4}))
	assert.False(t, bar.trade(barOpen, minute2, 150, 1), "the minute is final")
	assert.True(t, bar.trade(barOpen, minute3, 97, 1))

	current, ok := bar.current()
	require.True(t, ok)
	assert.Equal(t, Candle{Time: barOpen, Open: 100, High: 102, Low: 97, Close: 97, Volume: 10}, current)
}

func TestRunningBarStartsTheNextBarFromItsFirstTrade(t *testing.T) {
	bar := newRunningBar()
	bar.seedWith(formingBar{bucket: barOpen, has: true, through: minute1, bar: Candle{Open: 100, High: 101, Low: 99, Close: 100, Volume: 5}})

	assert.True(t, bar.trade(nextBar, nextFirst, 110, 3))
	current, ok := bar.current()
	require.True(t, ok, "a bar followed from its start is complete")
	assert.Equal(t, Candle{Time: nextBar, Open: 110, High: 110, Low: 110, Close: 110, Volume: 3}, current)

	assert.False(t, bar.trade(barOpen, minute3, 90, 1), "late trade of the previous bar")
	assert.False(t, bar.seedWith(formingBar{bucket: barOpen, through: minute3}), "seed of the previous bar")
}

func TestRunningTickerRollsOverToANewDay(t *testing.T) {
	monday := time.Date(2026, time.November, 30, 0, 0, 0, 0, time.UTC).Unix()
	var ticker runningTicker
	assert.False(t, ticker.trade(newYorkTime(2026, time.November, 30, 10, 0), 104, 1), "not seeded")

	ticker.seedWith(stockTicker{
		ticker: Ticker{Symbol: "AAPL", LastPrice: 104, OpenPrice: 97, HighPrice: 105, LowPrice: 98, Volume: 6000},
		day:    monday, close: 104,
	})
	require.True(t, ticker.trade(newYorkTime(2026, time.November, 30, 15, 0), 106, 10))
	assert.Equal(t, 106.0, ticker.ticker.HighPrice)
	assert.InDelta(t, (106-97)/97.0*100, ticker.ticker.ChangePercent, 1e-9)
	assert.Equal(t, 6010.0, ticker.ticker.Volume)

	require.True(t, ticker.trade(newYorkTime(2026, time.December, 1, 9, 31), 100, 5))
	assert.Equal(t, 106.0, ticker.ticker.OpenPrice, "the previous day's last price is the reference")
	assert.Equal(t, 100.0, ticker.ticker.HighPrice)
	assert.Equal(t, 5.0, ticker.ticker.Volume)
	assert.InDelta(t, (100-106)/106.0*100, ticker.ticker.ChangePercent, 1e-9)
}
