package market

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"backend/internal/logging"
)

// Recording of the open interest and funding of the configured base assets on all venues
// (venues.go), and the bars the derivatives indicators draw from it. Only some venues keep a
// history, so the sum of all venues is complete from the installation on; before that it holds the
// venues that delivered their month of history.
const (
	// DerivativesInterval is how often every venue's current figures are read.
	DerivativesInterval = 5 * time.Minute
	// DerivativesRetention is how long readings are kept, like the open interest.
	DerivativesRetention = 400 * 24 * time.Hour
	// MaxDerivativesBars bounds the bars of one request.
	MaxDerivativesBars = 1000
	// DerivativesStale is how long a contract's last reading stands for later bars: hourly
	// readings (OKX's history, rows older than a month) cover the five-minute bars up to the next.
	DerivativesStale = time.Hour + DerivativesInterval

	// Five-minute rows are kept this long, then only those on a full hour.
	derivativesFineRetention = 30 * 24 * time.Hour
	derivativesCleanupEvery  = time.Hour

	eventDerivativesFailed    = "market.derivatives_failed"
	eventDerivativesRecovered = "market.derivatives_recovered"
	eventDerivativesNotSaved  = "market.derivatives_not_saved"
	eventDerivativesSaved     = "market.derivatives_saved_again"
	eventDerivativesCleanup   = "market.derivatives_cleanup_failed"
)

// DerivativesStore keeps the readings.
type DerivativesStore interface {
	SaveDerivativesReadings(ctx context.Context, asset string, readings []VenueReading) error
	// NewestDerivativesReading returns the time of the newest reading of an asset, the zero time
	// when there is none.
	NewestDerivativesReading(ctx context.Context, asset string) (time.Time, error)
	// ThinDerivativesReadings deletes the readings taken before the given time that are not on a
	// full hour.
	ThinDerivativesReadings(ctx context.Context, before time.Time) (int64, error)
	DeleteDerivativesReadingsBefore(ctx context.Context, before time.Time) (int64, error)
}

// DerivativesRecorder stores the readings of the configured base assets every interval.
type DerivativesRecorder struct {
	venues   *Venues
	store    DerivativesStore
	assets   []string
	logger   *logging.Logger
	now      func() time.Time
	interval time.Duration
	// failing reports the venues whose figures could not be read, so a failure is logged once.
	failing map[string]bool
	// notSaved reports a database that does not take the readings.
	notSaved bool
	// caughtUp lists the assets whose missing history was read since the start.
	caughtUp map[string]bool
}

// NewDerivativesRecorder returns a recorder of the perpetuals of the base assets named in assets.
func NewDerivativesRecorder(venues *Venues, store DerivativesStore, assets []string, logger *logging.Logger) *DerivativesRecorder {
	return &DerivativesRecorder{
		venues: venues, store: store, assets: slices.Clone(assets), logger: logger, now: time.Now,
		interval: DerivativesInterval, failing: map[string]bool{}, caughtUp: map[string]bool{},
	}
}

// Assets returns the recorded base assets.
func (r *DerivativesRecorder) Assets() []string {
	if r == nil {
		return []string{}
	}
	return slices.Clone(r.assets)
}

// Records reports whether the perpetuals of the base asset are recorded.
func (r *DerivativesRecorder) Records(asset string) bool {
	return r != nil && slices.Contains(r.assets, asset)
}

// Run records every interval until ctx ends, thins rows older than a month to full hours and
// deletes rows older than DerivativesRetention.
func (r *DerivativesRecorder) Run(ctx context.Context) {
	if len(r.assets) == 0 {
		return
	}
	var cleaned time.Time
	tick(ctx, r.interval, func() {
		if r.now().Sub(cleaned) >= derivativesCleanupEvery {
			r.cleanup(ctx)
			cleaned = r.now()
		}
		for _, asset := range r.assets {
			if ctx.Err() != nil {
				return
			}
			r.record(ctx, asset)
		}
	})
}

// record stores the current readings of an asset; after the start it first reads the history the
// venues offer since the newest stored reading (their month when there is none).
func (r *DerivativesRecorder) record(ctx context.Context, asset string) {
	now := r.now()
	failed := map[string]error{}
	if !r.caughtUp[asset] {
		newest, err := r.store.NewestDerivativesReading(ctx, asset)
		if err != nil {
			r.reportSaved(ctx, err)
			return
		}
		if newest.Before(now.Add(-2 * r.interval)) {
			history, historyFailed := r.venues.History(ctx, asset, newest, now)
			if !r.save(ctx, asset, history) {
				return
			}
			failed = historyFailed
		}
		r.caughtUp[asset] = true
	}
	readings, readFailed := r.venues.Readings(ctx, asset, now.Truncate(r.interval))
	for venue, err := range readFailed {
		failed[venue] = err
	}
	if r.save(ctx, asset, readings) {
		r.reportVenues(ctx, asset, failed)
	}
}

