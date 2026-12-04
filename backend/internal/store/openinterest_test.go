package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/market"
)

// interestAt is a synthetic reading of the open interest.
func interestAt(at time.Time, openInterest float64) market.OpenInterestPoint {
	return market.OpenInterestPoint{Time: at.Unix(), OpenInterest: openInterest, Value: openInterest * 100}
}

func TestOpenInterestReadingsAreEveryNthRecordedHour(t *testing.T) {
	queries := newStore(t).Queries()
	ctx := context.Background()
	start := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	var hours []market.OpenInterestPoint
	for hour := range 10 {
		hours = append(hours, interestAt(start.Add(time.Duration(hour)*time.Hour), float64(1000+hour)))
	}
	require.NoError(t, queries.SaveOpenInterest(ctx, "BTCUSDT", hours))
	require.NoError(t, queries.SaveOpenInterest(ctx, "ETHUSDT", hours[:1]))

	hourly, err := queries.OpenInterestReadings(ctx, "BTCUSDT", time.Hour, 3)
	require.NoError(t, err)
	fourHourly, err := queries.OpenInterestReadings(ctx, "BTCUSDT", 4*time.Hour, 1000)
	require.NoError(t, err)
	newest, err := queries.NewestOpenInterest(ctx, "BTCUSDT")
	require.NoError(t, err)

	assert.Equal(t, []market.OpenInterestPoint{hours[7], hours[8], hours[9]}, hourly, "the newest ones, oldest first")
	assert.Equal(t, []market.OpenInterestPoint{hours[0], hours[4], hours[8]}, fourHourly, "00:00, 04:00 and 08:00")
	assert.True(t, newest.Equal(start.Add(9*time.Hour)))
}

func TestOpenInterestIsReplacedPerHourAndDeletedAfterItsTime(t *testing.T) {
	queries := newStore(t).Queries()
	ctx := context.Background()
	start := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	first := []market.OpenInterestPoint{interestAt(start, 1), interestAt(start.Add(time.Hour), 2)}
	second := []market.OpenInterestPoint{interestAt(start.Add(time.Hour), 7), interestAt(start.Add(2*time.Hour), 3)}
	require.NoError(t, queries.SaveOpenInterest(ctx, "BTCUSDT", first))
	require.NoError(t, queries.SaveOpenInterest(ctx, "BTCUSDT", second))

	deleted, err := queries.DeleteOpenInterestBefore(ctx, start.Add(time.Hour))
	require.NoError(t, err)
	left, err := queries.OpenInterestReadings(ctx, "BTCUSDT", time.Hour, 1000)
	require.NoError(t, err)

	assert.EqualValues(t, 1, deleted)
	assert.Equal(t, second, left, "the reading of 01:00 was replaced, not doubled")
}

func TestContractsWithoutARecordingHaveNoNewestReading(t *testing.T) {
	queries := newStore(t).Queries()
	ctx := context.Background()

	newest, err := queries.NewestOpenInterest(ctx, "BTCUSDT")
	require.NoError(t, err)
	readings, err := queries.OpenInterestReadings(ctx, "BTCUSDT", time.Hour, 10)
	require.NoError(t, err)

	assert.True(t, newest.IsZero())
	assert.Empty(t, readings)
}
