package market

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The compact ticker form of four catalog symbols, one halted symbol and one unknown symbol.
const syntheticAllTickers = `[
 {"symbol":"BTCUSDT","lastPrice":"105","openPrice":"100","highPrice":"110","lowPrice":"90","volume":"10","quoteVolume":"1000000","count":5000},
 {"symbol":"ETHUSDT","lastPrice":"45","openPrice":"50","highPrice":"52","lowPrice":"40","volume":"100","quoteVolume":"500000","count":3000},
 {"symbol":"BTCEUR","lastPrice":"98","openPrice":"98","highPrice":"98","lowPrice":"98","volume":"1","quoteVolume":"98","count":1},
 {"symbol":"ETHBTC","lastPrice":"0.03","openPrice":"0.02","highPrice":"0.03","lowPrice":"0.02","volume":"5","quoteVolume":"0.15","count":20},
 {"symbol":"OLDCOIN","lastPrice":"1","openPrice":"1","highPrice":"1","lowPrice":"1","volume":"0","quoteVolume":"0","count":0},
 {"symbol":"NEWCOIN","lastPrice":"1","openPrice":"1","highPrice":"1","lowPrice":"1","volume":"0","quoteVolume":"0","count":0}
]`

type screenerProvider struct {
	server *httptest.Server
	calls  atomic.Int32
	fail   atomic.Bool
	query  atomic.Value
}

func newScreenerService(t *testing.T) (*Service, *screenerProvider, *time.Time) {
	t.Helper()
	provider := &screenerProvider{}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v3/exchangeInfo", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(syntheticExchangeInfo))
	})
	mux.HandleFunc("/api/v3/ticker/24hr", func(w http.ResponseWriter, r *http.Request) {
		provider.calls.Add(1)
		provider.query.Store(r.URL.RawQuery)
		if provider.fail.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(syntheticAllTickers))
	})
	provider.server = httptest.NewServer(mux)
	t.Cleanup(provider.server.Close)
	service, _ := newTestService(t, &fakeProvider{server: provider.server})
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return now }
	return service, provider, &now
}

func symbolsOf(rows []ScreenerRow) []string {
	symbols := make([]string, 0, len(rows))
	for _, row := range rows {
		symbols = append(symbols, row.Symbol)
	}
	return symbols
}

func TestScreenerJoinsTheCatalogAndDerivesValues(t *testing.T) {
	service, provider, _ := newScreenerService(t)

	result, err := service.Screener(context.Background(), ScreenerQuery{Sort: ScreenerSortSymbol, Limit: 50})

	require.NoError(t, err)
	assert.Equal(t, "type=MINI", provider.query.Load(), "one compact request for all symbols")
	assert.Equal(t, []string{"BTCEUR", "BTCUSDT", "ETHBTC", "ETHUSDT"}, symbolsOf(result.Items), "halted and unknown symbols are left out")
	assert.Equal(t, 4, result.Total)
	assert.Equal(t, []string{"USDT", "BTC", "EUR"}, result.Quotes, "most symbols first, then by name")
	assert.False(t, result.Stale)

	btc := result.Items[1]
	assert.Equal(t, ScreenerRow{
		Symbol: "BTCUSDT", Base: "BTC", Quote: "USDT", PricePrecision: 2, LastPrice: 105, ChangePercent: 5,
		HighPrice: 110, LowPrice: 90, QuoteVolume: 1_000_000, Trades: 5000,
		RangePercent: 20.0 / 90 * 100, RangePosition: 75,
	}, btc)
	flat := result.Items[0]
	assert.Zero(t, flat.RangePercent, "no span without movement")
	assert.Equal(t, 50.0, flat.RangePosition, "a flat day sits in the middle")
}

func TestScreenerFiltersSortsAndPages(t *testing.T) {
	service, _, _ := newScreenerService(t)
	ctx := context.Background()
	minus := -20.0
	zero := 0.0

	byVolume, err := service.Screener(ctx, ScreenerQuery{Sort: ScreenerSortQuoteVolume, Descending: true, Limit: 2})
	require.NoError(t, err)
	assert.Equal(t, []string{"BTCUSDT", "ETHUSDT"}, symbolsOf(byVolume.Items))
	assert.Equal(t, 4, byVolume.Total, "the total counts every match, not just the page")

	nextPage, err := service.Screener(ctx, ScreenerQuery{Sort: ScreenerSortQuoteVolume, Descending: true, Limit: 2, Offset: 2})
	require.NoError(t, err)
	assert.Equal(t, []string{"BTCEUR", "ETHBTC"}, symbolsOf(nextPage.Items))

	usdt, err := service.Screener(ctx, ScreenerQuery{Quote: "USDT", Sort: ScreenerSortChange, Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, []string{"ETHUSDT", "BTCUSDT"}, symbolsOf(usdt.Items), "losers first in ascending order")

	gainers, err := service.Screener(ctx, ScreenerQuery{MinChange: &zero, MinQuoteVolume: 100, Sort: ScreenerSortChange, Descending: true, Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, []string{"BTCUSDT"}, symbolsOf(gainers.Items), "BTCEUR is too thin, ETHUSDT fell")

	losers, err := service.Screener(ctx, ScreenerQuery{MinChange: &minus, MaxChange: &zero, Search: "ETH", Sort: ScreenerSortSymbol, Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, []string{"ETHUSDT"}, symbolsOf(losers.Items))

	ties, err := service.Screener(ctx, ScreenerQuery{Sort: ScreenerSortSymbol, Descending: true, Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, []string{"ETHUSDT", "ETHBTC", "BTCUSDT", "BTCEUR"}, symbolsOf(ties.Items))

	beyond, err := service.Screener(ctx, ScreenerQuery{Limit: 10, Offset: 100})
	require.NoError(t, err)
	assert.Empty(t, beyond.Items)
	assert.NotNil(t, beyond.Items, "an empty page is an empty list")
}

func TestScreenerSharesOneSnapshotAndKeepsItWhenARefreshFails(t *testing.T) {
	service, provider, now := newScreenerService(t)
	ctx := context.Background()

	_, err := service.Screener(ctx, ScreenerQuery{Limit: 10})
	require.NoError(t, err)
	_, err = service.Screener(ctx, ScreenerQuery{Quote: "BTC", Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, int32(1), provider.calls.Load(), "requests within the lifetime share the snapshot")

	*now = now.Add(screenerTTL)
	provider.fail.Store(true)
	result, err := service.Screener(ctx, ScreenerQuery{Limit: 10})
	require.NoError(t, err)
	assert.True(t, result.Stale)
	assert.Len(t, result.Items, 4)
	assert.Equal(t, int32(2), provider.calls.Load())
}

func TestScreenerFailsWithoutAnySnapshot(t *testing.T) {
	service, provider, _ := newScreenerService(t)
	provider.fail.Store(true)

	_, err := service.Screener(context.Background(), ScreenerQuery{Limit: 10})

	assert.ErrorIs(t, err, ErrUnavailable)
}
