package market

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeFutures serves the open interest history of BTCUSDT: points every 15 minutes, the newest at
// newest, answered like the provider (the latest `limit` points up to endTime, oldest first).
type fakeFutures struct {
	server *httptest.Server
	mu     sync.Mutex
	asked  []string
	body   string // when set, answered instead
}

const fakeFuturesNewest = int64(1_796_292_000) // 2026-12-03

func newFakeFutures(t *testing.T, points int) *fakeFutures {
	t.Helper()
	fake := &fakeFutures{}
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		fake.asked = append(fake.asked, r.URL.RawQuery)
		body := fake.body
		fake.mu.Unlock()
		if body != "" {
			_, _ = w.Write([]byte(body))
			return
		}
		query := r.URL.Query()
		if r.URL.Path != "/futures/data/openInterestHist" || query.Get("symbol") != "BTCUSDT" {
			_, _ = w.Write([]byte("[]"))
			return
		}
		limit, _ := strconv.Atoi(query.Get("limit"))
		newest := fakeFuturesNewest
		if end, err := strconv.ParseInt(query.Get("endTime"), 10, 64); err == nil {
			newest = min(newest, end/1000/900*900)
		}
		oldest := fakeFuturesNewest - int64(points-1)*900
		var rows []string
		for at := max(oldest, newest-int64(limit-1)*900); at <= newest; at += 900 {
			rows = append(rows, fmt.Sprintf(`{"symbol":"BTCUSDT","sumOpenInterest":"%d","sumOpenInterestValue":"%d","timestamp":%d}`, at%1000, at%1000*50000, at*1000))
		}
		_, _ = w.Write([]byte("[" + strings.Join(rows, ",") + "]"))
	}))
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *fakeFutures) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.asked...)
}

func TestOpenInterestIsReadInPagesOldestFirst(t *testing.T) {
	fake := newFakeFutures(t, 2000)
	futures := NewFutures(fake.server.URL, 2*time.Second)

	points, err := futures.OpenInterest(context.Background(), "BTCUSDT", "15m", 700)

	require.NoError(t, err)
	require.Len(t, points, 700)
	assert.Equal(t, fakeFuturesNewest, points[699].Time)
	assert.Equal(t, fakeFuturesNewest-699*900, points[0].Time)
	for i := 1; i < len(points); i++ {
		require.Equal(t, points[i-1].Time+900, points[i].Time, "no gap or overlap between the pages")
	}
	assert.Equal(t, float64(points[699].Time%1000), points[699].OpenInterest)
	asked := fake.requests()
	require.Len(t, asked, 2)
	assert.NotContains(t, asked[0], "endTime")
	assert.Contains(t, asked[1], "endTime="+strconv.FormatInt((fakeFuturesNewest-499*900)*1000-1, 10))
}

func TestOpenInterestStopsAtTheStartOfTheHistoryAndIsCached(t *testing.T) {
	fake := newFakeFutures(t, 600)
	futures := NewFutures(fake.server.URL, 2*time.Second)

	points, err := futures.OpenInterest(context.Background(), "BTCUSDT", "15m", 1000)
	require.NoError(t, err)
	again, err := futures.OpenInterest(context.Background(), "BTCUSDT", "15m", 1000)
	require.NoError(t, err)

	assert.Len(t, points, 600)
	assert.Equal(t, points, again)
	assert.Len(t, fake.requests(), 2, "the second read comes from the cache")
}

func TestPairsWithoutAPerpetualHaveNoOpenInterest(t *testing.T) {
	futures := NewFutures(newFakeFutures(t, 10).server.URL, 2*time.Second)

	points, err := futures.OpenInterest(context.Background(), "BTCEUR", "1h", 100)

	require.NoError(t, err)
	assert.Empty(t, points)
}

func TestMalformedOpenInterestIsRejected(t *testing.T) {
	for _, body := range []string{
		`[{"sumOpenInterest":"x","sumOpenInterestValue":"1","timestamp":1}]`,
		`[{"sumOpenInterest":"1","sumOpenInterestValue":"-1","timestamp":1}]`,
		`[{"sumOpenInterest":"1","sumOpenInterestValue":"1","timestamp":2000},{"sumOpenInterest":"1","sumOpenInterestValue":"1","timestamp":1000}]`,
	} {
		fake := newFakeFutures(t, 10)
		fake.body = body
		futures := NewFutures(fake.server.URL, 2*time.Second)

		_, err := futures.OpenInterest(context.Background(), "BTCUSDT", "1h", 10)

		require.ErrorIs(t, err, ErrInvalidResponse, body)
	}
}

func TestOpenInterestRequestsAreCheckedBeforeTheProviderIsAsked(t *testing.T) {
	fake := newFakeFutures(t, 10)
	futures := NewFutures(fake.server.URL, 2*time.Second)

	for _, request := range []struct {
		symbol, period string
		limit          int
	}{{"BTC/USDT", "1h", 10}, {"BTCUSDT", "7m", 10}, {"BTCUSDT", "1h", 0}, {"BTCUSDT", "1h", MaxOpenInterestPoints + 1}} {
		_, err := futures.OpenInterest(context.Background(), request.symbol, request.period, request.limit)
		require.Error(t, err)
	}
	assert.Empty(t, fake.requests())
}
