package market

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/logging"
	"backend/internal/testsupport/fakemarket"
)

// fakeCoinbase reads both markets from the fake provider: one Binance bar at 1700000000 (close
// 105) and Coinbase's BTC-USD minutes around it.
func fakeCoinbase(t *testing.T) *CoinbasePremium {
	t.Helper()
	provider := fakemarket.New(t)
	spot := NewService(provider.REST.URL, 2*time.Second, logging.New(&bytes.Buffer{}, slog.LevelDebug))
	return NewCoinbasePremium(spot, provider.REST.URL, 2*time.Second)
}

func TestCoinbaseCandlesAreTheLargestThatBuildABar(t *testing.T) {
	for code, want := range map[string]int64{"1m": 60, "3m": 60, "45m": 900, "2h": 3600, "8h": 3600, "12h": 21600, "1d": 86400, "3d": 86400, "1w": 86400, "1M": 86400} {
		granularity, ok := coinbaseGranularity(mustInterval(t, code))

		require.True(t, ok, code)
		assert.Equal(t, want, granularity, code)
	}
	_, ok := coinbaseGranularity(mustInterval(t, "30s"))
	assert.False(t, ok, "Coinbase has no candles below a minute")
}

func TestBothClosesOfABar(t *testing.T) {
	coinbase := fakeCoinbase(t)

	premium, err := coinbase.Points(context.Background(), "BTC", mustInterval(t, "1m"), time.Time{}, time.Time{})

	require.NoError(t, err)
	assert.Equal(t, "BTC-USD", premium.Product)
	assert.Equal(t, "BTCUSDT", premium.Binance)
	// The fake bar opens 20 seconds into a minute; Coinbase's candle of that minute closes at 104.9.
	assert.Equal(t, []SpotPremiumPoint{{Time: 1700000000, Coinbase: 104.9, Binance: 105}}, premium.Points)
}

func TestBarsOfOtherLengthsTakeTheCloseOfTheirLastCandle(t *testing.T) {
	coinbase := fakeCoinbase(t)

	premium, err := coinbase.Points(context.Background(), "BTC", mustInterval(t, "4m"), time.Time{}, time.Time{})

	// The four-minute bar from 1699999920 holds all three candles; the newest closes at 105.21.
	require.NoError(t, err)
	assert.Equal(t, []SpotPremiumPoint{{Time: 1699999920, Coinbase: 105.21, Binance: 105}}, premium.Points)
}

func TestAssetsWithoutBothMarketsHaveNoPremium(t *testing.T) {
	coinbase := fakeCoinbase(t)
	ctx := context.Background()

	notOnCoinbase, err := coinbase.Points(ctx, "ETH", mustInterval(t, "1m"), time.Time{}, time.Time{})
	require.NoError(t, err)
	notOnBinance, err := coinbase.Points(ctx, "XYZ", mustInterval(t, "1m"), time.Time{}, time.Time{})
	require.NoError(t, err)

	assert.Equal(t, SpotPremium{Points: []SpotPremiumPoint{}}, notOnCoinbase)
	assert.Equal(t, SpotPremium{Points: []SpotPremiumPoint{}}, notOnBinance)
}

// pagedCoinbase serves synthetic one-minute candles for any range (close: the minute's index within
// the hour plus one) and counts the requests; its clock starts at now.
func pagedCoinbase(t *testing.T, now int64) (*CoinbasePremium, *atomic.Int64, *int64) {
	t.Helper()
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		start, _ := strconv.ParseInt(r.URL.Query().Get("start"), 10, 64)
		end, _ := strconv.ParseInt(r.URL.Query().Get("end"), 10, 64)
		rows := [][]float64{}
		for at := end - end%60; at >= start; at -= 60 {
			rows = append(rows, []float64{float64(at), 1, 3, 2, float64(at%3600/60 + 1), 1})
		}
		_ = json.NewEncoder(w).Encode(rows)
	}))
	t.Cleanup(server.Close)
	clock := now
	coinbase := NewCoinbasePremium(nil, server.URL, 2*time.Second)
	coinbase.now = func() time.Time { return time.Unix(clock, 0) }
	coinbase.openPages.now, coinbase.closedPages.now = coinbase.now, coinbase.now
	return coinbase, &requests, &clock
}

func TestCoinbaseCandlesAreReadInSharedPagesAndClosedPagesAreKept(t *testing.T) {
	// Pages of 300 minutes start at multiples of 18000 s; 1800000000 is one.
	now := int64(1_800_012_000)
	coinbase, requests, clock := pagedCoinbase(t, now)
	minutes := mustInterval(t, "1m")
	ctx := context.Background()

	closes, listed, err := coinbase.closes(ctx, "BTC-USD", minutes, 60, now-3600, now)
	require.NoError(t, err)
	require.True(t, listed)
	assert.Equal(t, int64(1), requests.Load(), "the last hour lies in the newest page")
	assert.Equal(t, float64(now%3600/60+1), closes[now])

	// Ten hours back: two older pages, both closed; the newest page comes from the cache.
	_, _, err = coinbase.closes(ctx, "BTC-USD", minutes, 60, now-36000, now)
	require.NoError(t, err)
	assert.Equal(t, int64(3), requests.Load())

	// Two minutes later only the newest page is read again.
	*clock = now + 120
	_, _, err = coinbase.closes(ctx, "BTC-USD", minutes, 60, now-36000, now+120)
	require.NoError(t, err)
	assert.Equal(t, int64(4), requests.Load())
}

func TestTheCoinbasePremiumRejectsSecondBarsAndOddAssets(t *testing.T) {
	coinbase := fakeCoinbase(t)
	ctx := context.Background()

	_, err := coinbase.Points(ctx, "BTC", mustInterval(t, "5s"), time.Time{}, time.Time{})
	assert.ErrorIs(t, err, ErrUnsupportedInterval)
	_, err = coinbase.Points(ctx, "../BTC", mustInterval(t, "1m"), time.Time{}, time.Time{})
	assert.Error(t, err, "the asset becomes part of the request path")
}
