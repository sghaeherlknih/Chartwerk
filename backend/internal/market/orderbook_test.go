package market

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/logging"
)

func TestOrderBooksAreSummedIntoBucketsAroundTheMidPrice(t *testing.T) {
	bids := []depthLevel{{100.00, 1}, {99.99, 2}, {99.50, 1}, {80, 5}}
	asks := []depthLevel{{100.02, 1}, {100.04, 1}, {130, 1}}

	snapshot, ok := bucketBook(bids, asks)

	require.True(t, ok)
	assert.InDelta(t, 0.05, snapshot.Step, 1e-12, "about 0.05 % of the mid price 100.01")
	assert.Equal(t, int64(1990), snapshot.BidsFrom)
	require.Len(t, snapshot.Bids, 11, "from 99.50 up to 100.00; 80 lies more than 10 % below")
	assert.InDelta(t, 99.5, snapshot.Bids[0], 1e-3)
	assert.InDelta(t, 199.98, snapshot.Bids[9], 1e-3)
	assert.InDelta(t, 100, snapshot.Bids[10], 1e-3)
	assert.Zero(t, snapshot.Bids[5])
	assert.Equal(t, int64(2000), snapshot.AsksFrom)
	require.Len(t, snapshot.Asks, 1, "130 lies more than 10 % above")
	assert.InDelta(t, 200.06, snapshot.Asks[0], 1e-3)
}

func TestBooksWithoutBothSidesAreNotRecorded(t *testing.T) {
	_, ok := bucketBook(nil, []depthLevel{{1, 1}})
	assert.False(t, ok)
}

func TestBucketHeightsAreRoundPrices(t *testing.T) {
	for value, want := range map[float64]float64{26.9: 25, 0.9: 1, 0.04: 0.05, 3: 2.5, 7.6: 10, 0.000123: 0.0001} {
		assert.InDelta(t, want, niceStep(value), want*1e-9, "%v", value)
	}
}

// memoryBooks keeps saved books in memory.
type memoryBooks struct {
	mu      sync.Mutex
	saved   []OrderBookSnapshot
	deleted []time.Time
}

func (m *memoryBooks) SaveOrderBook(_ context.Context, snapshot OrderBookSnapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.saved = append(m.saved, snapshot)
	return nil
}

func (m *memoryBooks) DeleteOrderBooksBefore(_ context.Context, before time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleted = append(m.deleted, before)
	return 0, nil
}

func TestTheRecorderStoresEachBookAndReportsOutagesOnce(t *testing.T) {
	var failing atomic.Bool
	var asked atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		assert.Equal(t, "/api/v3/depth", r.URL.Path)
		assert.Equal(t, "5000", r.URL.Query().Get("limit"))
		if failing.Load() {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"bids":[["104.90","2"]],"asks":[["105.10","1"]]}`))
	}))
	t.Cleanup(provider.Close)
	logs := &bytes.Buffer{}
	logger := logging.New(logs, slog.LevelDebug)
	service := NewService(provider.URL, 2*time.Second, logger)
	books := &memoryBooks{}
	recorder := service.NewOrderBookRecorder(books, []string{"BTCUSDT", "ETHUSDT"}, logger)
	now := time.Date(2026, 12, 3, 10, 0, 42, 0, time.UTC)
	recorder.now = func() time.Time { return now }
	ctx := context.Background()

	recorder.recordAll(ctx)
	failing.Store(true)
	recorder.recordAll(ctx)
	recorder.recordAll(ctx)
	failing.Store(false)
	recorder.recordAll(ctx)

	assert.EqualValues(t, 8, asked.Load())
	require.Len(t, books.saved, 4)
	assert.Equal(t, "BTCUSDT", books.saved[0].Symbol)
	assert.Equal(t, "ETHUSDT", books.saved[1].Symbol)
	assert.Equal(t, time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC), books.saved[0].Time, "stored per minute")
	assert.Equal(t, 2, strings.Count(logs.String(), eventOrderBookFailed), "once per pair, not every minute")
	assert.Equal(t, 2, strings.Count(logs.String(), eventOrderBookRecovered))
	assert.True(t, recorder.Records("BTCUSDT"))
	assert.False(t, recorder.Records("SOLUSDT"))
	assert.Equal(t, []string{"BTCUSDT", "ETHUSDT"}, recorder.Symbols())
}

func TestTheRecorderDeletesBooksPastTheRetention(t *testing.T) {
	books := &memoryBooks{}
	recorder := NewService("http://127.0.0.1:1", time.Second, logging.New(&bytes.Buffer{}, slog.LevelDebug)).
		NewOrderBookRecorder(books, []string{"BTCUSDT"}, logging.New(&bytes.Buffer{}, slog.LevelDebug))
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	recorder.now = func() time.Time { return now }

	recorder.cleanup(context.Background())

	assert.Equal(t, []time.Time{now.Add(-7 * 24 * time.Hour)}, books.deleted)
}

func TestNoRecorderRecordsNothing(t *testing.T) {
	var recorder *OrderBookRecorder

	assert.False(t, recorder.Records("BTCUSDT"))
	assert.Empty(t, recorder.Symbols())
}
