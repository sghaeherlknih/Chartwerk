package market

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// Open interest of Binance's USD-M perpetual futures (public market data, no key). The
// liquidation heatmap estimates from it where leveraged positions would be liquidated: how much
// the open interest grew, at which prices, and which of those levels the price has reached since.
// The estimate itself runs in the browser; the backend only reads and caches the history.
const (
	// MaxOpenInterestPoints bounds one request: 30 days of hourly points fit (the provider keeps
	// about 30 days).
	MaxOpenInterestPoints = 1000

	openInterestPageSize     = 500
	openInterestTTL          = time.Minute
	openInterestCacheEntries = 256
	// One page of 500 entries is about 85 KiB.
	maxOpenInterestResponseBytes = 1 << 20
)

// openInterestPeriods are the periods the provider offers.
var openInterestPeriods = map[string]bool{
	"5m": true, "15m": true, "30m": true, "1h": true, "2h": true, "4h": true, "6h": true, "12h": true, "1d": true,
}

// ValidOpenInterestPeriod reports whether period is one the provider offers.
func ValidOpenInterestPeriod(period string) bool {
	return openInterestPeriods[period]
}

// OpenInterestPoint is the open interest at one moment.
type OpenInterestPoint struct {
	// Time in Unix seconds.
	Time int64 `json:"time"`
	// OpenInterest in contracts of the base asset (BTC for BTCUSDT).
	OpenInterest float64 `json:"openInterest"`
	// Value of the open interest in the quote currency.
	Value float64 `json:"value"`
}

// Futures reads the open interest of perpetual futures. It has its own circuit breaker, so an
// outage of the futures host leaves spot data alone.
type Futures struct {
	client *binanceClient
	cache  *ttlCache[[]OpenInterestPoint]
}

// NewFutures returns a reader of the futures market data at baseURL.
func NewFutures(baseURL string, timeout time.Duration) *Futures {
	return &Futures{
		client: newBinanceClient(baseURL, timeout),
		cache:  newTTLCache[[]OpenInterestPoint](openInterestTTL, openInterestCacheEntries),
	}
}

// OpenInterest returns up to limit points of the perpetual named like the spot pair symbol
// (BTCUSDT), oldest first. The result is empty when the provider lists no perpetual of that name.
func (f *Futures) OpenInterest(ctx context.Context, symbol, period string, limit int) ([]OpenInterestPoint, error) {
	if !ValidSymbolFormat(symbol) || !ValidOpenInterestPeriod(period) || limit < 1 || limit > MaxOpenInterestPoints {
		return nil, fmt.Errorf("open interest: invalid request %q %q %d", symbol, period, limit)
	}
	key := symbol + "|" + period + "|" + strconv.Itoa(limit)
	if cached, ok := f.cache.get(key); ok {
		return cached, nil
	}
	points := []OpenInterestPoint{}
	var endTime int64
	for len(points) < limit {
		want := min(openInterestPageSize, limit-len(points))
		page, err := f.client.openInterest(ctx, symbol, period, want, endTime)
		if err != nil {
			return nil, err
		}
		points = append(page, points...)
		if len(page) < want {
			break // the start of the provider's history
		}
		endTime = page[0].Time*1000 - 1
	}
	f.cache.set(key, points)
	return points, nil
}

type openInterestRow struct {
	SumOpenInterest      string `json:"sumOpenInterest"`
	SumOpenInterestValue string `json:"sumOpenInterestValue"`
	Timestamp            int64  `json:"timestamp"`
}

// openInterest returns up to limit points ending at endTime (Unix ms; zero: the latest), oldest
// first.
func (c *binanceClient) openInterest(ctx context.Context, symbol, period string, limit int, endTime int64) ([]OpenInterestPoint, error) {
	query := url.Values{"symbol": {symbol}, "period": {period}, "limit": {strconv.Itoa(limit)}}
	if endTime > 0 {
		query.Set("endTime", strconv.FormatInt(endTime, 10))
	}
	var rows []openInterestRow
	if err := c.get(ctx, "/futures/data/openInterestHist", query, &rows, maxOpenInterestResponseBytes); err != nil {
		return nil, err
	}
	points := make([]OpenInterestPoint, 0, len(rows))
	for _, row := range rows {
		values, err := parseFloats(row.SumOpenInterest, row.SumOpenInterestValue)
		if err != nil || row.Timestamp <= 0 || values[0] < 0 || values[1] < 0 {
			return nil, fmt.Errorf("%w: open interest entry", ErrInvalidResponse)
		}
		point := OpenInterestPoint{Time: row.Timestamp / 1000, OpenInterest: values[0], Value: values[1]}
		if n := len(points); n > 0 && point.Time <= points[n-1].Time {
			return nil, fmt.Errorf("%w: open interest out of order", ErrInvalidResponse)
		}
		points = append(points, point)
	}
	return points, nil
}
