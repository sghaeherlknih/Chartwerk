package market

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"backend/internal/logging"
)

// Open interest recording for the liquidation heatmap. The provider keeps only a month of open
// interest history, so the backend stores the hourly readings of a few configured contracts
// itself; the estimate then looks back as far as the recording reaches.
const (
	// OpenInterestInterval is how often the recorder looks for the reading of the current hour.
	OpenInterestInterval = 5 * time.Minute
	// OpenInterestRetention is how long recorded readings are kept: the longest lookback of the
	// heatmap (a year) and a margin.
	OpenInterestRetention = 400 * 24 * time.Hour

	// The provider's hourly readings are recorded; longer periods are every n-th of them.
	recordedPeriod = "1h"
	// The provider's month of history, read when nothing is recorded yet and after a long pause.
	openInterestBackfill     = 31 * 24
	openInterestCleanupEvery = time.Hour

	eventOpenInterestFailed    = "market.open_interest_failed"
	eventOpenInterestRecovered = "market.open_interest_recovered"
	eventOpenInterestCleanup   = "market.open_interest_cleanup_failed"
)

// errNoPerpetual means the provider has no open interest under a configured name.
var errNoPerpetual = errors.New("the provider lists no perpetual of this name")

// OpenInterestStore keeps the recorded readings.
type OpenInterestStore interface {
	SaveOpenInterest(ctx context.Context, symbol string, points []OpenInterestPoint) error
	// NewestOpenInterest returns the time of the newest recorded reading of a contract, the zero
	// time when there is none.
	NewestOpenInterest(ctx context.Context, symbol string) (time.Time, error)
	// OpenInterestReadings returns the newest readings of a contract whose times are multiples of
	// every, at most limit, oldest first.
	OpenInterestReadings(ctx context.Context, symbol string, every time.Duration, limit int) ([]OpenInterestPoint, error)
	DeleteOpenInterestBefore(ctx context.Context, before time.Time) (int64, error)
}

// OpenInterestRecorder stores the hourly open interest of the configured contracts.
type OpenInterestRecorder struct {
	futures  *Futures
	store    OpenInterestStore
	symbols  []string
	logger   *logging.Logger
	now      func() time.Time
	interval time.Duration
	failing  map[string]bool
}

// NewOpenInterestRecorder returns a recorder of the open interest of the contracts named in
// symbols. From then on the reader answers hourly and longer periods of these contracts from the
// recorded history, so call it before the reader serves requests.
func (f *Futures) NewOpenInterestRecorder(store OpenInterestStore, symbols []string, logger *logging.Logger) *OpenInterestRecorder {
	recorder := &OpenInterestRecorder{
		futures: f, store: store, symbols: slices.Clone(symbols), logger: logger,
		now: time.Now, interval: OpenInterestInterval, failing: map[string]bool{},
	}
	f.recorder = recorder
	return recorder
}

// Records reports whether the open interest of the contract named symbol is recorded.
func (r *OpenInterestRecorder) Records(symbol string) bool {
	return r != nil && slices.Contains(r.symbols, symbol)
}

// Run records every interval until ctx ends, and deletes readings older than
// OpenInterestRetention.
func (r *OpenInterestRecorder) Run(ctx context.Context) {
	if len(r.symbols) == 0 {
		return
	}
	var cleaned time.Time
	tick(ctx, r.interval, func() {
		if r.now().Sub(cleaned) >= openInterestCleanupEvery {
			r.cleanup(ctx)
			cleaned = r.now()
		}
		r.recordAll(ctx)
	})
}

// recordAll brings the recording of each contract up to date. A failure is logged when a contract
// starts failing and when it recovers, not on every run.
func (r *OpenInterestRecorder) recordAll(ctx context.Context) {
	for _, symbol := range r.symbols {
		if ctx.Err() != nil {
			return
		}
		err := r.record(ctx, symbol)
		switch {
		case err != nil && !r.failing[symbol]:
			r.failing[symbol] = true
			r.logger.Warn(ctx, eventOpenInterestFailed, "open interest could not be recorded",
				slog.String("symbol", symbol), slog.String("error", err.Error()))
		case err == nil && r.failing[symbol]:
			r.failing[symbol] = false
			r.logger.Info(ctx, eventOpenInterestRecovered, "open interest is recorded again", slog.String("symbol", symbol))
		}
	}
}

// record stores the readings since the newest recorded one: the provider's whole month when
// nothing is recorded yet, nothing when the reading of the current hour is there already.
func (r *OpenInterestRecorder) record(ctx context.Context, symbol string) error {
	newest, err := r.store.NewestOpenInterest(ctx, symbol)
	if err != nil {
		return err
	}
	now := r.now()
	if !newest.Before(now.Truncate(time.Hour)) {
		return nil
	}
	limit := openInterestBackfill
	if !newest.IsZero() {
		// The missing hours and the newest recorded one again, so no reading slips through.
		limit = min(limit, int(now.Sub(newest)/time.Hour)+1)
	}
	points, err := r.futures.fetchOpenInterest(ctx, symbol, recordedPeriod, limit)
	if err != nil {
		return err
	}
	if len(points) == 0 {
		return errNoPerpetual
	}
	return r.store.SaveOpenInterest(ctx, symbol, points)
}

func (r *OpenInterestRecorder) cleanup(ctx context.Context) {
	if _, err := r.store.DeleteOpenInterestBefore(ctx, r.now().Add(-OpenInterestRetention)); err != nil && ctx.Err() == nil {
		r.logger.Warn(ctx, eventOpenInterestCleanup, "old open interest could not be deleted", slog.String("error", err.Error()))
	}
}

// tick calls work at once and then every interval until ctx ends.
func tick(ctx context.Context, interval time.Duration, work func()) {
	work()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			work()
		}
	}
}
