package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/market"
)

// venueReading is a synthetic reading of one contract.
func venueReading(venue, contract string, at time.Time, interest float64, funding ...float64) market.VenueReading {
	reading := market.VenueReading{Venue: venue, Contract: contract, Time: at, OpenInterest: interest}
	if len(funding) > 0 {
		reading.Funding = &funding[0]
	}
	return reading
}

func TestDerivativesReadingsAreTheLastOfEachContractPerPeriod(t *testing.T) {
	queries := newStore(t).Queries()
	ctx := context.Background()
	start := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	require.NoError(t, queries.SaveDerivativesReadings(ctx, "BTC", []market.VenueReading{
		venueReading(market.VenueBinance, "BTCUSDT", start, 100, 0.0001),
		venueReading(market.VenueBinance, "BTCUSDT", start.Add(5*time.Minute), 101, 0.0002),
		venueReading(market.VenueOKX, "BTC-USD-SWAP", start.Add(10*time.Minute), 7),
		venueReading(market.VenueBinance, "BTCUSDT", start.Add(15*time.Minute), 103, 0.0003),
	}))
	require.NoError(t, queries.SaveDerivativesReadings(ctx, "ETH", []market.VenueReading{
		venueReading(market.VenueBinance, "ETHUSDT", start, 5000, 0.0001),
	}))

	readings, err := queries.DerivativesReadings(ctx, "BTC", 15*time.Minute, start, start.Add(time.Hour), 100)
	require.NoError(t, err)
	newest, err := queries.NewestDerivativesReading(ctx, "BTC")
	require.NoError(t, err)
	none, err := queries.NewestDerivativesReading(ctx, "SOL")
	require.NoError(t, err)

	// 10:00-10:15: Binance's reading of 10:05 and OKX's; 10:15-10:30: Binance's of 10:15. Oldest first.
	require.Len(t, readings, 3)
	assert.Equal(t, "BTCUSDT", readings[0].Contract)
	assert.True(t, readings[0].Time.Equal(start.Add(5*time.Minute)))
	assert.InDelta(t, 101, readings[0].OpenInterest, 1e-9)
	require.NotNil(t, readings[0].Funding)
	assert.InDelta(t, 0.0002, *readings[0].Funding, 1e-12)
	assert.Equal(t, "BTC-USD-SWAP", readings[1].Contract)
	assert.Nil(t, readings[1].Funding, "history readings have no funding")
	assert.InDelta(t, 103, readings[2].OpenInterest, 1e-9)
	assert.True(t, newest.Equal(start.Add(15*time.Minute)))
	assert.True(t, none.IsZero())
}

func TestAHistoryReadingKeepsTheFundingRecordedBefore(t *testing.T) {
	queries := newStore(t).Queries()
	ctx := context.Background()
	at := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	require.NoError(t, queries.SaveDerivativesReadings(ctx, "BTC", []market.VenueReading{venueReading(market.VenueBybit, "BTCUSDT", at, 30, 0.0001)}))

	require.NoError(t, queries.SaveDerivativesReadings(ctx, "BTC", []market.VenueReading{venueReading(market.VenueBybit, "BTCUSDT", at, 31)}))

	readings, err := queries.DerivativesReadings(ctx, "BTC", 5*time.Minute, at, at.Add(time.Minute), 10)
	require.NoError(t, err)
	require.Len(t, readings, 1)
	assert.InDelta(t, 31, readings[0].OpenInterest, 1e-9, "the open interest is replaced")
	require.NotNil(t, readings[0].Funding)
	assert.InDelta(t, 0.0001, *readings[0].Funding, 1e-12)
}

func TestAReadingThatComesTwiceInOneCallIsStoredOnce(t *testing.T) {
	queries := newStore(t).Queries()
	ctx := context.Background()
	at := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

	require.NoError(t, queries.SaveDerivativesReadings(ctx, "BTC", []market.VenueReading{
		venueReading(market.VenueOKX, "BTC-USDT-SWAP", at, 25),
		venueReading(market.VenueOKX, "BTC-USDT-SWAP", at, 25, 0.0001),
	}))

	readings, err := queries.DerivativesReadings(ctx, "BTC", 5*time.Minute, at, at.Add(time.Minute), 10)
	require.NoError(t, err)
	require.Len(t, readings, 1)
	assert.NotNil(t, readings[0].Funding, "the one with funding is kept")
}

func TestOldDerivativesReadingsAreThinnedToFullHoursAndDeleted(t *testing.T) {
	queries := newStore(t).Queries()
	ctx := context.Background()
	start := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	var readings []market.VenueReading
	for minutes := 0; minutes <= 120; minutes += 30 {
		readings = append(readings, venueReading(market.VenueDeribit, "BTC-PERPETUAL", start.Add(time.Duration(minutes)*time.Minute), float64(minutes)))
	}
	require.NoError(t, queries.SaveDerivativesReadings(ctx, "BTC", readings))

	thinned, err := queries.ThinDerivativesReadings(ctx, start.Add(100*time.Minute))
	require.NoError(t, err)
	deleted, err := queries.DeleteDerivativesReadingsBefore(ctx, start.Add(30*time.Minute))
	require.NoError(t, err)
	left, err := queries.DerivativesReadings(ctx, "BTC", 5*time.Minute, start, start.Add(3*time.Hour), 10)
	require.NoError(t, err)

	assert.EqualValues(t, 2, thinned, "10:30 and 11:30 are not on a full hour")
	assert.EqualValues(t, 1, deleted, "10:00")
	require.Len(t, left, 2)
	assert.True(t, left[0].Time.Equal(start.Add(time.Hour)), "11:00 stays")
	assert.True(t, left[1].Time.Equal(start.Add(2*time.Hour)), "12:00 is newer than the thinning")
}

func TestDerivativesReadingsAreChecked(t *testing.T) {
	queries := newStore(t).Queries()
	ctx := context.Background()
	at := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

	for _, bad := range []market.VenueReading{
		venueReading("ftx", "BTCUSDT", at, 1),
		venueReading(market.VenueBinance, "btc usdt", at, 1),
		venueReading(market.VenueBinance, "BTCUSDT", at, -1),
		venueReading(market.VenueBinance, "BTCUSDT", at, 1, 2),
	} {
		assert.Error(t, queries.SaveDerivativesReadings(ctx, "BTC", []market.VenueReading{bad}), bad)
	}
}
