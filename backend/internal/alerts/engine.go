package alerts

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"backend/internal/logging"
	"backend/internal/market"
	"backend/internal/store"
)

// Engine tuning.
const (
	// DefaultReloadInterval is how often active alerts are reloaded besides explicit refreshes,
	// so changes from elsewhere (e.g. a disabled account) are picked up.
	DefaultReloadInterval = time.Minute
	// alertStream is the provider interval watched for every symbol: its forming bar carries the
	// high and low of the minute, which reveal spikes between two updates.
	alertStream    = "1m"
	maxLoadAlerts  = 20000
	tickBufferSize = 256

	eventAlertFired      = "alerts.fired"
	eventLoadFailed      = "alerts.load_failed"
	eventSubscribeFailed = "alerts.subscribe_failed"
	eventFireFailed      = "alerts.fire_failed"
)

// Engine checks the active alerts of all users against live prices from the hub and fires
// them: the store records the firing atomically, the broker tells the open apps of the user.
type Engine struct {
	store          *store.Store
	hub            *market.Hub
	broker         *Broker
	logger         *logging.Logger
	now            func() time.Time
	refresh        chan struct{}
	reloadInterval time.Duration
}

// NewEngine returns an engine; start it with Run.
func NewEngine(st *store.Store, hub *market.Hub, broker *Broker, logger *logging.Logger, reloadInterval time.Duration) *Engine {
	return &Engine{
		store:          st,
		hub:            hub,
		broker:         broker,
		logger:         logger,
		now:            time.Now,
		refresh:        make(chan struct{}, 1),
		reloadInterval: reloadInterval,
	}
}

// Refresh asks the engine to reload the active alerts, e.g. after one was created or changed.
func (e *Engine) Refresh() {
	select {
	case e.refresh <- struct{}{}:
	default:
	}
}

type tick struct {
	symbol string
	bar    market.Candle
}

type feed struct {
	subscription *market.Subscription
	cancel       context.CancelFunc
}

func (f *feed) stop() {
	f.cancel()
	f.subscription.Close()
}

// Run checks alerts until ctx ends.
func (e *Engine) Run(ctx context.Context) {
	ticks := make(chan tick, tickBufferSize)
	feeds := make(map[string]*feed)
	trackers := make(map[string]*priceTracker)
	bySymbol := make(map[string][]store.AlertRow)
	var forwarders sync.WaitGroup
	defer func() {
		for _, f := range feeds {
			f.stop()
		}
		forwarders.Wait()
	}()

	reload := func() {
		rows, err := e.store.Queries().ActiveAlerts(ctx, maxLoadAlerts)
		if err != nil {
			if ctx.Err() == nil {
				e.logger.Warn(ctx, eventLoadFailed, "active alerts could not be loaded; keeping the previous set", slog.String("error", err.Error()))
			}
			return
		}
		next := make(map[string][]store.AlertRow)
		for _, row := range rows {
			next[row.Symbol] = append(next[row.Symbol], row)
		}
		for symbol, f := range feeds {
			if _, wanted := next[symbol]; !wanted {
				f.stop()
				delete(feeds, symbol)
				delete(trackers, symbol)
			}
		}
		for symbol := range next {
			if feeds[symbol] != nil {
				continue
			}
			f, err := e.startFeed(ctx, symbol, ticks, &forwarders)
			if err != nil {
				e.logger.Warn(ctx, eventSubscribeFailed, "live prices for alerts could not be subscribed; retrying with the next reload",
					slog.String("symbol", symbol), slog.String("error", err.Error()))
				continue
			}
			feeds[symbol] = f
		}
		bySymbol = next
	}

	reload()
	reloadTicker := time.NewTicker(e.reloadInterval)
	defer reloadTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.refresh:
			reload()
		case <-reloadTicker.C:
			reload()
		case t := <-ticks:
			tracker := trackers[t.symbol]
			if tracker == nil {
				tracker = &priceTracker{}
				trackers[t.symbol] = tracker
			}
			segment, hasPrev, current := tracker.advance(t.bar)
			if current {
				bySymbol[t.symbol] = e.check(ctx, bySymbol[t.symbol], segment, hasPrev)
			}
		}
	}
}

// check fires the alerts that the segment meets and returns the ones still to watch.
func (e *Engine) check(ctx context.Context, watched []store.AlertRow, segment Segment, hasPrev bool) []store.AlertRow {
	kept := watched[:0]
	for _, alert := range watched {
		if !Fires(alert.Condition, alert.Price, segment, hasPrev) || e.coolingDown(alert) {
			kept = append(kept, alert)
			continue
		}
		fired, err := e.fire(ctx, alert, segment.Last)
		switch {
		case errors.Is(err, store.ErrNotFound):
			// Changed, paused or deleted meanwhile: watched again after the next reload if active.
		case err != nil:
			e.logger.Error(ctx, eventFireFailed, "alert could not be fired", slog.String("alert_id", alert.ID), slog.String("error", err.Error()))
			kept = append(kept, alert)
		case fired.Status == StatusActive:
			kept = append(kept, fired)
		}
	}
	return kept
}

func (e *Engine) coolingDown(alert store.AlertRow) bool {
	return alert.LastTriggeredAt != nil && e.now().Sub(*alert.LastTriggeredAt) < RetriggerCooldown
}

func (e *Engine) fire(ctx context.Context, alert store.AlertRow, price float64) (store.AlertRow, error) {
	var fired store.AlertRow
	var event store.AlertEventRow
	err := e.store.InTx(ctx, func(q *store.Queries) error {
		var err error
		fired, event, err = q.FireAlert(ctx, alert.ID, alert.UpdatedAt, price, RetriggerCooldown)
		if err != nil {
			return err
		}
		return q.PruneAlertEvents(ctx, fired.UserID, MaxEventsPerUser)
	})
	if err != nil {
		return store.AlertRow{}, err
	}
	e.logger.Info(ctx, eventAlertFired, "alert fired",
		slog.String("alert_id", fired.ID), slog.String("symbol", fired.Symbol), slog.String("condition", fired.Condition))
	e.broker.Publish(fired.UserID, Notification{Event: EventFromRow(event), Alert: FromRow(fired)})
	return fired, nil
}

// startFeed subscribes the minute bars of a symbol and forwards their updates to ticks.
func (e *Engine) startFeed(ctx context.Context, symbol string, ticks chan<- tick, forwarders *sync.WaitGroup) (*feed, error) {
	subscription, err := e.hub.Subscribe(market.CandleStream(symbol, alertStream))
	if err != nil {
		return nil, err
	}
	feedCtx, cancel := context.WithCancel(ctx)
	forwarders.Go(func() {
		for {
			select {
			case <-feedCtx.Done():
				return
			case event := <-subscription.Events():
				if event.Kind != market.EventCandle {
					continue
				}
				select {
				case ticks <- tick{symbol: symbol, bar: event.Candle.Candle}:
				case <-feedCtx.Done():
					return
				}
			}
		}
	})
	return &feed{subscription: subscription, cancel: cancel}, nil
}
