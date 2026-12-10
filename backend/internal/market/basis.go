package market

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"time"
)

// The basis of the quarterly futures contract that stands for a pair (Binance's USD-M futures,
// public market data, no key): how far the contract that expires at the end of the current quarter
// trades above the index price, and that premium scaled to a year. Unlike a perpetual it has no
// funding, so its premium is what the market pays for leverage until the expiry.
const (
	// MaxBasisPoints bounds the readings of one answer.
	MaxBasisPoints = 1000

	basisPageSize         = 500
	basisContract         = "CURRENT_QUARTER"
	maxBasisResponseBytes = 1 << 20
	// An annualised basis beyond ±1000 % is no real answer.
	maxAnnualizedBasis = 10.0
)

// basisPeriods are the provider's periods, the longest first.
var basisPeriods = []string{"1d", "12h", "6h", "4h", "2h", "1h", "30m", "15m", "5m"}

// BasisPoint is the basis at one moment.
type BasisPoint struct {
	// Time in Unix seconds.
	Time int64 `json:"time"`
	// Rate is how far the contract trades above the index price, as a share of it.
	Rate float64 `json:"rate"`
	// Annualized is the rate scaled to a year by the time left until the contract expires.
	Annualized float64 `json:"annualized"`
}

// BasisPeriod returns the provider's period for bars of interval: the longest one that is not
// longer than a bar, and five minutes for shorter bars.
func BasisPeriod(interval Interval) (string, time.Duration) {
	for _, period := range basisPeriods {
		if every := openInterestPeriods[period]; every <= interval.Duration() {
			return period, every
		}
	}
	shortest := basisPeriods[len(basisPeriods)-1]
	return shortest, openInterestPeriods[shortest]
}

// Basis returns the basis of the quarterly contract of pair (BTCUSDT) in readings of period from
// from on up to to (zero: now), oldest first: at most the newest MaxBasisPoints. Pairs without a
// quarterly contract answer ErrUnknownSymbol.
func (f *Futures) Basis(ctx context.Context, pair, period string, from, to time.Time) ([]BasisPoint, error) {
	every := openInterestPeriods[period]
	if !ValidSymbolFormat(pair) || every == 0 {
		return nil, fmt.Errorf("basis: invalid request %q %q", pair, period)
	}
	key := pair + "|" + period + "|" + strconv.FormatInt(unixOrZero(from), 10) + "|" + strconv.FormatInt(unixOrZero(to), 10)
	if cached, ok := f.basis.get(key); ok {
		return cached, nil
	}
	end := to
	if end.IsZero() {
		end = time.Now()
	}
	start := from
	if earliest := end.Add(-MaxBasisPoints * every); start.Before(earliest) {
		start = earliest
	}
	points := []BasisPoint{}
	// The provider answers the oldest readings of a time range, a page at a time.
	for len(points) < MaxBasisPoints {
		page, last, err := f.client.basis(ctx, pair, period, start, end)
		if err != nil {
			return nil, err
		}
		points = append(points, page.points...)
		if !page.full {
			break
		}
		// A range that starts after its end is an error to the provider, which would read like a
		// pair without a quarterly contract.
		if start = last.Add(every); !start.Before(end) {
			break
		}
	}
	if len(points) > MaxBasisPoints {
		points = points[len(points)-MaxBasisPoints:]
	}
	f.basis.set(key, points)
	return points, nil
}

type basisRow struct {
	IndexPrice          string `json:"indexPrice"`
	Basis               string `json:"basis"`
	AnnualizedBasisRate string `json:"annualizedBasisRate"`
	Timestamp           int64  `json:"timestamp"`
}

// basisPage is one answer of the provider: its usable readings, and whether it was a full page
// (rows without an annualised rate count, though they are left out).
type basisPage struct {
	points []BasisPoint
	full   bool
}

// basis returns up to a page of readings between start and end, oldest first, and the time of the
// page's last row.
func (c *binanceClient) basis(ctx context.Context, pair, period string, start, end time.Time) (basisPage, time.Time, error) {
	query := url.Values{
		"pair": {pair}, "contractType": {basisContract}, "period": {period}, "limit": {strconv.Itoa(basisPageSize)},
		"startTime": {strconv.FormatInt(start.UnixMilli(), 10)}, "endTime": {strconv.FormatInt(end.UnixMilli(), 10)},
	}
	var rows []basisRow
	if err := c.get(ctx, "/futures/data/basis", query, &rows, maxBasisResponseBytes); err != nil {
		return basisPage{}, time.Time{}, err
	}
	points := make([]BasisPoint, 0, len(rows))
	var last time.Time
	for _, row := range rows {
		last = time.UnixMilli(row.Timestamp)
		if row.AnnualizedBasisRate == "" {
			continue // the provider leaves it out now and then (seen on single days)
		}
		// The provider rounds its own rate to four decimals; the difference and the index price
		// give it exactly.
		values, err := parseFloats(row.IndexPrice, row.Basis, row.AnnualizedBasisRate)
		if err != nil || row.Timestamp <= 0 || values[0] <= 0 || math.Abs(values[2]) > maxAnnualizedBasis {
			return basisPage{}, time.Time{}, fmt.Errorf("%w: basis entry", ErrInvalidResponse)
		}
		point := BasisPoint{Time: row.Timestamp / 1000, Rate: values[1] / values[0], Annualized: values[2]}
		if n := len(points); n > 0 && point.Time <= points[n-1].Time {
			return basisPage{}, time.Time{}, fmt.Errorf("%w: basis out of order", ErrInvalidResponse)
		}
		points = append(points, point)
	}
	return basisPage{points: points, full: len(rows) == basisPageSize}, last, nil
}
