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
// The estimate itself runs in the browser; the backend reads and caches the history, and records
// it for the configured contracts (openinterest.go), because the provider keeps only a month.
const (
	// MaxOpenInterestPoints bounds one request: a month of hourly readings fits, and a year of
	// twelve-hourly ones.
	MaxOpenInterestPoints = 1000

	openInterestPageSize     = 500
	openInterestTTL          = time.Minute
	openInterestCacheEntries = 256
	// One page of 500 entries is about 85 KiB.
	maxOpenInterestResponseBytes = 1 << 20

	// perpetualQuote is the quote currency of the contracts that stand in for pairs without a
	// contract of their own.
	perpetualQuote = "USDT"
	// Which contract stands for a pair changes only when the provider lists or delists one.
	perpetualTTL          = time.Hour
	perpetualCacheEntries = 512
)

// openInterestPeriods are the periods the provider offers.
var openInterestPeriods = map[string]time.Duration{
	"5m": 5 * time.Minute, "15m": 15 * time.Minute, "30m": 30 * time.Minute,
	"1h": time.Hour, "2h": 2 * time.Hour, "4h": 4 * time.Hour, "6h": 6 * time.Hour, "12h": 12 * time.Hour,
	"1d": 24 * time.Hour,
}

// ValidOpenInterestPeriod reports whether period is one the provider offers.
func ValidOpenInterestPeriod(period string) bool {
	return openInterestPeriods[period] > 0
}

// OpenInterestPoint is the open interest at one moment.
type OpenInterestPoint struct {
	// Time in Unix seconds.
	Time int64 `json:"time"`
	// OpenInterest in units of the base asset (BTC for BTCUSDT).
	OpenInterest float64 `json:"openInterest"`
	// Value of the open interest in the quote currency; zero when the contract that stands for a
	// pair is quoted in another currency.
	Value float64 `json:"value"`
}

// Perpetual is the futures contract whose open interest stands for a spot pair. The zero value
// means there is none.
type Perpetual struct {
	// Symbol of the contract: the pair itself (BTCUSDT), for pairs without a contract of their own
	// the base asset's USDT contract (BTCUSDT for BTCEUR) or its contract of 1000 units
	// (1000PEPEUSDT for PEPEUSDT).
	Symbol string
	// Units of the base asset one contract stands for.
	Units float64
	// SameQuote reports whether the contract is quoted in the pair's quote currency.
	SameQuote bool
}

// perpetualsFor lists the contracts that can stand for a pair, the closest first.
func perpetualsFor(pair SymbolInfo) []Perpetual {
	usdt := pair.Quote == perpetualQuote
	candidates := []Perpetual{{Symbol: pair.Symbol, Units: 1, SameQuote: true}}
	if !usdt {
		candidates = append(candidates, Perpetual{Symbol: pair.Base + perpetualQuote, Units: 1})
	}
	return append(candidates, Perpetual{Symbol: "1000" + pair.Base + perpetualQuote, Units: 1000, SameQuote: usdt})
}

// convert expresses a contract's open interest in units of the pair's base asset.
func (p Perpetual) convert(points []OpenInterestPoint) []OpenInterestPoint {
	if p.Units == 1 && p.SameQuote {
		return points
	}
	converted := make([]OpenInterestPoint, len(points))
	for i, point := range points {
		converted[i] = OpenInterestPoint{Time: point.Time, OpenInterest: point.OpenInterest * p.Units}
		if p.SameQuote {
			converted[i].Value = point.Value
		}
	}
	return converted
}

// Futures reads the open interest of perpetual futures. It has its own circuit breaker, so an
// outage of the futures host leaves spot data alone.
type Futures struct {
	client *binanceClient
	cache  *ttlCache[[]OpenInterestPoint]
	// perpetuals remembers the contract that stands for a pair (the zero value: none).
	perpetuals *ttlCache[Perpetual]
	// recorder holds the recorded history of the configured contracts; nil without recording.
	recorder *OpenInterestRecorder
	// The data of the derivatives indicators (derivatives.go).
	funding   *ttlCache[[]FundingPoint]
	estimates *ttlCache[FundingEstimate]
	premiums  *ttlCache[[]PremiumBar]
	basis     *ttlCache[[]BasisPoint]
}

