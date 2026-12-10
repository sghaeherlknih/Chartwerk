package market

import (
	"sort"
	"time"
)

// The figures of an asset's perpetuals on all recorded venues that alerts can watch: the funding
// weighted by open interest, and how much the open interest changed over a window.

// DerivativesFigureWindows are the windows over which the open interest's change is figured.
var DerivativesFigureWindows = []time.Duration{time.Hour, 4 * time.Hour, 24 * time.Hour}

// DerivativesFiguresSpan is how far before the newest reading the readings for the figures reach:
// the longest window, plus the time a reading stands for later bars.
const DerivativesFiguresSpan = 24*time.Hour + DerivativesStale

// readingBars are the five-minute bars the readings are taken in.
var readingBars, _ = ParseInterval("5m")

// DerivativesFigures are the newest figures of a base asset's perpetuals on all recorded venues.
type DerivativesFigures struct {
	// Time is the time of the newest reading.
	Time time.Time
	// Funding in percent per eight hours, weighted by open interest; nil when no contract reports one.
	Funding *float64
	// OpenInterestChange holds per window how much the open interest changed, in percent, over the
	// venues that reported at both ends. A window that reaches back before the readings is missing.
	OpenInterestChange map[time.Duration]float64
}

// FiguresFromReadings figures the newest state of one asset from its readings (oldest first, at
// least DerivativesFiguresSpan of them); false when there are none. A venue that joins or drops out
// within a window does not count as a change, like in the open interest change indicator.
func FiguresFromReadings(readings []VenueReading) (DerivativesFigures, bool) {
	bars := SummarizeDerivatives(readings, readingBars)
	if len(bars) == 0 {
		return DerivativesFigures{}, false
	}
	newest := bars[len(bars)-1]
	figures := DerivativesFigures{Time: time.Unix(newest.Time, 0).UTC(), OpenInterestChange: map[time.Duration]float64{}}
	if newest.Funding != nil {
		percent := *newest.Funding * 100
		figures.Funding = &percent
	}
	for _, window := range DerivativesFigureWindows {
		then, ok := barAtOrBefore(bars, newest.Time-int64(window/time.Second))
		if !ok {
			continue
		}
		var before, after float64
		for venue, value := range then.Venues {
			if now, reported := newest.Venues[venue]; reported {
				before += value
				after += now
			}
		}
		if before > 0 {
			figures.OpenInterestChange[window] = (after - before) / before * 100
		}
	}
	return figures, true
}

// barAtOrBefore returns the last bar that starts at or before t (Unix seconds) and is not older
// than DerivativesStale.
func barAtOrBefore(bars []DerivativesBar, t int64) (DerivativesBar, bool) {
	i := sort.Search(len(bars), func(i int) bool { return bars[i].Time > t })
	if i == 0 || bars[i-1].Time < t-int64(DerivativesStale/time.Second) {
		return DerivativesBar{}, false
	}
	return bars[i-1], true
}
