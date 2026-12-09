package market

import (
	"regexp"
	"slices"
	"strconv"
	"time"
)

// Custom intervals. The provider offers a fixed set of intervals (see `intervals`); any other
// count of seconds, minutes, hours, days, weeks or months is built from the largest native
// interval that divides it, with at most MaxAggregationFactor native bars per bar.
//
// Bars are aligned to the Unix epoch (UTC) like the provider's own intraday and daily bars, weeks
// start on Monday like the provider's weekly bars, and months group calendar months.

// Limits of aggregated intervals.
const (
	// MaxAggregationFactor bounds the native bars that make up one aggregated bar.
	MaxAggregationFactor = 60
	// MaxBaseCandles bounds the native bars read for one page of an aggregated interval
	// (five provider calls).
	MaxBaseCandles = 5 * MaxCandles

	daySeconds  = 24 * 60 * 60
	weekSeconds = 7 * daySeconds
	// The provider's weeks start on Monday; 1970-01-05 was the first Monday after the epoch.
	mondayOffset = 4 * daySeconds
)

var intervalPattern = regexp.MustCompile(`^([1-9][0-9]{0,2})([smhdwM])$`)

type unitSpec struct {
	seconds  int64 // length of one unit; 0 for months
	maxCount int
	bases    []string // native intervals usable as base, largest first
}

var unitSpecs = map[byte]unitSpec{
	's': {seconds: 1, maxCount: 59, bases: []string{"1s"}},
	'm': {seconds: 60, maxCount: 720, bases: []string{"30m", "15m", "5m", "3m", "1m"}},
	'h': {seconds: 3600, maxCount: 168, bases: []string{"12h", "8h", "6h", "4h", "2h", "1h"}},
	'd': {seconds: daySeconds, maxCount: 365, bases: []string{"1d"}},
	'w': {seconds: weekSeconds, maxCount: 52, bases: []string{"1w"}},
	'M': {seconds: 0, maxCount: 12, bases: []string{"1M"}},
}

// Interval is a validated candle interval. Native intervals have Factor 1 and Base == Code.
type Interval struct {
	Code   string
	Base   string
	Factor int
	unit   byte
	count  int
}

// ParseInterval validates an interval code such as "15m", "45m", "10s" or "2D"... in the
// provider's notation ("1M" is one month, "1m" one minute).
func ParseInterval(code string) (Interval, bool) {
	match := intervalPattern.FindStringSubmatch(code)
	if match == nil {
		return Interval{}, false
	}
	count, err := strconv.Atoi(match[1])
	if err != nil {
		return Interval{}, false
	}
	unit := match[2][0]
	if _, native := intervals[code]; native {
		return Interval{Code: code, Base: code, Factor: 1, unit: unit, count: count}, true
	}
	spec := unitSpecs[unit]
	if count > spec.maxCount {
		return Interval{}, false
	}
	for _, base := range spec.bases {
		baseCount, _ := strconv.Atoi(base[:len(base)-1])
		if count%baseCount != 0 {
			continue
		}
		factor := count / baseCount
		if factor > MaxAggregationFactor {
			return Interval{}, false
		}
		return Interval{Code: code, Base: base, Factor: factor, unit: unit, count: count}, true
	}
	return Interval{}, false
}

// Duration returns the length of one bar; a month counts as 30 days.
func (i Interval) Duration() time.Duration {
	if i.unit == 'M' {
		return time.Duration(i.count) * 30 * daySeconds * time.Second
	}
	return time.Duration(int64(i.count)*unitSpecs[i.unit].seconds) * time.Second
}

// Aggregated reports whether bars are built from a native base interval.
func (i Interval) Aggregated() bool {
	return i.Factor > 1
}

// BucketStart returns the open time (Unix seconds) of the bar that contains time t.
func (i Interval) BucketStart(t int64) int64 {
	switch i.unit {
	case 'M':
		moment := time.Unix(t, 0).UTC()
		index := moment.Year()*12 + int(moment.Month()) - 1
		index -= floorMod(index, i.count)
		return time.Date(index/12, time.Month(index%12+1), 1, 0, 0, 0, 0, time.UTC).Unix()
	case 'w':
		size := int64(i.count) * weekSeconds
		return floorDiv(t-mondayOffset, size)*size + mondayOffset
	default:
		size := int64(i.count) * unitSpecs[i.unit].seconds
		return floorDiv(t, size) * size
	}
}

