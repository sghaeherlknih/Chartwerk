package market

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/logging"
	"backend/internal/testsupport/fakemarket"
)

// memoryDerivatives keeps readings in memory, one per asset, contract and time.
type memoryDerivatives struct {
	mu       sync.Mutex
	readings map[string]VenueReading
	thinned  []time.Time
	deleted  []time.Time
	// err, when set, is the answer to every call (a database outage).
	err error
}

func newMemoryDerivatives() *memoryDerivatives {
	return &memoryDerivatives{readings: map[string]VenueReading{}}
}

func (m *memoryDerivatives) SaveDerivativesReadings(_ context.Context, asset string, readings []VenueReading) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	for _, reading := range readings {
		m.readings[asset+" "+reading.Venue+" "+reading.Contract+" "+reading.Time.UTC().Format(time.RFC3339)] = reading
	}
	return nil
}

func (m *memoryDerivatives) NewestDerivativesReading(_ context.Context, asset string) (time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return time.Time{}, m.err
	}
	var newest time.Time
	for key, reading := range m.readings {
		if strings.HasPrefix(key, asset+" ") && reading.Time.After(newest) {
			newest = reading.Time
		}
	}
	return newest, nil
}

func (m *memoryDerivatives) ThinDerivativesReadings(_ context.Context, before time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.thinned = append(m.thinned, before)
	return 0, nil
}

func (m *memoryDerivatives) DeleteDerivativesReadingsBefore(_ context.Context, before time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleted = append(m.deleted, before)
	return 0, nil
}

// count returns how many readings of the venue are stored, and how many of them carry funding.
func (m *memoryDerivatives) count(venue string) (all, withFunding int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, reading := range m.readings {
		if reading.Venue == venue {
			all++
			if reading.Funding != nil {
				withFunding++
			}
		}
	}
	return all, withFunding
}

func newTestDerivativesRecorder(t *testing.T) (*DerivativesRecorder, *memoryDerivatives, *fakemarket.Provider, *bytes.Buffer, *time.Time) {
	t.Helper()
	venues, provider := fakeVenues(t)
	store := newMemoryDerivatives()
	logs := &bytes.Buffer{}
	recorder := NewDerivativesRecorder(venues, store, []string{"BTC"}, logging.New(logs, slog.LevelDebug))
	now := time.Unix(1700003100, 0)
	recorder.now = func() time.Time { return now }
	return recorder, store, provider, logs, &now
}

func TestTheFirstRunReadsTheVenuesHistoryAndTheirCurrentFigures(t *testing.T) {
	recorder, store, provider, _, _ := newTestDerivativesRecorder(t)

	recorder.record(context.Background(), "BTC")

	// History (no funding) plus one current reading per contract (with funding).
	binance, binanceFunding := store.count(VenueBinance)
	assert.Equal(t, [2]int{4, 2}, [2]int{binance, binanceFunding}, "two history readings of BTCUSDT, both contracts now")
	bybit, _ := store.count(VenueBybit)
	assert.Equal(t, 5, bybit, "three history readings of BTCUSDT, both contracts now")
	okx, _ := store.count(VenueOKX)
	assert.Equal(t, 6, okx)
	hyperliquid, hyperliquidFunding := store.count(VenueHyperliquid)
	assert.Equal(t, [2]int{1, 1}, [2]int{hyperliquid, hyperliquidFunding}, "no history")
	assert.Equal(t, 2, provider.BybitHistoryRequests())
}

func TestLaterRunsReadOnlyTheCurrentFigures(t *testing.T) {
	recorder, store, provider, _, now := newTestDerivativesRecorder(t)
	ctx := context.Background()
	recorder.record(ctx, "BTC")

	*now = now.Add(DerivativesInterval)
	recorder.record(ctx, "BTC")

	assert.Equal(t, 2, provider.BybitHistoryRequests(), "the history is read once after the start")
	hyperliquid, _ := store.count(VenueHyperliquid)
	assert.Equal(t, 2, hyperliquid, "one reading every five minutes")
	for _, reading := range store.readings {
		if reading.Funding != nil {
			assert.Zero(t, reading.Time.Unix()%int64(DerivativesInterval/time.Second), "current readings lie on the five-minute grid")
		}
	}
}

func TestARestartAfterAShortPauseSkipsTheHistory(t *testing.T) {
	recorder, store, provider, _, now := newTestDerivativesRecorder(t)
	ctx := context.Background()
	recorder.record(ctx, "BTC")
	before := provider.BybitHistoryRequests()

	restarted := NewDerivativesRecorder(recorder.venues, store, []string{"BTC"}, recorder.logger)
	restarted.now = func() time.Time { return now.Add(DerivativesInterval) }
	restarted.record(ctx, "BTC")

	assert.Equal(t, before, provider.BybitHistoryRequests(), "nothing is missing that the history could fill")
}

func TestAFailingVenueIsReportedOnceAndSoIsItsRecovery(t *testing.T) {
	recorder, store, provider, logs, now := newTestDerivativesRecorder(t)
	ctx := context.Background()
	recorder.record(ctx, "BTC")
	provider.FailVenue(fakemarket.VenueDeribit)

	// Two failures stay below the circuit breaker's threshold, which would pause for real seconds.
	for range 2 {
		*now = now.Add(DerivativesInterval)
		recorder.record(ctx, "BTC")
	}
	provider.RecoverVenue(fakemarket.VenueDeribit)
	for range 2 {
		*now = now.Add(DerivativesInterval)
		recorder.record(ctx, "BTC")
	}

	assert.Equal(t, 1, strings.Count(logs.String(), eventDerivativesFailed), "once, not every run")
	assert.Equal(t, 1, strings.Count(logs.String(), eventDerivativesRecovered))
	assert.Contains(t, logs.String(), `"venue":"deribit"`)
	hyperliquid, _ := store.count(VenueHyperliquid)
	assert.Equal(t, 5, hyperliquid, "the other venues are recorded throughout")
	deribit, _ := store.count(VenueDeribit)
	assert.Equal(t, 3, deribit, "before and after the outage")
}

