package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/market"
)

func liquidation(symbol string, at time.Time, side string, price, quantity float64) market.Liquidation {
	return market.Liquidation{Symbol: symbol, Time: at, Side: side, Price: price, Quantity: quantity}
}

func TestLiquidationBinsSumEachSidePerPeriod(t *testing.T) {
	queries := newStore(t).Queries()
	ctx := context.Background()
	start := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	require.NoError(t, queries.SaveLiquidations(ctx, []market.Liquidation{
		liquidation("BTCUSDT", start.Add(10*time.Second), market.LiquidationSell, 100, 2),
		liquidation("BTCUSDT", start.Add(4*time.Minute+500*time.Millisecond), market.LiquidationSell, 110, 1),
		liquidation("BTCUSDT", start.Add(2*time.Minute), market.LiquidationBuy, 120, 0.5),
		liquidation("BTCUSDT", start.Add(7*time.Minute), market.LiquidationBuy, 130, 1),
		liquidation("ETHUSDT", start.Add(time.Minute), market.LiquidationSell, 5, 10),
	}))

	bins, err := queries.LiquidationBins(ctx, "BTCUSDT", 5*time.Minute, start, start.Add(10*time.Minute), 1000)

	require.NoError(t, err)
	require.Len(t, bins, 3)
	assert.True(t, bins[0].Time.Equal(start), "a sum carries the start of its period")
	assert.Equal(t, market.LiquidationBuy, bins[0].Side)
	assert.EqualValues(t, 1, bins[0].Count)
	assert.InDelta(t, 0.5, bins[0].Quantity, 1e-12)
	assert.InDelta(t, 60, bins[0].Value, 1e-12)
	assert.Equal(t, market.LiquidationSell, bins[1].Side)
	assert.EqualValues(t, 2, bins[1].Count)
	assert.InDelta(t, 3, bins[1].Quantity, 1e-12)
	assert.InDelta(t, 310, bins[1].Value, 1e-12)
	assert.True(t, bins[2].Time.Equal(start.Add(5*time.Minute)))
	assert.Equal(t, market.LiquidationBuy, bins[2].Side)

	newest, err := queries.LiquidationBins(ctx, "BTCUSDT", 5*time.Minute, start, start.Add(10*time.Minute), 1)
	require.NoError(t, err)
	require.Len(t, newest, 1, "the newest sums when there are more than the limit")
	assert.True(t, newest[0].Time.Equal(start.Add(5*time.Minute)))
}

func TestLiquidationsAreKeptOnceAndDeletedAfterTheirTime(t *testing.T) {
	queries := newStore(t).Queries()
	ctx := context.Background()
	start := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	first := liquidation("BTCUSDT", start, market.LiquidationSell, 100, 1)
	require.NoError(t, queries.SaveLiquidations(ctx, []market.Liquidation{first, liquidation("BTCUSDT", start.Add(time.Hour), market.LiquidationBuy, 100, 1)}))
	// The same liquidation once more, e.g. after a reconnect, is not counted twice.
	require.NoError(t, queries.SaveLiquidations(ctx, []market.Liquidation{first}))

	all, err := queries.LiquidationBins(ctx, "BTCUSDT", 24*time.Hour, start.Add(-time.Hour), start.Add(2*time.Hour), 1000)
	require.NoError(t, err)
	require.Len(t, all, 2)
	assert.EqualValues(t, 1, all[1].Count)

	deleted, err := queries.DeleteLiquidationsBefore(ctx, start.Add(time.Minute))
	require.NoError(t, err)
	left, err := queries.LiquidationBins(ctx, "BTCUSDT", 24*time.Hour, start.Add(-time.Hour), start.Add(2*time.Hour), 1000)
	require.NoError(t, err)

	assert.EqualValues(t, 1, deleted)
	require.Len(t, left, 1)
	assert.Equal(t, market.LiquidationBuy, left[0].Side)
}

func TestLiquidationsOutsideTheirLimitsAreRejected(t *testing.T) {
	queries := newStore(t).Queries()
	ctx := context.Background()
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

	for _, bad := range []market.Liquidation{
		liquidation("btcusdt", at, market.LiquidationSell, 100, 1),
		liquidation("BTCUSDT", at, "close", 100, 1),
		liquidation("BTCUSDT", at, market.LiquidationSell, 0, 1),
		liquidation("BTCUSDT", at, market.LiquidationSell, 100, -1),
	} {
		assert.Error(t, queries.SaveLiquidations(ctx, []market.Liquidation{bad}), "%+v", bad)
	}
}
