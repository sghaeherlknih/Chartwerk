package market

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/logging"
)

// memoryInterest keeps recorded open interest in memory, one reading per contract and time.
type memoryInterest struct {
	mu       sync.Mutex
	readings map[string]map[int64]OpenInterestPoint
	deleted  []time.Time
	// err, when set, is the answer to every call (a database outage).
	err error
}

func newMemoryInterest() *memoryInterest {
	return &memoryInterest{readings: map[string]map[int64]OpenInterestPoint{}}
}

func (m *memoryInterest) SaveOpenInterest(_ context.Context, symbol string, points []OpenInterestPoint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	if m.readings[symbol] == nil {
		m.readings[symbol] = map[int64]OpenInterestPoint{}
	}
	for _, point := range points {
		m.readings[symbol][point.Time] = point
	}
	return nil
}

func (m *memoryInterest) NewestOpenInterest(_ context.Context, symbol string) (time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return time.Time{}, m.err
	}
	var newest int64
	for at := range m.readings[symbol] {
		newest = max(newest, at)
	}
	if newest == 0 {
		return time.Time{}, nil
	}
	return time.Unix(newest, 0), nil
}

func (m *memoryInterest) OpenInterestReadings(_ context.Context, symbol string, every time.Duration, limit int) ([]OpenInterestPoint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	points := []OpenInterestPoint{}
	for at, point := range m.readings[symbol] {
		if at%int64(every/time.Second) == 0 {
			points = append(points, point)
		}
	}
	slices.SortFunc(points, func(a, b OpenInterestPoint) int { return cmp.Compare(a.Time, b.Time) })
	return points[max(0, len(points)-limit):], nil
}

func (m *memoryInterest) DeleteOpenInterestBefore(_ context.Context, before time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return 0, m.err
	}
	m.deleted = append(m.deleted, before)
	var deleted int64
	for _, readings := range m.readings {
		for at := range readings {
			if at < before.Unix() {
				delete(readings, at)
				deleted++
			}
		}
	}
	return deleted, nil
}

func (m *memoryInterest) count(symbol string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.readings[symbol])
}

func (m *memoryInterest) deletions() []time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.deleted)
}

// answer makes the fake provider send body instead of its history; empty: the history again.
func (f *fakeFutures) answer(body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.body = body
}

// queries returns the parsed queries the fake provider was asked.
func (f *fakeFutures) queries(t *testing.T) []url.Values {
	t.Helper()
	var queries []url.Values
	for _, raw := range f.requests() {
		query, err := url.ParseQuery(raw)
		require.NoError(t, err)
		queries = append(queries, query)
	}
	return queries
}

// newTestRecorder records symbols from the fake provider into memory. Its clock starts ten minutes
// after the provider's newest reading, which lies on a full hour.
func newTestRecorder(t *testing.T, fake *fakeFutures, symbols ...string) (*OpenInterestRecorder, *memoryInterest, *bytes.Buffer, *time.Time) {
	t.Helper()
	logs := &bytes.Buffer{}
	store := newMemoryInterest()
	recorder := NewFutures(fake.server.URL, 2*time.Second).NewOpenInterestRecorder(store, symbols, logging.New(logs, slog.LevelDebug))
	now := time.Unix(fakeFuturesNewest, 0).Add(10 * time.Minute)
	recorder.now = func() time.Time { return now }
	return recorder, store, logs, &now
}

func TestTheFirstRecordingReadsTheProvidersWholeMonth(t *testing.T) {
	fake := newFakeFutures(t, 2000)
	recorder, store, _, _ := newTestRecorder(t, fake, "BTCUSDT")

	recorder.recordAll(context.Background())

	queries := fake.queries(t)
	require.Len(t, queries, 2, "744 hourly readings in two pages")
	assert.Equal(t, "500", queries[0].Get("limit"))
	assert.Equal(t, "1h", queries[0].Get("period"))
	assert.Equal(t, "BTCUSDT", queries[0].Get("symbol"))
	assert.False(t, queries[0].Has("endTime"))
	assert.Equal(t, "244", queries[1].Get("limit"))
	assert.True(t, queries[1].Has("endTime"))
	assert.Equal(t, 744, store.count("BTCUSDT"))
}

