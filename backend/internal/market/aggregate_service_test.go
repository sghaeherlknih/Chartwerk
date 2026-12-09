package market

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/logging"
)

// generatedProvider serves synthetic bars of any native interval between first and last (open
// times in Unix seconds), answering limit and endTime like the provider does.
type generatedProvider struct {
	server     *httptest.Server
	first      int64
	last       int64
	klineCalls atomic.Int32
}

func newGeneratedProvider(t *testing.T, first, last int64) *generatedProvider {
	t.Helper()
	provider := &generatedProvider{first: first, last: last}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v3/exchangeInfo", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(syntheticExchangeInfo))
	})
	mux.HandleFunc("/api/v3/klines", provider.klines)
	provider.server = httptest.NewServer(mux)
	t.Cleanup(provider.server.Close)
	return provider
}

func (p *generatedProvider) klines(w http.ResponseWriter, r *http.Request) {
	p.klineCalls.Add(1)
	query := r.URL.Query()
	step := int64(intervals[query.Get("interval")] / time.Second)
	limit, _ := strconv.Atoi(query.Get("limit"))
	end := p.last
	if raw := query.Get("endTime"); raw != "" {
		millis, _ := strconv.ParseInt(raw, 10, 64)
		end = min(p.last, millis/1000)
	}
	// The latest bar opening at or before end, aligned to the interval.
	latest := p.first + (end-p.first)/step*step
	var rows []string
	for open := max(p.first, latest-int64(limit-1)*step); open <= latest && end >= p.first; open += step {
		k := float64((open - p.first) / step)
		rows = append(rows, fmt.Sprintf(`[%d,"%g","%g","%g","%g","1",%d,"0",1,"0","0","0"]`,
			open*1000, 100+k, 100.5+k, 99.5+k, 100.25+k, (open+step)*1000-1))
	}
	_, _ = w.Write([]byte("[" + strings.Join(rows, ",") + "]"))
}

func generatedService(t *testing.T, provider *generatedProvider) *Service {
	t.Helper()
	return NewService(provider.server.URL, 2*time.Second, logging.New(&bytes.Buffer{}, slog.LevelDebug))
}

// Ten-minute bars from five-minute bars; data starts long before and ends with a forming bar
// that is the first half of a ten-minute bar.
func TestAggregatedCandlesDropTheCutOffOldestBar(t *testing.T) {
	last := unix(2026, 12, 1, 14, 0, 0)
	provider := newGeneratedProvider(t, unix(2026, 11, 1, 0, 0, 0), last)

	page, err := generatedService(t, provider).Candles(context.Background(), "BTCUSDT", "10m", 3, time.Time{})

	require.NoError(t, err)
	require.Len(t, page.Candles, 3)
	assert.True(t, page.HasMore)
	for _, candle := range page.Candles[:2] {
		assert.Zero(t, candle.Time%600, "aligned to ten minutes")
		assert.Equal(t, 2.0, candle.Volume, "two complete five-minute bars")
	}
	assert.Equal(t, last, page.Candles[2].Time)
	assert.Equal(t, 1.0, page.Candles[2].Volume, "the forming bar has one base bar so far")
	assert.EqualValues(t, 1, provider.klineCalls.Load())
}

func TestAggregatedCandlesReadSeveralProviderPages(t *testing.T) {
	provider := newGeneratedProvider(t, unix(2026, 11, 30, 0, 0, 0), unix(2026, 12, 1, 14, 0, 0))

	page, err := generatedService(t, provider).Candles(context.Background(), "BTCUSDT", "30s", MaxCandles, time.Time{})

	require.NoError(t, err)
	assert.EqualValues(t, MaxBaseCandles/MaxCandles, provider.klineCalls.Load(), "bounded by MaxBaseCandles")
	// 5000 one-second bars from 12:36:41: the cut-off 12:36:30 bar is dropped, leaving 166
	// complete bars and the forming one at 14:00:00.
	assert.Len(t, page.Candles, 167)
	assert.True(t, page.HasMore)
	for i, candle := range page.Candles {
		assert.Zero(t, candle.Time%30)
		if i > 0 {
			assert.Equal(t, int64(30), candle.Time-page.Candles[i-1].Time, "pages join without gaps or overlaps")
		}
		if i < len(page.Candles)-1 {
			assert.Equal(t, 30.0, candle.Volume)
		}
	}
}

func TestAggregatedCandlesKeepThePartialFirstBarAtTheStartOfData(t *testing.T) {
	first := unix(2026, 12, 1, 12, 5, 0) // mid-way through a ten-minute bar
	provider := newGeneratedProvider(t, first, unix(2026, 12, 1, 12, 35, 0))

	page, err := generatedService(t, provider).Candles(context.Background(), "BTCUSDT", "10m", 10, time.Time{})

	require.NoError(t, err)
	assert.False(t, page.HasMore)
	require.Len(t, page.Candles, 4)
	assert.Equal(t, Candle{Time: unix(2026, 12, 1, 12, 0, 0), Open: 100, High: 100.5, Low: 99.5, Close: 100.25, Volume: 1, BuyVolume: ptr(0)}, page.Candles[0])
}

func TestAggregatedCandlesPageBackwardsFromTheEndTime(t *testing.T) {
	provider := newGeneratedProvider(t, unix(2026, 11, 1, 0, 0, 0), unix(2026, 12, 1, 14, 0, 0))
	// As the chart pages: just before the open of its oldest bar (09:45 is a 45-minute boundary).
	end := time.Unix(unix(2026, 12, 1, 9, 45, 0), 0).Add(-time.Millisecond)

	page, err := generatedService(t, provider).Candles(context.Background(), "BTCUSDT", "45m", 5, end)

	require.NoError(t, err)
	require.Len(t, page.Candles, 5)
	assert.Equal(t, unix(2026, 12, 1, 9, 0, 0), page.Candles[4].Time, "the last bar ends before the end time")
	for _, candle := range page.Candles {
		assert.Equal(t, 3.0, candle.Volume, "only complete bars")
	}
}

func TestCurrentBarsReturnsTheBaseBarsOfTheFormingBar(t *testing.T) {
	provider := newGeneratedProvider(t, unix(2026, 11, 1, 0, 0, 0), unix(2026, 12, 1, 14, 35, 0))
	service := generatedService(t, provider)
	interval := mustInterval(t, "45m") // the forming bar opened at 14:15; 14:00 belongs to the one before

	bars, err := service.CurrentBars(context.Background(), "BTCUSDT", interval)

	require.NoError(t, err)
	require.Len(t, bars, 2)
	assert.Equal(t, unix(2026, 12, 1, 14, 15, 0), bars[0].Time)
	assert.Equal(t, unix(2026, 12, 1, 14, 30, 0), bars[1].Time)
}