func TestADatabaseThatTakesNothingIsReportedOnce(t *testing.T) {
	recorder, store, _, logs, now := newTestDerivativesRecorder(t)
	ctx := context.Background()
	store.err = errors.New("database is down")

	recorder.record(ctx, "BTC")
	*now = now.Add(DerivativesInterval)
	recorder.record(ctx, "BTC")
	store.err = nil
	*now = now.Add(DerivativesInterval)
	recorder.record(ctx, "BTC")

	assert.Equal(t, 1, strings.Count(logs.String(), eventDerivativesNotSaved))
	assert.Equal(t, 1, strings.Count(logs.String(), eventDerivativesSaved))
	bybit, _ := store.count(VenueBybit)
	assert.Equal(t, 5, bybit, "the history is read once the database takes it")
}

func TestTheRecorderThinsAndDeletesOldReadings(t *testing.T) {
	recorder, store, _, _, now := newTestDerivativesRecorder(t)

	recorder.cleanup(context.Background())

	assert.Equal(t, []time.Time{now.Add(-30 * 24 * time.Hour)}, store.thinned)
	assert.Equal(t, []time.Time{now.Add(-DerivativesRetention)}, store.deleted)
}

func TestARecorderWithoutAssetsReadsNothing(t *testing.T) {
	venues, provider := fakeVenues(t)
	recorder := NewDerivativesRecorder(venues, newMemoryDerivatives(), nil, logging.New(&bytes.Buffer{}, slog.LevelDebug))

	recorder.Run(context.Background()) // returns at once without assets

	assert.Zero(t, provider.BybitHistoryRequests())
	assert.False(t, recorder.Records("BTC"))
	assert.Empty(t, recorder.Assets())
}

func reading(venue, contract string, at int64, interest float64, funding ...float64) VenueReading {
	r := VenueReading{Venue: venue, Contract: contract, Time: time.Unix(at, 0), OpenInterest: interest}
	if len(funding) > 0 {
		r.Funding = &funding[0]
	}
	return r
}

func TestBarsSumTheVenuesAndWeighTheFundingByOpenInterest(t *testing.T) {
	interval := mustInterval(t, "5m")
	readings := []VenueReading{
		reading(VenueBinance, "BTCUSDT", 600, 100, 0.0001),
		reading(VenueBinance, "BTCUSDC", 600, 20, 0.0002),
		reading(VenueBybit, "BTCUSDT", 600, 30, -0.0001),
		reading(VenueOKX, "BTC-USDT-SWAP", 600, 50), // from the history: no funding
	}

	bars := SummarizeDerivatives(readings, interval)

	require.Len(t, bars, 1)
	assert.Equal(t, int64(600), bars[0].Time)
	assert.InDelta(t, 200, bars[0].OpenInterest, 1e-9)
	assert.Equal(t, map[string]float64{VenueBinance: 120, VenueBybit: 30, VenueOKX: 50}, bars[0].Venues)
	require.NotNil(t, bars[0].Funding)
	// (100 * 0.0001 + 20 * 0.0002 - 30 * 0.0001) / 150
	assert.InDelta(t, 0.011/150, *bars[0].Funding, 1e-12)
}

func TestAReadingStandsForLaterBarsUntilItIsTooOld(t *testing.T) {
	interval := mustInterval(t, "5m")
	readings := []VenueReading{
		reading(VenueOKX, "BTC-USDT-SWAP", 3600, 50), // hourly history
		reading(VenueBinance, "BTCUSDT", 3900, 100),
		reading(VenueBinance, "BTCUSDT", 3600+3600+300, 101),
		reading(VenueBinance, "BTCUSDT", 3600+3600+600, 102),
	}

	bars := SummarizeDerivatives(readings, interval)

	require.Len(t, bars, 4)
	assert.InDelta(t, 50, bars[0].OpenInterest, 1e-9)
	assert.InDelta(t, 150, bars[1].OpenInterest, 1e-9, "the hourly reading still stands")
	assert.InDelta(t, 151, bars[2].OpenInterest, 1e-9, "65 minutes later it still counts")
	assert.InDelta(t, 102, bars[3].OpenInterest, 1e-9, "70 minutes later it is too old")
	assert.Nil(t, bars[0].Funding)
}

func TestLongBarsTakeEachContractsLastReading(t *testing.T) {
	week := mustInterval(t, "1w")
	monday := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC).Unix()
	readings := []VenueReading{
		reading(VenueBinance, "BTCUSDT", monday, 90),
		reading(VenueBinance, "BTCUSDT", monday+3*86400, 110),
		reading(VenueBybit, "BTCUSDT", monday+4*86400, 30),
	}

	bars := SummarizeDerivatives(readings, week)

	require.Len(t, bars, 1)
	assert.Equal(t, monday, bars[0].Time)
	assert.InDelta(t, 140, bars[0].OpenInterest, 1e-9)
	assert.NotNil(t, SummarizeDerivatives(nil, week), "an empty answer is a list, not null")
}