func TestTheRecorderAsksOnlyForTheHoursItMissed(t *testing.T) {
	fake := newFakeFutures(t, 2000)
	recorder, _, _, now := newTestRecorder(t, fake, "BTCUSDT")
	ctx := context.Background()
	recorder.recordAll(ctx)

	// The reading of the current hour is there: the next runs of this hour ask nothing.
	*now = now.Add(45 * time.Minute)
	recorder.recordAll(ctx)
	require.Len(t, fake.requests(), 2)

	// Two hours later: the two missing hours and the newest recorded one again.
	*now = now.Add(2 * time.Hour)
	recorder.recordAll(ctx)

	queries := fake.queries(t)
	require.Len(t, queries, 3)
	assert.Equal(t, "3", queries[2].Get("limit"))
	assert.False(t, queries[2].Has("endTime"))
}

func TestARecordingThatFailsIsReportedOnceAndSoIsItsRecovery(t *testing.T) {
	fake := newFakeFutures(t, 2000)
	recorder, store, logs, now := newTestRecorder(t, fake, "BTCUSDT")
	ctx := context.Background()

	fake.answer("not json")
	recorder.recordAll(ctx)
	*now = now.Add(5 * time.Minute)
	recorder.recordAll(ctx)
	require.Zero(t, store.count("BTCUSDT"))
	fake.answer("")
	*now = now.Add(5 * time.Minute)
	recorder.recordAll(ctx)
	*now = now.Add(5 * time.Minute)
	recorder.recordAll(ctx)

	assert.Equal(t, 1, strings.Count(logs.String(), eventOpenInterestFailed), "once, not every run")
	assert.Equal(t, 1, strings.Count(logs.String(), eventOpenInterestRecovered))
	assert.Contains(t, logs.String(), `"symbol":"BTCUSDT"`)
	assert.Equal(t, 744, store.count("BTCUSDT"))
}

func TestAContractTheProviderDoesNotListIsAnError(t *testing.T) {
	fake := newFakeFutures(t, 10)
	recorder, store, logs, _ := newTestRecorder(t, fake, "SOLUSDT")

	err := recorder.record(context.Background(), "SOLUSDT")
	recorder.recordAll(context.Background())

	require.ErrorIs(t, err, errNoPerpetual)
	assert.Zero(t, store.count("SOLUSDT"))
	assert.Equal(t, 1, strings.Count(logs.String(), eventOpenInterestFailed))
	assert.Contains(t, logs.String(), `"symbol":"SOLUSDT"`)
}

func TestTheRecorderDeletesReadingsPastTheRetention(t *testing.T) {
	recorder, store, _, now := newTestRecorder(t, newFakeFutures(t, 10), "BTCUSDT")
	require.NoError(t, store.SaveOpenInterest(context.Background(), "BTCUSDT", []OpenInterestPoint{
		{Time: now.Add(-401 * 24 * time.Hour).Unix(), OpenInterest: 1},
		{Time: now.Add(-399 * 24 * time.Hour).Unix(), OpenInterest: 2},
	}))

	recorder.cleanup(context.Background())

	assert.Equal(t, []time.Time{now.Add(-400 * 24 * time.Hour)}, store.deletions())
	assert.Equal(t, 1, store.count("BTCUSDT"))
}

func TestTheRecorderRecordsAndCleansUpAtOnceAndStopsWithItsContext(t *testing.T) {
	fake := newFakeFutures(t, 2000)
	recorder, store, _, _ := newTestRecorder(t, fake, "BTCUSDT")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		recorder.Run(ctx)
		close(done)
	}()

	require.Eventually(t, func() bool { return store.count("BTCUSDT") == 744 }, 5*time.Second, 10*time.Millisecond)
	assert.Len(t, store.deletions(), 1)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the recorder did not stop with its context")
	}
}

