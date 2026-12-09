package market

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"time"
)

// Funding rates and the premium index of the perpetual that stands for a pair (Binance's USD-M
// futures, public market data, no key), for the derivatives indicators. Funding is paid between
// longs and shorts at every settlement (every eight hours for most contracts); the premium index
// is how far the contract trades above or below the index price, the base of the next funding
// rate. Both use the futures client and its circuit breaker.
const (
	// MaxFundingPoints bounds the settlements of one answer: three and a half years of
	// eight-hourly ones, enough for a page of daily bars.
	MaxFundingPoints = 4000
	// MaxPremiumBars bounds the bars of one answer, like a page of candles.
	MaxPremiumBars = MaxCandles

	fundingPageSize         = 1000
	premiumPageSize         = 1500
	derivativesTTL          = time.Minute
	derivativesCacheEntries = 256
	// One page of 1000 settlements is about 100 KiB, one of 1500 premium bars about 200 KiB.
	maxFundingResponseBytes  = 1 << 20
	maxPremiumResponseBytes  = 1 << 20
	maxEstimateResponseBytes = 16 << 10
	// A funding rate beyond ±100 % of the position per settlement is no real answer.
	maxFundingRate = 1.0
)

// FundingPoint is one settled funding rate.
type FundingPoint struct {
	// Time of the settlement in Unix seconds.
	Time int64 `json:"time"`
	// Rate is the share of the position value longs paid shorts (negative: shorts paid longs).
	Rate float64 `json:"rate"`
}

// FundingEstimate is the rate the next settlement would apply if it happened now.
type FundingEstimate struct {
	Rate float64 `json:"rate"`
	// Time of the next settlement in Unix seconds.
	Time int64 `json:"time"`
}

// PremiumBar is one bar of the premium index: how far the contract traded above (positive) or
// below the index price, as a share of the index price.
type PremiumBar struct {
	Time  int64   `json:"time"`
	Open  float64 `json:"open"`
	High  float64 `json:"high"`
	Low   float64 `json:"low"`
	Close float64 `json:"close"`
}

// PerpetualFor returns the contract whose futures data stands for a spot pair (see
// OpenInterestFor); the zero value when there is none.
func (f *Futures) PerpetualFor(ctx context.Context, pair SymbolInfo) (Perpetual, error) {
	if known, ok := f.perpetuals.get(pair.Symbol); ok {
		return known, nil
	}
	perpetual, _, err := f.OpenInterestFor(ctx, pair, "1d", 1)
	return perpetual, err
}

// Funding returns the settlements of the contract named symbol from from on (zero: as many as
// allowed) up to to (zero: now), oldest first; at most the newest MaxFundingPoints of them.
func (f *Futures) Funding(ctx context.Context, symbol string, from, to time.Time) ([]FundingPoint, error) {
	if !ValidSymbolFormat(symbol) {
		return nil, fmt.Errorf("funding: invalid symbol %q", symbol)
	}
	key := symbol + "|" + strconv.FormatInt(unixOrZero(from), 10) + "|" + strconv.FormatInt(unixOrZero(to), 10)
	if cached, ok := f.funding.get(key); ok {
		return cached, nil
	}
	points := []FundingPoint{}
	end := millisOrZero(to)
	for len(points) < MaxFundingPoints {
		want := min(fundingPageSize, MaxFundingPoints-len(points))
		page, err := f.client.fundingRates(ctx, symbol, want, end)
		if err != nil {
			return nil, err
		}
		first := sort.Search(len(page), func(i int) bool { return page[i].Time >= unixOrZero(from) })
		points = append(page[first:], points...)
		if first > 0 || len(page) < want {
			break // reached from, or the start of the provider's history
		}
		end = page[0].Time*1000 - 1
	}
	f.funding.set(key, points)
	return points, nil
}

// FundingEstimate returns the rate the next settlement of the contract named symbol would apply
// now.
func (f *Futures) FundingEstimate(ctx context.Context, symbol string) (FundingEstimate, error) {
	if !ValidSymbolFormat(symbol) {
		return FundingEstimate{}, fmt.Errorf("funding estimate: invalid symbol %q", symbol)
	}
	if cached, ok := f.estimates.get(symbol); ok {
		return cached, nil
	}
	estimate, err := f.client.fundingEstimate(ctx, symbol)
	if err != nil {
		return FundingEstimate{}, err
	}
	f.estimates.set(symbol, estimate)
	return estimate, nil
}

