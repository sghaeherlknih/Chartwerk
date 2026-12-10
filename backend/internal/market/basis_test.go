package market

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// basisProvider answers hourly readings of a quarterly contract between startTime and endTime, at
// most a page of 500, oldest first: the index is 100 and the contract 1 above it.
type basisProvider struct {
	server   *httptest.Server
	requests atomic.Int64
	// body, when set, is the answer to every request.
	body atomic.Pointer[string]
	// gap, when set, is the time (Unix ms) of a reading without an annualised rate.
	gap atomic.Int64
}

func newBasisProvider(t *testing.T) *basisProvider {
	t.Helper()
	provider := &basisProvider{}
	provider.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		provider.requests.Add(1)
		query := r.URL.Query()
		if query.Get("pair") != "BTCUSDT" || query.Get("contractType") != "CURRENT_QUARTER" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if body := provider.body.Load(); body != nil {
			_, _ = w.Write([]byte(*body))
			return
		}
		start, _ := strconv.ParseInt(query.Get("startTime"), 10, 64)
		end, _ := strconv.ParseInt(query.Get("endTime"), 10, 64)
		if start >= end {
			w.WriteHeader(http.StatusBadRequest) // like the provider
			return
		}
		const hour = int64(time.Hour / time.Millisecond)
		var rows []string
		for at := (start + hour - 1) / hour * hour; at <= end && len(rows) < 500; at += hour {
			annualized := "0.1200"
			if at == provider.gap.Load() {
				annualized = ""
			}
			rows = append(rows, fmt.Sprintf(`{"indexPrice":"100","basisRate":"0.0100","futuresPrice":"101","annualizedBasisRate":"%s","basis":"1","timestamp":%d}`, annualized, at))
		}
		_, _ = w.Write([]byte("[" + strings.Join(rows, ",") + "]"))
	}))
	t.Cleanup(provider.server.Close)
	return provider
}

func TestTheBasisPeriodFitsTheBars(t *testing.T) {
	for code, want := range map[string]string{"1m": "5m", "5m": "5m", "45m": "30m", "1h": "1h", "3h": "2h", "1d": "1d", "1w": "1d"} {
		period, every := BasisPeriod(mustInterval(t, code))

		assert.Equal(t, want, period, code)
		assert.Equal(t, openInterestPeriods[want], every, code)
	}
}

func TestTheBasisIsReadInPagesFromTheStartAndCached(t *testing.T) {
	provider := newBasisProvider(t)
	futures := NewFutures(provider.server.URL, 2*time.Second)
	to := time.Unix(1700006400, 0)
	from := to.Add(-699 * time.Hour)

	points, err := futures.Basis(context.Background(), "BTCUSDT", "1h", from, to)
	require.NoError(t, err)
	again, err := futures.Basis(context.Background(), "BTCUSDT", "1h", from, to)
	require.NoError(t, err)

	require.Len(t, points, 700)
	assert.Equal(t, from.Unix(), points[0].Time)
	assert.Equal(t, to.Unix(), points[699].Time)
	assert.InDelta(t, 0.01, points[0].Rate, 1e-12, "the difference over the index price")
	assert.InDelta(t, 0.12, points[0].Annualized, 1e-12)
	assert.Equal(t, points, again)
	assert.EqualValues(t, 2, provider.requests.Load(), "two pages, and the second call from the cache")
}

func TestAGapInAFullPageDoesNotEndTheBasis(t *testing.T) {
	provider := newBasisProvider(t)
	futures := NewFutures(provider.server.URL, 2*time.Second)
	to := time.Unix(1700006400, 0)
	from := to.Add(-699 * time.Hour)
	provider.gap.Store(from.Add(10 * time.Hour).UnixMilli())

	points, err := futures.Basis(context.Background(), "BTCUSDT", "1h", from, to)

	// The first page holds 500 rows, one of them unusable: it is still a full page.
	require.NoError(t, err)
	require.Len(t, points, 699)
	assert.Equal(t, to.Unix(), points[len(points)-1].Time, "the readings after the gap's page are read too")
	assert.EqualValues(t, 2, provider.requests.Load())
}

func TestTheBasisReachesBackAThousandReadings(t *testing.T) {
	provider := newBasisProvider(t)
	futures := NewFutures(provider.server.URL, 2*time.Second)
	to := time.Unix(1700006400+10, 0) // ten seconds after a reading

	points, err := futures.Basis(context.Background(), "BTCUSDT", "1h", time.Time{}, to)

	// Two full pages; a third request would start after the end, which the provider rejects.
	require.NoError(t, err)
	require.Len(t, points, MaxBasisPoints)
	assert.Equal(t, int64(1700006400), points[len(points)-1].Time, "the newest ones")
	assert.EqualValues(t, 2, provider.requests.Load())
}

func TestBasisReadingsWithoutAnAnnualisedRateAreLeftOut(t *testing.T) {
	provider := newBasisProvider(t)
	body := `[{"indexPrice":"100","basis":"1","annualizedBasisRate":"","timestamp":1700000000000},
		{"indexPrice":"100","basis":"2","annualizedBasisRate":"0.2400","timestamp":1700003600000}]`
	provider.body.Store(&body)

	points, err := NewFutures(provider.server.URL, 2*time.Second).Basis(context.Background(), "BTCUSDT", "1h", time.Time{}, time.Time{})

	// The provider has such gaps now and then; they are no reason to show nothing.
	require.NoError(t, err)
	assert.Equal(t, []BasisPoint{{Time: 1700003600, Rate: 0.02, Annualized: 0.24}}, points)
}

func TestInvalidBasisAnswersAndRequestsAreRejected(t *testing.T) {
	provider := newBasisProvider(t)
	futures := NewFutures(provider.server.URL, 2*time.Second)
	ctx := context.Background()
	for name, body := range map[string]string{
		"no index price": `[{"indexPrice":"0","basis":"1","annualizedBasisRate":"0.1","timestamp":1700000000000}]`,
		"absurd rate":    `[{"indexPrice":"100","basis":"1","annualizedBasisRate":"25","timestamp":1700000000000}]`,
		"out of order": `[{"indexPrice":"100","basis":"1","annualizedBasisRate":"0.1","timestamp":1700003600000},
			{"indexPrice":"100","basis":"1","annualizedBasisRate":"0.1","timestamp":1700000000000}]`,
	} {
		provider.body.Store(&body)

		_, err := futures.Basis(ctx, "BTCUSDT", "1h", time.Unix(1, 0), time.Unix(int64(len(name)), 0))

		assert.ErrorIs(t, err, ErrInvalidResponse, name)
	}

	_, err := futures.Basis(ctx, "BTCUSDT", "7m", time.Time{}, time.Time{})
	assert.Error(t, err, "a period the provider does not offer")
	_, err = futures.Basis(ctx, "ETHUSDT", "1h", time.Time{}, time.Time{})
	assert.ErrorIs(t, err, ErrUnknownSymbol, "a pair without a quarterly contract")
}
