package alerts

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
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
	stockTickBuffer       = 256

	eventAlertFired           = "alerts.fired"
	eventLoadFailed           = "alerts.load_failed"
	eventSubscribeFailed      = "alerts.subscribe_failed"
	eventFireFailed           = "alerts.fire_failed"
	eventStockPricesFailed    = "alerts.stock_prices_failed"
	eventStockPricesRecovered = "alerts.stock_prices_recovered"
)

// Engine checks the active alerts of all users against live prices and fires them: the store
// records the firing atomically, the broker tells the open apps of the user. Crypto prices come
// from the hub's streams; stock prices, with WatchStocks, are read every StockPollInterval while
// the US market is open, so alerts take none of the stream slots the charts need.
type Engine struct {
	store          *store.Store
	hub            *market.Hub
	broker         *Broker
	logger         *logging.Logger
	now            func() time.Time
	refresh        chan struct{}
	reloadInterval time.Duration
	devices        Notifier

	catalog           SymbolCatalog
	stocks            StockPrices
	stockPollInterval time.Duration
}

// SymbolCatalog tells stocks from crypto pairs (market.Markets).
type SymbolCatalog interface {
	Symbol(ctx context.Context, symbol string) (market.SymbolInfo, error)
}

// StockPrices reads the forming day bars of stocks (market.Stocks).
type StockPrices interface {
	DayBars(ctx context.Context, symbols []string) (map[string]market.Candle, error)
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

		stockPollInterval: market.StockPollInterval,
	}
}

// WatchStocks makes the engine also check alerts on stocks: the catalog tells them from crypto
// pairs, their prices are read from stocks. Call it before Run.
func (e *Engine) WatchStocks(catalog SymbolCatalog, stocks StockPrices) {
	e.catalog, e.stocks = catalog, stocks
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
	// Stock prices come from a poller; it gets the latest symbol list through a one-slot channel
	// that Run empties before each send, so Run never waits for it.
	stockTicks := make(chan market.Tick, stockTickBuffer)
	stockSets := make(chan []string, 1)
	if e.stocks != nil {
		var poller sync.WaitGroup
		poller.Go(func() { e.pollStocks(ctx, stockSets, stockTicks) })
		defer poller.Wait()
	}
	stockSymbols := make(map[string]bool)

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
		crypto := make(map[string]bool)
		var stocks []string
		for _, row := range rows {
			if _, seen := next[row.Symbol]; !seen {
				if e.isStock(ctx, row.Symbol, stockSymbols) {
					stocks = append(stocks, row.Symbol)
				} else {
					crypto[row.Symbol] = true
				}
			}
			next[row.Symbol] = append(next[row.Symbol], row)
			symbols[row.Symbol] = true
		}
		if e.stocks != nil {
			slices.Sort(stocks)
			select {
			case <-stockSets:
			default:
			}
			stockSets <- stocks
		}
		for symbol, err := range watcher.Watch(ctx, crypto) {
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

	advance := func(t market.Tick) {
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
			advance(t)
		case t := <-stockTicks:
			// The day bar works like a forming minute bar: its range only grows, so a new high or
			// low since the previous read reveals a level touched in between.
			advance(t)
		}
	}
}

// isStock reports whether symbol is a stock. Answers are remembered in known; a symbol the
// catalog cannot answer for (unknown, or the catalog is down) is watched as a crypto pair, as
// before stocks existed, and asked about again with the next reload.
func (e *Engine) isStock(ctx context.Context, symbol string, known map[string]bool) bool {
	if e.stocks == nil || e.catalog == nil {
		return false
	}
	if stock, ok := known[symbol]; ok {
		return stock
	}
	info, err := e.catalog.Symbol(ctx, symbol)
	if err != nil {
		return false
	}
	known[symbol] = info.AssetClass == market.AssetClassStock
	return known[symbol]
}

// pollStocks reads the day bars of the stocks with alerts every stockPollInterval while the US
// market is open and hands them to Run as ticks; a new symbol is read at once. sets carries the
// latest symbol list. A failure is logged once until reads succeed again.
func (e *Engine) pollStocks(ctx context.Context, sets <-chan []string, ticks chan<- market.Tick) {
	var symbols []string
	failing := false
	poll := func() {
		if len(symbols) == 0 || !market.MarketOpen(e.now()) {
			return
		}
		bars, err := e.stocks.DayBars(ctx, symbols)
		if err != nil {
			if !failing && ctx.Err() == nil {
				e.logger.Warn(ctx, eventStockPricesFailed, "stock prices for alerts could not be read; retrying",
					slog.Int("symbols", len(symbols)), slog.String("error", err.Error()))
			}
			failing = true
			return
		}
		if failing {
			e.logger.Info(ctx, eventStockPricesRecovered, "stock prices for alerts are read again")
			failing = false
		}
		for _, symbol := range symbols {
			bar, ok := bars[symbol]
			if !ok {
				continue
			}
			select {
			case ticks <- market.Tick{Symbol: symbol, Bar: bar}:
			case <-ctx.Done():
				return
			}
		}
	}
	timer := time.NewTicker(e.stockPollInterval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case next := <-sets:
			added := slices.ContainsFunc(next, func(symbol string) bool { return !slices.Contains(symbols, symbol) })
			symbols = next
			if added {
				poll()
			}
		case <-timer.C:
			poll()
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