// NewFutures returns a reader of the futures market data at baseURL.
func NewFutures(baseURL string, timeout time.Duration) *Futures {
	return &Futures{
		client:     newBinanceClient(baseURL, timeout),
		cache:      newTTLCache[[]OpenInterestPoint](openInterestTTL, openInterestCacheEntries),
		perpetuals: newTTLCache[Perpetual](perpetualTTL, perpetualCacheEntries),
		funding:    newTTLCache[[]FundingPoint](derivativesTTL, derivativesCacheEntries),
		estimates:  newTTLCache[FundingEstimate](derivativesTTL, derivativesCacheEntries),
		premiums:   newTTLCache[[]PremiumBar](derivativesTTL, derivativesCacheEntries),
		basis:      newTTLCache[[]BasisPoint](derivativesTTL, derivativesCacheEntries),
	}
}

// OpenInterestFor returns the open interest that stands for a spot pair, in units of the pair's
// base asset, and the contract it comes from: the pair's own perpetual, else the base asset's
// USDT contract (most leveraged trading of BTC happens there, whatever the pair's quote currency).
// Without any contract both results are empty.
func (f *Futures) OpenInterestFor(ctx context.Context, pair SymbolInfo, period string, limit int) (Perpetual, []OpenInterestPoint, error) {
	candidates := perpetualsFor(pair)
	if known, ok := f.perpetuals.get(pair.Symbol); ok {
		if known.Symbol == "" {
			return Perpetual{}, []OpenInterestPoint{}, nil
		}
		candidates = []Perpetual{known}
	}
	for _, candidate := range candidates {
		if !ValidSymbolFormat(candidate.Symbol) {
			continue // a base asset too long for the name of the contract of 1000 units
		}
		points, err := f.OpenInterest(ctx, candidate.Symbol, period, limit)
		if err != nil {
			return Perpetual{}, nil, err
		}
		if len(points) > 0 {
			f.perpetuals.set(pair.Symbol, candidate)
			return candidate, candidate.convert(points), nil
		}
	}
	f.perpetuals.set(pair.Symbol, Perpetual{})
	return Perpetual{}, []OpenInterestPoint{}, nil
}

// RecordsOpenInterest reports whether the open interest of the contract named symbol is recorded,
// so its history reaches back further than the provider's month.
func (f *Futures) RecordsOpenInterest(symbol string) bool {
	return f.recorder.Records(symbol)
}

// OpenInterest returns up to limit points of the perpetual named symbol (BTCUSDT), oldest first:
// for hourly and longer periods of a recorded contract the recorded history, else the provider's
// month. The result is empty when the provider lists no perpetual of that name.
func (f *Futures) OpenInterest(ctx context.Context, symbol, period string, limit int) ([]OpenInterestPoint, error) {
	if !ValidSymbolFormat(symbol) || !ValidOpenInterestPeriod(period) || limit < 1 || limit > MaxOpenInterestPoints {
		return nil, fmt.Errorf("open interest: invalid request %q %q %d", symbol, period, limit)
	}
	if every := openInterestPeriods[period]; every >= time.Hour && f.recorder.Records(symbol) {
		recorded, err := f.recorder.store.OpenInterestReadings(ctx, symbol, every, limit)
		if err != nil {
			return nil, err
		}
		if len(recorded) > 0 {
			return recorded, nil
		}
		// Nothing is recorded yet (the first minute after the contract was configured).
	}
	key := symbol + "|" + period + "|" + strconv.Itoa(limit)
	if cached, ok := f.cache.get(key); ok {
		return cached, nil
	}
	points, err := f.fetchOpenInterest(ctx, symbol, period, limit)
	if err != nil {
		return nil, err
	}
	f.cache.set(key, points)
	return points, nil
}

// fetchOpenInterest reads up to limit points from the provider, page by page, oldest first.
func (f *Futures) fetchOpenInterest(ctx context.Context, symbol, period string, limit int) ([]OpenInterestPoint, error) {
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