// save stores readings and reports whether the database took them.
func (r *DerivativesRecorder) save(ctx context.Context, asset string, readings []VenueReading) bool {
	if len(readings) == 0 {
		return true
	}
	err := r.store.SaveDerivativesReadings(ctx, asset, readings)
	r.reportSaved(ctx, err)
	return err == nil
}

// reportSaved logs when the database stops and starts taking the readings again.
func (r *DerivativesRecorder) reportSaved(ctx context.Context, err error) {
	switch {
	case err != nil && ctx.Err() == nil && !r.notSaved:
		r.notSaved = true
		r.logger.Warn(ctx, eventDerivativesNotSaved, "derivatives readings could not be saved", slog.String("error", err.Error()))
	case err == nil && r.notSaved:
		r.notSaved = false
		r.logger.Info(ctx, eventDerivativesSaved, "derivatives readings are saved again")
	}
}

// reportVenues logs when a venue starts failing and when it recovers, not on every run.
func (r *DerivativesRecorder) reportVenues(ctx context.Context, asset string, failed map[string]error) {
	for _, venue := range AllVenues {
		err, failing := failed[venue]
		switch {
		case failing && ctx.Err() == nil && !r.failing[venue]:
			r.failing[venue] = true
			r.logger.Warn(ctx, eventDerivativesFailed, "a venue's derivatives figures could not be read",
				slog.String("venue", venue), slog.String("asset", asset), slog.String("error", err.Error()))
		case !failing && r.failing[venue]:
			r.failing[venue] = false
			r.logger.Info(ctx, eventDerivativesRecovered, "a venue's derivatives figures are read again", slog.String("venue", venue))
		}
	}
}

func (r *DerivativesRecorder) cleanup(ctx context.Context) {
	now := r.now()
	if _, err := r.store.ThinDerivativesReadings(ctx, now.Add(-derivativesFineRetention)); err != nil && ctx.Err() == nil {
		r.logger.Warn(ctx, eventDerivativesCleanup, "old derivatives readings could not be thinned", slog.String("error", err.Error()))
	}
	if _, err := r.store.DeleteDerivativesReadingsBefore(ctx, now.Add(-DerivativesRetention)); err != nil && ctx.Err() == nil {
		r.logger.Warn(ctx, eventDerivativesCleanup, "old derivatives readings could not be deleted", slog.String("error", err.Error()))
	}
}

// DerivativesBar is what all venues held on one bar.
type DerivativesBar struct {
	// Time is the bar's open time in Unix seconds.
	Time int64 `json:"time"`
	// OpenInterest of all venues together: one side, in units of the base asset.
	OpenInterest float64 `json:"openInterest"`
	// Venues holds the open interest of each venue with a reading for the bar.
	Venues map[string]float64 `json:"venues"`
	// Funding per eight hours, weighted by open interest, of the contracts that report one; nil
	// when none does (readings from a venue's history).
	Funding *float64 `json:"funding"`
}

// SummarizeDerivatives puts readings (oldest first) on the bars of interval: per bar the last
// reading of each contract, where a reading also stands for later bars up to DerivativesStale,
// summed per venue and in all, with the funding weighted by open interest. Bars without any
// reading are left out.
func SummarizeDerivatives(readings []VenueReading, interval Interval) []DerivativesBar {
	type contract struct{ venue, name string }
	stale := int64(DerivativesStale / time.Second)
	latest := map[contract]VenueReading{}
	bars := []DerivativesBar{}
	for i := 0; i < len(readings); {
		start := interval.BucketStart(readings[i].Time.Unix())
		for ; i < len(readings) && interval.BucketStart(readings[i].Time.Unix()) == start; i++ {
			latest[contract{readings[i].Venue, readings[i].Contract}] = readings[i]
		}
		bar := DerivativesBar{Time: start, Venues: map[string]float64{}}
		var weighted, weights float64
		for _, reading := range latest {
			if reading.Time.Unix()+stale < start {
				continue
			}
			bar.OpenInterest += reading.OpenInterest
			bar.Venues[reading.Venue] += reading.OpenInterest
			if reading.Funding != nil && reading.OpenInterest > 0 {
				weighted += *reading.Funding * reading.OpenInterest
				weights += reading.OpenInterest
			}
		}
		if weights > 0 {
			funding := weighted / weights
			bar.Funding = &funding
		}
		bars = append(bars, bar)
	}
	return bars
}