// nextBaseStart returns the open time of the base bar after the one opening at t.
func (i Interval) nextBaseStart(t int64) int64 {
	if i.Base == "1M" {
		return time.Unix(t, 0).UTC().AddDate(0, 1, 0).Unix()
	}
	return t + int64(intervals[i.Base]/time.Second)
}

// aggregateCandles groups ascending base bars into bars of interval i.
func aggregateCandles(base []Candle, i Interval) []Candle {
	var result []Candle
	for _, bar := range base {
		start := i.BucketStart(bar.Time)
		if n := len(result); n > 0 && result[n-1].Time == start {
			merged := &result[n-1]
			merged.High = max(merged.High, bar.High)
			merged.Low = min(merged.Low, bar.Low)
			merged.Close = bar.Close
			merged.Volume += bar.Volume
			merged.BuyVolume = addBuyVolumes(merged.BuyVolume, bar.BuyVolume)
			continue
		}
		result = append(result, Candle{Time: start, Open: bar.Open, High: bar.High, Low: bar.Low, Close: bar.Close, Volume: bar.Volume, BuyVolume: bar.BuyVolume})
	}
	return result
}

// addBuyVolumes returns the sum of two taker buy volumes in a new value (the inputs may belong to
// cached bars); nil when either is unknown.
func addBuyVolumes(a, b *float64) *float64 {
	if a == nil || b == nil {
		return nil
	}
	sum := *a + *b
	return &sum
}

// Aggregator turns live updates of base bars into updates of the aggregated bar they belong to.
// It remembers the base bars of the current aggregated bar only (at most Factor of them).
type Aggregator struct {
	interval Interval
	bucket   int64
	started  bool
	bars     map[int64]Candle
	// reliable is false while earlier base bars of the current bar are unknown (no seed); such a
	// bar is not reported, so the chart keeps the complete bar it loaded.
	reliable bool
}

// NewAggregator starts from the base bars of the current aggregated bar. seeded=false means
// they could not be loaded; updates are then reported from the next aggregated bar on.
func NewAggregator(interval Interval, seed []Candle, seeded bool) *Aggregator {
	aggregator := &Aggregator{interval: interval, bars: make(map[int64]Candle), reliable: seeded}
	for _, bar := range seed {
		aggregator.add(bar)
	}
	return aggregator
}

// Update folds one base bar update into its aggregated bar. ok is false when nothing should be
// sent: the update belongs to an older bar, or the current bar is incomplete.
func (a *Aggregator) Update(update CandleUpdate) (CandleUpdate, bool) {
	if !a.add(update.Candle) {
		return CandleUpdate{}, false
	}
	if !a.reliable {
		return CandleUpdate{}, false
	}
	times := make([]int64, 0, len(a.bars))
	for t := range a.bars {
		times = append(times, t)
	}
	slices.Sort(times)
	base := make([]Candle, 0, len(times))
	for _, t := range times {
		base = append(base, a.bars[t])
	}
	bar := aggregateCandles(base, a.interval)[0]
	last := update.Candle.Time
	closed := update.Closed && a.interval.BucketStart(a.interval.nextBaseStart(last)) != a.bucket
	return CandleUpdate{Symbol: update.Symbol, Interval: a.interval.Code, Candle: bar, Closed: closed}, true
}

// add records a base bar; false means it belongs to an older aggregated bar.
func (a *Aggregator) add(bar Candle) bool {
	start := a.interval.BucketStart(bar.Time)
	switch {
	case a.started && start < a.bucket:
		return false
	case !a.started || start > a.bucket:
		if a.started {
			// A new bar is seen from its first base bar on, so it is complete.
			a.reliable = true
		}
		a.started = true
		a.bucket = start
		clear(a.bars)
	}
	a.bars[bar.Time] = bar
	return true
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

func floorMod(a, b int) int {
	return ((a % b) + b) % b
}
