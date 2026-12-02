package alerts

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"backend/internal/logging"
	"backend/internal/market"
	"backend/internal/push"
	"backend/internal/store"
)

// Engine tuning.
const (
	// DefaultReloadInterval is how often active alerts are reloaded besides explicit refreshes,
	// so changes from elsewhere (e.g. a disabled account) are picked up.
	DefaultReloadInterval = time.Minute
	maxLoadAlerts         = 20000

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
	devices        Notifier
}

// Notifier forwards fired alerts to the user's phones and browsers (Web Push).
type Notifier interface {
	Notify(userID string, message push.Message)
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

// NotifyDevices makes the engine also send fired alerts to the user's devices. Call it before Run.
func (e *Engine) NotifyDevices(devices Notifier) {
	e.devices = devices
}

// Refresh asks the engine to reload the active alerts, e.g. after one was created or changed.
func (e *Engine) Refresh() {
	select {
	case e.refresh <- struct{}{}:
	default:
	}
}

// Run checks alerts until ctx ends.
func (e *Engine) Run(ctx context.Context) {
	watcher := market.NewWatcher(e.hub)
	defer watcher.Close()
	trackers := make(map[string]*market.PriceTracker)
	bySymbol := make(map[string][]store.AlertRow)

	reload := func() {
		rows, err := e.store.Queries().ActiveAlerts(ctx, maxLoadAlerts)
		if err != nil {
			if ctx.Err() == nil {
				e.logger.Warn(ctx, eventLoadFailed, "active alerts could not be loaded; keeping the previous set", slog.String("error", err.Error()))
			}
			return
		}
		next := make(map[string][]store.AlertRow)
		symbols := make(map[string]bool)
		for _, row := range rows {
			next[row.Symbol] = append(next[row.Symbol], row)
			symbols[row.Symbol] = true
		}
		for symbol, err := range watcher.Watch(ctx, symbols) {
			e.logger.Warn(ctx, eventSubscribeFailed, "live prices for alerts could not be subscribed; retrying with the next reload",
				slog.String("symbol", symbol), slog.String("error", err.Error()))
		}
		for symbol := range trackers {
			if !symbols[symbol] {
				delete(trackers, symbol)
			}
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
		case t := <-watcher.Ticks():
			tracker := trackers[t.Symbol]
			if tracker == nil {
				tracker = &market.PriceTracker{}
				trackers[t.Symbol] = tracker
			}
			segment, hasPrev, current := tracker.Advance(t.Bar)
			if current {
				bySymbol[t.Symbol] = e.check(ctx, bySymbol[t.Symbol], segment, hasPrev)
			}
		}
	}
}

// check fires the alerts that the segment meets and returns the ones still to watch.
func (e *Engine) check(ctx context.Context, watched []store.AlertRow, segment market.Segment, hasPrev bool) []store.AlertRow {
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
	notification := Notification{Event: EventFromRow(event), Alert: FromRow(fired)}
	e.broker.Publish(fired.UserID, notification)
	if e.devices != nil {
		e.devices.Notify(fired.UserID, PushMessage(notification.Event))
	}
	return fired, nil
}

// PushMessage is the Web Push message for a fired alert; the note travels encrypted.
func PushMessage(event Event) push.Message {
	return push.Message{Topic: push.TopicAlerts, Kind: push.KindAlert, ID: event.ID, Symbol: event.Symbol, Condition: event.Condition,
		Level: event.Level, Price: event.Price, Text: event.Message, At: event.TriggeredAt}
}
