package paper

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
	// DefaultReloadInterval is how often open orders and brackets are reloaded besides explicit
	// refreshes after changes.
	DefaultReloadInterval = time.Minute
	maxLoadOrders         = 20000

	eventLoadFailed      = "paper.load_failed"
	eventSubscribeFailed = "paper.subscribe_failed"
	eventExecuteFailed   = "paper.execute_failed"
)

// Engine watches the symbols of open orders and of positions with take-profit or stop-loss, and
// executes them through the service when the price reaches them, also while no browser is open.
type Engine struct {
	service        *Service
	store          *store.Store
	hub            *market.Hub
	logger         *logging.Logger
	refresh        chan struct{}
	reloadInterval time.Duration
}

// NewEngine returns an engine and connects the service's change notifications to it.
func NewEngine(service *Service, st *store.Store, hub *market.Hub, logger *logging.Logger, reloadInterval time.Duration) *Engine {
	engine := &Engine{service: service, store: st, hub: hub, logger: logger, refresh: make(chan struct{}, 1), reloadInterval: reloadInterval}
	service.OnChange(engine.Refresh)
	return engine
}

// Refresh asks the engine to reload open orders and brackets.
func (e *Engine) Refresh() {
	select {
	case e.refresh <- struct{}{}:
	default:
	}
}

type watched struct {
	orders    map[string][]store.PaperOrderRow
	positions map[string][]store.PaperPositionRow
}

// Run executes orders until ctx ends.
func (e *Engine) Run(ctx context.Context) {
	watcher := market.NewWatcher(e.hub)
	defer watcher.Close()
	trackers := make(map[string]*market.PriceTracker)
	current := watched{orders: map[string][]store.PaperOrderRow{}, positions: map[string][]store.PaperPositionRow{}}

	reload := func() {
		next, err := e.load(ctx)
		if err != nil {
			if ctx.Err() == nil {
				e.logger.Warn(ctx, eventLoadFailed, "paper orders could not be loaded; keeping the previous set", slog.String("error", err.Error()))
			}
			return
		}
		symbols := make(map[string]bool)
		for symbol := range next.orders {
			symbols[symbol] = true
		}
		for symbol := range next.positions {
			symbols[symbol] = true
		}
		for symbol, err := range watcher.Watch(ctx, symbols) {
			e.logger.Warn(ctx, eventSubscribeFailed, "live prices for paper orders could not be subscribed; retrying with the next reload",
				slog.String("symbol", symbol), slog.String("error", err.Error()))
		}
		for symbol := range trackers {
			if !symbols[symbol] {
				delete(trackers, symbol)
			}
		}
		current = next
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
		case tick := <-watcher.Ticks():
			tracker := trackers[tick.Symbol]
			if tracker == nil {
				tracker = &market.PriceTracker{}
				trackers[tick.Symbol] = tracker
			}
			segment, _, fresh := tracker.Advance(tick.Bar)
			if fresh && e.check(ctx, current, tick.Symbol, segment) {
				reload() // fills change positions and their brackets
			}
		}
	}
}

// check executes what the segment reaches and reports whether anything was executed.
func (e *Engine) check(ctx context.Context, current watched, symbol string, segment market.Segment) bool {
	executed := false
	for _, order := range current.orders[symbol] {
		price, hit := Triggered(order.Side, order.Type, order.LimitPrice, order.StopPrice, segment)
		if !hit {
			continue
		}
		e.report(ctx, e.service.ExecuteOrder(ctx, order, price), order.ID)
		executed = true
	}
	for _, position := range current.positions[symbol] {
		price, reason, hit := BracketExit(position.Quantity, position.TakeProfit, position.StopLoss, segment)
		if !hit {
			continue
		}
		e.report(ctx, e.service.ExecuteBracket(ctx, position, price, reason), position.Symbol)
		executed = true
	}
	return executed
}

func (e *Engine) report(ctx context.Context, err error, subject string) {
	if err != nil && !errors.Is(err, store.ErrNotFound) && ctx.Err() == nil {
		e.logger.Error(ctx, eventExecuteFailed, "paper order could not be executed", slog.String("subject", subject), slog.String("error", err.Error()))
	}
}

func (e *Engine) load(ctx context.Context) (watched, error) {
	queries := e.store.Queries()
	orders, err := queries.AllOpenPaperOrders(ctx, maxLoadOrders)
	if err != nil {
		return watched{}, err
	}
	positions, err := queries.AllBracketPositions(ctx, maxLoadOrders)
	if err != nil {
		return watched{}, err
	}
	next := watched{orders: map[string][]store.PaperOrderRow{}, positions: map[string][]store.PaperPositionRow{}}
	for _, order := range orders {
		next.orders[order.Symbol] = append(next.orders[order.Symbol], order)
	}
	for _, position := range positions {
		next.positions[position.Symbol] = append(next.positions[position.Symbol], position)
	}
	return next, nil
}

// Broker delivers notifications to the open apps of a user.
type Broker struct {
	mu        sync.Mutex
	listeners map[string]map[chan Notification]struct{}
}

// notificationBuffer bounds the notifications waiting for one slow listener; the app reloads the
// account on every notification and after reconnecting, so a dropped one costs nothing.
const notificationBuffer = 16

// NewBroker returns an empty broker.
func NewBroker() *Broker {
	return &Broker{listeners: make(map[string]map[chan Notification]struct{})}
}

// Subscribe registers a listener for a user. Call the returned function to unsubscribe.
func (b *Broker) Subscribe(userID string) (<-chan Notification, func()) {
	listener := make(chan Notification, notificationBuffer)
	b.mu.Lock()
	if b.listeners[userID] == nil {
		b.listeners[userID] = make(map[chan Notification]struct{})
	}
	b.listeners[userID][listener] = struct{}{}
	b.mu.Unlock()
	var once sync.Once
	return listener, func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			delete(b.listeners[userID], listener)
			if len(b.listeners[userID]) == 0 {
				delete(b.listeners, userID)
			}
		})
	}
}

// Publish hands a notification to every listener of the user without blocking.
func (b *Broker) Publish(userID string, notification Notification) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for listener := range b.listeners[userID] {
		select {
		case listener <- notification:
		default:
		}
	}
}
