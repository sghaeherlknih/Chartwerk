package market

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	symbol string // the one listed contract; empty: BTCUSDT
}

func (f *fakeFutures) listed() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.symbol == "" {
		return "BTCUSDT"
	}
	return f.symbol
}

// askedSymbols lists the contracts asked for, in order.
func (f *fakeFutures) askedSymbols() []string {
	var symbols []string
	for _, raw := range f.requests() {
		query, _ := url.ParseQuery(raw)
		symbols = append(symbols, query.Get("symbol"))
	}
	return symbols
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
		if r.URL.Path != "/futures/data/openInterestHist" || query.Get("symbol") != fake.listed() {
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

func TestAPairsOwnPerpetualIsPreferred(t *testing.T) {
	fake := newFakeFutures(t, 3)
	futures := NewFutures(fake.server.URL, 2*time.Second)
	pair := SymbolInfo{Symbol: "BTCUSDT", Base: "BTC", Quote: "USDT"}

	perpetual, points, err := futures.OpenInterestFor(context.Background(), pair, "15m", 3)

	require.NoError(t, err)
	assert.Equal(t, Perpetual{Symbol: "BTCUSDT", Units: 1, SameQuote: true}, perpetual)
	direct, err := futures.OpenInterest(context.Background(), "BTCUSDT", "15m", 3)
	require.NoError(t, err)
	assert.Equal(t, direct, points)
	assert.Equal(t, []string{"BTCUSDT"}, fake.askedSymbols())
}

func TestPairsInAnotherQuoteCurrencyUseTheUSDTPerpetual(t *testing.T) {
	fake := newFakeFutures(t, 3)
	futures := NewFutures(fake.server.URL, 2*time.Second)
	pair := SymbolInfo{Symbol: "BTCEUR", Base: "BTC", Quote: "EUR"}

	perpetual, points, err := futures.OpenInterestFor(context.Background(), pair, "15m", 3)

	require.NoError(t, err)
	assert.Equal(t, Perpetual{Symbol: "BTCUSDT", Units: 1}, perpetual)
	direct, err := futures.OpenInterest(context.Background(), "BTCUSDT", "15m", 3)
	require.NoError(t, err)
	require.Len(t, points, 3)
	for i, point := range points {
		// The same contracts; their value in USDT says nothing in EUR.
		assert.Equal(t, OpenInterestPoint{Time: direct[i].Time, OpenInterest: direct[i].OpenInterest}, point)
	}
	assert.NotZero(t, direct[0].Value, "the cached history keeps its value")
	assert.Equal(t, []string{"BTCEUR", "BTCUSDT"}, fake.askedSymbols())

	// The choice is remembered: the pair's own name is not asked again.
	_, _, err = futures.OpenInterestFor(context.Background(), pair, "1h", 3)
	require.NoError(t, err)
	assert.Equal(t, []string{"BTCEUR", "BTCUSDT", "BTCUSDT"}, fake.askedSymbols())
}

func TestContractsOfAThousandUnitsAreConverted(t *testing.T) {
	fake := newFakeFutures(t, 2)
	fake.symbol = "1000PEPEUSDT"
	futures := NewFutures(fake.server.URL, 2*time.Second)

	perpetual, points, err := futures.OpenInterestFor(context.Background(), SymbolInfo{Symbol: "PEPEEUR", Base: "PEPE", Quote: "EUR"}, "15m", 2)

	require.NoError(t, err)
	assert.Equal(t, Perpetual{Symbol: "1000PEPEUSDT", Units: 1000}, perpetual)
	direct, err := futures.OpenInterest(context.Background(), "1000PEPEUSDT", "15m", 2)
	require.NoError(t, err)
	require.Len(t, points, 2)
	assert.Equal(t, direct[1].OpenInterest*1000, points[1].OpenInterest)
	assert.Zero(t, points[1].Value)
	assert.Equal(t, []string{"PEPEEUR", "PEPEUSDT", "1000PEPEUSDT"}, fake.askedSymbols())

	// Quoted in USDT like the contract, the value stays.
	_, points, err = futures.OpenInterestFor(context.Background(), SymbolInfo{Symbol: "PEPEUSDT", Base: "PEPE", Quote: "USDT"}, "15m", 2)
	require.NoError(t, err)
	assert.Equal(t, direct[1].Value, points[1].Value)
}

func TestPairsWithoutAnyPerpetualAreRememberedToo(t *testing.T) {
	fake := newFakeFutures(t, 3)
	futures := NewFutures(fake.server.URL, 2*time.Second)
	pair := SymbolInfo{Symbol: "XMREUR", Base: "XMR", Quote: "EUR"}

	for range 2 {
		perpetual, points, err := futures.OpenInterestFor(context.Background(), pair, "15m", 3)
		require.NoError(t, err)
		assert.Equal(t, Perpetual{}, perpetual)
		assert.Empty(t, points)
		assert.NotNil(t, points)
	}

	assert.Equal(t, []string{"XMREUR", "XMRUSDT", "1000XMRUSDT"}, fake.askedSymbols())
}

func TestAnOutageIsNotTakenForAMissingPerpetual(t *testing.T) {
	fake := newFakeFutures(t, 3)
	fake.server.Close()
	futures := NewFutures(fake.server.URL, time.Second)

	_, _, err := futures.OpenInterestFor(context.Background(), SymbolInfo{Symbol: "BTCEUR", Base: "BTC", Quote: "EUR"}, "15m", 3)

	require.Error(t, err)
	_, remembered := futures.perpetuals.get("BTCEUR")
	assert.False(t, remembered)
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
