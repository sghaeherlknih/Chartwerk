package market

// Segment is the price path between two updates of a symbol: the price before and after, and
// the lowest and highest price reached in between (from the forming minute bar's low and high).
type Segment struct {
	Prev float64
	Last float64
	Low  float64
	High float64
}

// PriceTracker follows the forming one-minute bar of one symbol. Updates arrive every few
// seconds; the bar's high and low reveal spikes between them, so a level that was touched is not
// missed just because the price came back before the next update. Alerts and paper orders use it.
type PriceTracker struct {
	known  bool
	minute int64
	last   float64
	high   float64
	low    float64
}

// Advance folds in one update of the forming bar and returns the price path since the previous
// update. hasPrev is false for the first update (no previous price); current is false for a late
// update of an older bar, which is ignored.
func (p *PriceTracker) Advance(bar Candle) (segment Segment, hasPrev, current bool) {
	segment = Segment{Prev: bar.Close, Last: bar.Close, Low: bar.Close, High: bar.Close}
	switch {
	case !p.known:
		p.known = true
		p.minute, p.last, p.high, p.low = bar.Time, bar.Close, bar.High, bar.Low
		return segment, false, true
	case bar.Time < p.minute:
		return segment, false, false
	}
	segment.Prev = p.last
	segment.Low = min(p.last, bar.Close)
	segment.High = max(p.last, bar.Close)
	if bar.Time > p.minute {
		// A new bar: everything in its range happened after the previous update.
		segment.Low = min(segment.Low, bar.Low)
		segment.High = max(segment.High, bar.High)
	} else {
		// The same bar: only a new high or low happened since the previous update.
		if bar.High > p.high {
			segment.High = max(segment.High, bar.High)
		}
		if bar.Low < p.low {
			segment.Low = min(segment.Low, bar.Low)
		}
	}
	p.minute, p.last, p.high, p.low = bar.Time, bar.Close, bar.High, bar.Low
	return segment, true, true
}

// LastPrice returns the latest price seen, and false before the first update.
func (p *PriceTracker) LastPrice() (float64, bool) {
	return p.last, p.known
}
