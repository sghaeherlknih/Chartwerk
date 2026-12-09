package market

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/testsupport/fakemarket"
)

func fakeVenues(t *testing.T) (*Venues, *fakemarket.Provider) {
	t.Helper()
	provider := fakemarket.New(t)
	url := provider.REST.URL
	return NewVenues(VenueURLs{Binance: url, Bybit: url, OKX: url, Hyperliquid: url, Deribit: url}, 2*time.Second), provider
}

// byContract indexes readings by venue and contract.
func byContract(readings []VenueReading) map[string]VenueReading {
	found := map[string]VenueReading{}
	for _, reading := range readings {
		found[reading.Venue+" "+reading.Contract] = reading
	}
	return found
}

func TestEveryVenueCountsOneSideInTheBaseAssetAndFundingPerEightHours(t *testing.T) {
	venues, _ := fakeVenues(t)
	at := time.Unix(1700000100, 0)

	readings, failed := venues.Readings(context.Background(), "BTC", at)

	require.Empty(t, failed)
	found := byContract(readings)
	want := map[string][2]float64{
		// Open interest in BTC, funding per eight hours.
		"binance BTCUSDT":       {100, 0.000075},
		"binance BTCUSDC":       {20, 0.0002},  // settles every four hours
		"bybit BTCUSDT":         {30, 0.0001},  // the single side, not both
		"bybit BTCUSD":          {10, 0.0004},  // 1000 dollars at 100, every four hours
		"okx BTC-USDT-SWAP":     {25, 0.0001},  // the open interest in the base asset
		"okx BTC-USD-SWAP":      {5, 0.0002},   // every four hours
		"hyperliquid BTC":       {20, 0.00008}, // both sides halved, hourly funding
		"deribit BTC-PERPETUAL": {15, 0.0003},  // 1500 dollars at 100
	}
	require.Len(t, found, len(want))
	for contract, figures := range want {
		reading, ok := found[contract]
		require.True(t, ok, contract)
		assert.InDelta(t, figures[0], reading.OpenInterest, 1e-9, contract)
		require.NotNil(t, reading.Funding, contract)
		assert.InDelta(t, figures[1], *reading.Funding, 1e-12, contract)
		assert.Equal(t, at, reading.Time, contract)
	}
}

func TestContractsAVenueDoesNotListAreLeftOut(t *testing.T) {
	venues, _ := fakeVenues(t)

	readings, failed := venues.Readings(context.Background(), "SOL", time.Now())

	// Every venue but Hyperliquid answers that it has no such contract; that is no failure.
	assert.Empty(t, failed)
	require.Len(t, readings, 1)
	assert.Equal(t, VenueHyperliquid, readings[0].Venue)
	assert.InDelta(t, 4500, readings[0].OpenInterest, 1e-9)
}

func TestAFailingVenueLeavesTheOthersAlone(t *testing.T) {
	venues, provider := fakeVenues(t)
	provider.FailVenue(fakemarket.VenueOKX)

	readings, failed := venues.Readings(context.Background(), "BTC", time.Now())

	require.Contains(t, failed, VenueOKX)
	assert.ErrorIs(t, failed[VenueOKX], ErrUnavailable)
	assert.Len(t, failed, 1)
	for _, reading := range readings {
		assert.NotEqual(t, VenueOKX, reading.Venue)
	}
	assert.Len(t, readings, 6)
}

func TestTheVenuesHistoryComesFromTheVenuesThatKeepOne(t *testing.T) {
	venues, provider := fakeVenues(t)
	now := time.Unix(1700003000, 0)

	history, failed := venues.History(context.Background(), "BTC", time.Time{}, now)

	require.Empty(t, failed)
	counts := map[string]int{}
	for _, reading := range history {
		counts[reading.Venue+" "+reading.Contract]++
		assert.Nil(t, reading.Funding, "the histories have no funding")
	}
	assert.Equal(t, map[string]int{
		"binance BTCUSDT":   2, // BTCUSDC has none at the fake provider
		"bybit BTCUSDT":     3, // two pages; the inverse contract has no history in coins
		"okx BTC-USDT-SWAP": 2,
		"okx BTC-USD-SWAP":  2,
	}, counts)
	assert.Equal(t, 2, provider.BybitHistoryRequests(), "Bybit's pages follow its cursor")
	found := byContract(history)
	assert.InDelta(t, 23, found["okx BTC-USDT-SWAP"].OpenInterest, 1e-9, "the oldest row is the last one kept")
}

func TestInvalidFiguresAreRejected(t *testing.T) {
	for _, figures := range [][2]float64{{-1, 0}, {1, 1.5}} {
		_, err := newReading(VenueBinance, "BTCUSDT", figures[0], figures[1])

		assert.ErrorIs(t, err, ErrInvalidResponse, figures)
	}
}
