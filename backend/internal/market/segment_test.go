package market

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func minuteBar(minute int64, close, high, low float64) Candle {
	return Candle{Time: minute, Open: close, High: high, Low: low, Close: close}
}

func TestPriceTrackerReportsThePathBetweenUpdates(t *testing.T) {
	var tracker PriceTracker

	_, hasPrev, current := tracker.Advance(minuteBar(60, 100, 101, 99))
	assert.False(t, hasPrev)
	assert.True(t, current)

	// Same minute, the high rose to 104 in between although the price is back at 100.5.
	segment, hasPrev, _ := tracker.Advance(minuteBar(60, 100.5, 104, 99))
	assert.True(t, hasPrev)
	assert.Equal(t, Segment{Prev: 100, Last: 100.5, Low: 100, High: 104}, segment)

	// Same minute, an old low (99) is not part of the new segment.
	segment, _, _ = tracker.Advance(minuteBar(60, 101, 104, 99))
	assert.Equal(t, Segment{Prev: 100.5, Last: 101, Low: 100.5, High: 101}, segment)

	// New minute: its whole range happened since the previous update.
	segment, _, _ = tracker.Advance(minuteBar(120, 102, 103, 97))
	assert.Equal(t, Segment{Prev: 101, Last: 102, Low: 97, High: 103}, segment)

	// A late update of an older minute is ignored.
	_, _, current = tracker.Advance(minuteBar(60, 50, 50, 50))
	assert.False(t, current)
}

func TestPriceTrackerRemembersTheLastPrice(t *testing.T) {
	var tracker PriceTracker
	_, known := tracker.LastPrice()
	assert.False(t, known)

	tracker.Advance(minuteBar(60, 101.5, 102, 101))

	price, known := tracker.LastPrice()
	assert.True(t, known)
	assert.Equal(t, 101.5, price)
}