// Premium returns the premium index of the contract named symbol in bars of interval from from on
// (zero: as many as allowed) up to to (zero: now), oldest first: at most the newest
// MaxPremiumBars, and for aggregated intervals as many as MaxBaseCandles base bars make up. The
// provider has no second bars.
func (f *Futures) Premium(ctx context.Context, symbol string, interval Interval, from, to time.Time) ([]PremiumBar, error) {
	if !ValidSymbolFormat(symbol) {
		return nil, fmt.Errorf("premium: invalid symbol %q", symbol)
	}
	if interval.Base == "1s" {
		return nil, ErrUnsupportedInterval
	}
	key := symbol + "|" + interval.Code + "|" + strconv.FormatInt(unixOrZero(from), 10) + "|" + strconv.FormatInt(unixOrZero(to), 10)
	if cached, ok := f.premiums.get(key); ok {
		return cached, nil
	}
	start := interval.BucketStart(unixOrZero(from))
	limit := min(MaxBaseCandles, interval.Factor*MaxPremiumBars)
	base := []Candle{}
	end := millisOrZero(to)
	for len(base) < limit {
		want := min(premiumPageSize, limit-len(base))
		page, err := f.client.premiumKlines(ctx, symbol, interval.Base, want, end)
		if err != nil {
			return nil, err
		}
		first := sort.Search(len(page), func(i int) bool { return page[i].Time >= start })
		base = append(page[first:], base...)
		if first > 0 || len(page) < want {
			break
		}
		end = page[0].Time*1000 - 1
	}
	if interval.Aggregated() {
		base = aggregateCandles(base, interval)
	}
	if len(base) > MaxPremiumBars {
		base = base[len(base)-MaxPremiumBars:]
	}
	bars := make([]PremiumBar, len(base))
	for i, bar := range base {
		bars[i] = PremiumBar{Time: bar.Time, Open: bar.Open, High: bar.High, Low: bar.Low, Close: bar.Close}
	}
	f.premiums.set(key, bars)
	return bars, nil
}

func unixOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func millisOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

type fundingRow struct {
	FundingTime int64  `json:"fundingTime"`
	FundingRate string `json:"fundingRate"`
}

// fundingRates returns up to limit settlements ending at endTime (Unix ms; zero: the latest),
// oldest first.
func (c *binanceClient) fundingRates(ctx context.Context, symbol string, limit int, endTime int64) ([]FundingPoint, error) {
	query := url.Values{"symbol": {symbol}, "limit": {strconv.Itoa(limit)}}
	if endTime > 0 {
		query.Set("endTime", strconv.FormatInt(endTime, 10))
	}
	var rows []fundingRow
	if err := c.get(ctx, "/fapi/v1/fundingRate", query, &rows, maxFundingResponseBytes); err != nil {
		return nil, err
	}
	points := make([]FundingPoint, 0, len(rows))
	for _, row := range rows {
		values, err := parseFloats(row.FundingRate)
		if err != nil || row.FundingTime <= 0 || math.Abs(values[0]) > maxFundingRate {
			return nil, fmt.Errorf("%w: funding entry", ErrInvalidResponse)
		}
		point := FundingPoint{Time: row.FundingTime / 1000, Rate: values[0]}
		if n := len(points); n > 0 && point.Time <= points[n-1].Time {
			return nil, fmt.Errorf("%w: funding out of order", ErrInvalidResponse)
		}
		points = append(points, point)
	}
	return points, nil
}

type premiumIndexRow struct {
	LastFundingRate string `json:"lastFundingRate"`
	NextFundingTime int64  `json:"nextFundingTime"`
}

// fundingEstimate reads the rate the next settlement would apply now.
func (c *binanceClient) fundingEstimate(ctx context.Context, symbol string) (FundingEstimate, error) {
	var row premiumIndexRow
	if err := c.get(ctx, "/fapi/v1/premiumIndex", url.Values{"symbol": {symbol}}, &row, maxEstimateResponseBytes); err != nil {
		return FundingEstimate{}, err
	}
	values, err := parseFloats(row.LastFundingRate)
	if err != nil || row.NextFundingTime <= 0 || math.Abs(values[0]) > maxFundingRate {
		return FundingEstimate{}, fmt.Errorf("%w: funding estimate", ErrInvalidResponse)
	}
	return FundingEstimate{Rate: values[0], Time: row.NextFundingTime / 1000}, nil
}

// premiumKlines returns up to limit bars of the premium index ending at endTime (Unix ms; zero:
// the latest), oldest first. Their volume fields are always zero.
func (c *binanceClient) premiumKlines(ctx context.Context, symbol, interval string, limit int, endTime int64) ([]Candle, error) {
	query := url.Values{"symbol": {symbol}, "interval": {interval}, "limit": {strconv.Itoa(limit)}}
	if endTime > 0 {
		query.Set("endTime", strconv.FormatInt(endTime, 10))
	}
	var rows [][]json.RawMessage
	if err := c.get(ctx, "/fapi/v1/premiumIndexKlines", query, &rows, maxPremiumResponseBytes); err != nil {
		return nil, err
	}
	bars := make([]Candle, 0, len(rows))
	for _, row := range rows {
		bar, err := parseKlineRow(row)
		if err != nil {
			return nil, err
		}
		if n := len(bars); n > 0 && bar.Time <= bars[n-1].Time {
			return nil, fmt.Errorf("%w: premium out of order", ErrInvalidResponse)
		}
		bars = append(bars, bar)
	}
	return bars, nil
}