func TestARecorderWithoutContractsDoesNothing(t *testing.T) {
	fake := newFakeFutures(t, 10)
	recorder, store, _, _ := newTestRecorder(t, fake)

	recorder.Run(context.Background()) // returns at once

	assert.Empty(t, fake.requests())
	assert.Empty(t, store.deletions())
}

// hourlyInterest returns ten synthetic hourly readings from midnight on.
func hourlyInterest() []OpenInterestPoint {
	start := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC).Unix()
	hours := make([]OpenInterestPoint, 10)
	for hour := range hours {
		hours[hour] = OpenInterestPoint{Time: start + int64(hour)*3600, OpenInterest: float64(1000 + hour), Value: float64(1000+hour) * 100}
	}
	return hours
}

func TestRecordedContractsAnswerHourlyAndLongerPeriodsFromTheirRecording(t *testing.T) {
	fake := newFakeFutures(t, 100)
	futures := NewFutures(fake.server.URL, 2*time.Second)
	store := newMemoryInterest()
	hours := hourlyInterest()
	require.NoError(t, store.SaveOpenInterest(context.Background(), "BTCUSDT", hours))
	futures.NewOpenInterestRecorder(store, []string{"BTCUSDT"}, logging.New(&bytes.Buffer{}, slog.LevelDebug))
	ctx := context.Background()

	hourly, err := futures.OpenInterest(ctx, "BTCUSDT", "1h", 3)
	require.NoError(t, err)
	fourHourly, err := futures.OpenInterest(ctx, "BTCUSDT", "4h", 100)
	require.NoError(t, err)

	assert.Equal(t, hours[7:], hourly, "the newest ones, oldest first")
	assert.Equal(t, []OpenInterestPoint{hours[0], hours[4], hours[8]}, fourHourly, "every fourth hour from the epoch on")
	assert.Empty(t, fake.requests(), "the provider is not asked")

	// Shorter periods than the recorded one come from the provider.
	quarters, err := futures.OpenInterest(ctx, "BTCUSDT", "15m", 2)
	require.NoError(t, err)
	require.Len(t, quarters, 2)
	assert.Equal(t, fakeFuturesNewest, quarters[1].Time)
	assert.Equal(t, []string{"BTCUSDT"}, fake.askedSymbols())
	assert.True(t, futures.RecordsOpenInterest("BTCUSDT"))
	assert.False(t, futures.RecordsOpenInterest("ETHUSDT"))
}

func TestARecordedContractWithoutReadingsYetAsksTheProvider(t *testing.T) {
	fake := newFakeFutures(t, 100)
	futures := NewFutures(fake.server.URL, 2*time.Second)
	futures.NewOpenInterestRecorder(newMemoryInterest(), []string{"BTCUSDT"}, logging.New(&bytes.Buffer{}, slog.LevelDebug))

	points, err := futures.OpenInterest(context.Background(), "BTCUSDT", "4h", 4)

	require.NoError(t, err)
	assert.Len(t, points, 4)
	assert.Len(t, fake.requests(), 1)
}

func TestAFailingRecordingIsNotTakenForAnEmptyOne(t *testing.T) {
	fake := newFakeFutures(t, 100)
	futures := NewFutures(fake.server.URL, 2*time.Second)
	store := newMemoryInterest()
	store.err = errors.New("database unavailable")
	futures.NewOpenInterestRecorder(store, []string{"BTCUSDT"}, logging.New(&bytes.Buffer{}, slog.LevelDebug))

	_, err := futures.OpenInterest(context.Background(), "BTCUSDT", "1h", 4)

	require.ErrorIs(t, err, store.err)
	assert.Empty(t, fake.requests(), "no silent fallback to the provider's shorter history")
}

func TestWithoutARecorderNothingIsRecorded(t *testing.T) {
	var recorder *OpenInterestRecorder
	futures := NewFutures("http://127.0.0.1:1", time.Second)

	assert.False(t, recorder.Records("BTCUSDT"))
	assert.False(t, futures.RecordsOpenInterest("BTCUSDT"))
}
