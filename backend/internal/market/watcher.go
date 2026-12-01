package market

import (
	"context"
	"sync"
)

// watcherInterval is the provider interval a Watcher follows: the forming one-minute bar carries
// the minute's high and low, which reveal spikes between two updates (see PriceTracker).
const (
	watcherInterval   = "1m"
	watcherBufferSize = 256
)

// Tick is one update of a watched symbol's forming minute bar.
type Tick struct {
	Symbol string
	Bar    Candle
}

// Watcher follows the minute bars of a changing set of symbols through the hub and delivers
// their updates on one channel. Background checks (alerts, paper orders) use it. Not safe for
// concurrent use: call Watch and Close from the goroutine that reads Ticks.
type Watcher struct {
	hub        *Hub
	ticks      chan Tick
	feeds      map[string]*watchFeed
	forwarders sync.WaitGroup
}

type watchFeed struct {
	subscription *Subscription
	cancel       context.CancelFunc
}

// NewWatcher returns a watcher that watches nothing yet.
func NewWatcher(hub *Hub) *Watcher {
	return &Watcher{hub: hub, ticks: make(chan Tick, watcherBufferSize), feeds: make(map[string]*watchFeed)}
}

// Ticks returns the channel of updates of all watched symbols.
func (w *Watcher) Ticks() <-chan Tick {
	return w.ticks
}

// Watch makes the watched set equal to symbols: new ones are subscribed, others dropped. It
// returns the symbols that could not be subscribed (e.g. the hub is full) with their errors; a
// later Watch call retries them.
func (w *Watcher) Watch(ctx context.Context, symbols map[string]bool) map[string]error {
	for symbol, feed := range w.feeds {
		if !symbols[symbol] {
			feed.subscription.Close()
			feed.cancel()
			delete(w.feeds, symbol)
		}
	}
	failed := make(map[string]error)
	for symbol := range symbols {
		if w.feeds[symbol] != nil {
			continue
		}
		subscription, err := w.hub.Subscribe(CandleStream(symbol, watcherInterval))
		if err != nil {
			failed[symbol] = err
			continue
		}
		feedCtx, cancel := context.WithCancel(ctx)
		w.feeds[symbol] = &watchFeed{subscription: subscription, cancel: cancel}
		w.forwarders.Go(func() { w.forward(feedCtx, symbol, subscription) })
	}
	return failed
}

// Watching reports whether a symbol is currently watched.
func (w *Watcher) Watching(symbol string) bool {
	return w.feeds[symbol] != nil
}

// Close drops every subscription and waits for the forwarding goroutines.
func (w *Watcher) Close() {
	for symbol, feed := range w.feeds {
		feed.subscription.Close()
		feed.cancel()
		delete(w.feeds, symbol)
	}
	w.forwarders.Wait()
}

func (w *Watcher) forward(ctx context.Context, symbol string, subscription *Subscription) {
	for {
		select {
		case <-ctx.Done():
			return
		case event := <-subscription.Events():
			if event.Kind != EventCandle {
				continue
			}
			select {
			case w.ticks <- Tick{Symbol: symbol, Bar: event.Candle.Candle}:
			case <-ctx.Done():
				return
			}
		}
	}
}
