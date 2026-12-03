package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/market"
)

func book(symbol string, at time.Time, bidsFrom int64) market.OrderBookSnapshot {
	return market.OrderBookSnapshot{
		Symbol: symbol, Time: at, Step: 25,
		BidsFrom: bidsFrom, Bids: []float32{1.5, 0, 2.25},
		AsksFrom: bidsFrom + 3, Asks: []float32{4},
	}
}

func TestOrderBookColumnsHoldTheNewestBookOfEachPeriod(t *testing.T) {
	queries := newStore(t).Queries()
	ctx := context.Background()
	start := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	for minute := range 10 {
		require.NoError(t, queries.SaveOrderBook(ctx, book("BTCUSDT", start.Add(time.Duration(minute)*time.Minute), int64(2000+minute))))
	}
	require.NoError(t, queries.SaveOrderBook(ctx, book("ETHUSDT", start, 1)))

	columns, err := queries.OrderBookColumns(ctx, "BTCUSDT", 5*time.Minute, start, start.Add(10*time.Minute), 1000)

	require.NoError(t, err)
	require.Len(t, columns, 2)
	assert.True(t, columns[0].Time.Equal(start), "a column carries the start of its period")
	assert.Equal(t, int64(2004), columns[0].BidsFrom, "the newest book of 10:00-10:05")
	assert.True(t, columns[1].Time.Equal(start.Add(5*time.Minute)))
	assert.Equal(t, int64(2009), columns[1].BidsFrom)
	assert.Equal(t, []float32{1.5, 0, 2.25}, columns[1].Bids)
	assert.Equal(t, int64(2012), columns[1].AsksFrom)
	assert.Equal(t, []float32{4}, columns[1].Asks)
	assert.InDelta(t, 25, columns[1].Step, 1e-12)

	newest, err := queries.OrderBookColumns(ctx, "BTCUSDT", time.Minute, start, start.Add(10*time.Minute), 3)
	require.NoError(t, err)
	require.Len(t, newest, 3, "the newest periods when there are more than the limit")
	assert.Equal(t, []int64{2007, 2008, 2009}, []int64{newest[0].BidsFrom, newest[1].BidsFrom, newest[2].BidsFrom})
}

func TestOrderBooksAreReplacedPerMinuteAndDeletedAfterTheirTime(t *testing.T) {
	queries := newStore(t).Queries()
	ctx := context.Background()
	start := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	for minute := range 4 {
		require.NoError(t, queries.SaveOrderBook(ctx, book("BTCUSDT", start.Add(time.Duration(minute)*time.Minute), 1)))
	}
	require.NoError(t, queries.SaveOrderBook(ctx, book("BTCUSDT", start, 7)))

	deleted, err := queries.DeleteOrderBooksBefore(ctx, start.Add(2*time.Minute))
	require.NoError(t, err)
	left, err := queries.OrderBookColumns(ctx, "BTCUSDT", time.Minute, start, start.Add(time.Hour), 1000)
	require.NoError(t, err)

	assert.EqualValues(t, 2, deleted)
	assert.Len(t, left, 2)
	all, err := queries.OrderBookColumns(ctx, "BTCUSDT", time.Hour, start.Add(-time.Hour), start.Add(time.Hour), 1000)
	require.NoError(t, err)
	assert.Len(t, all, 1)
}

func TestOrderBookReplacementKeepsOneRowPerMinute(t *testing.T) {
	queries := newStore(t).Queries()
	ctx := context.Background()
	at := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

	require.NoError(t, queries.SaveOrderBook(ctx, book("BTCUSDT", at, 1)))
	require.NoError(t, queries.SaveOrderBook(ctx, book("BTCUSDT", at, 7)))
	columns, err := queries.OrderBookColumns(ctx, "BTCUSDT", time.Minute, at, at.Add(time.Minute), 1000)

	require.NoError(t, err)
	require.Len(t, columns, 1)
	assert.Equal(t, int64(7), columns[0].BidsFrom)
}
