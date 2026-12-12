package alerts

import (
	"context"
	"errors"
	"log/slog"
	"maps"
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
	// DefaultFiguresPollInterval is how often the engine looks for new derivatives readings; the
	// recorder takes them every market.DerivativesInterval.
	DefaultFiguresPollInterval = time.Minute
	maxLoadAlerts              = 20000
	stockTickBuffer            = 256
	figuresTickBuffer          = 16
	// A day and an hour of five-minute readings of about a dozen contracts.
	maxFigureReadings = 10000

	eventAlertFired           = "alerts.fired"
	eventLoadFailed           = "alerts.load_failed"
	eventSubscribeFailed      = "alerts.subscribe_failed"
	eventFireFailed           = "alerts.fire_failed"
	eventStockPricesFailed    = "alerts.stock_prices_failed"
	eventStockPricesRecovered = "alerts.stock_prices_recovered"
	eventFiguresFailed        = "alerts.derivatives_failed"
	eventFiguresRecovered     = "alerts.derivatives_recovered"
)

// Engine checks the active alerts of all users against live prices and fires them: the store
// records the firing atomically, the broker tells the open apps of the user. Crypto prices come
// from the hub's streams; stock prices, with WatchStocks, are read every StockPollInterval while
// the US market is open, so alerts take none of the stream slots the charts need. With
// WatchCommodities, commodity prices come from the commodity hub's streams. With
// WatchDerivatives, alerts on derivatives figures are checked whenever a new reading of their base
// asset was recorded.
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
	commodityHub      *market.Hub

	recorded            RecordedAssets
	figuresPollInterval time.Duration
}

// SymbolCatalog tells stocks from crypto pairs and names their base asset (market.Markets).
type SymbolCatalog interface {
	Symbol(ctx context.Context, symbol string) (market.SymbolInfo, error)
}

// RecordedAssets tells whether the derivatives of a base asset are recorded
// (market.DerivativesRecorder).
type RecordedAssets interface {
	Records(asset string) bool
}

// figuresTick carries new derivatives figures of a base asset from the poller to Run.
type figuresTick struct {
	asset   string
	figures market.DerivativesFigures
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

		stockPollInterval:   market.StockPollInterval,
		figuresPollInterval: DefaultFiguresPollInterval,
	}
}

// WatchDerivatives makes the engine also check alerts on derivatives figures: the catalog names a
// pair's base asset, recorded tells whether its readings are recorded. Call it before Run.
func (e *Engine) WatchDerivatives(catalog SymbolCatalog, recorded RecordedAssets) {
	e.catalog, e.recorded = catalog, recorded
}

// WatchStocks makes the engine also check alerts on stocks: the catalog tells them from crypto
// pairs, their prices are read from stocks. Call it before Run.
func (e *Engine) WatchStocks(catalog SymbolCatalog, stocks StockPrices) {
	e.catalog, e.stocks = catalog, stocks
}

// WatchCommodities makes the engine also check alerts on the commodity contracts: the catalog
// tells them from crypto pairs, their minute bars come through hub. Call it before Run.
func (e *Engine) WatchCommodities(catalog SymbolCatalog, hub *market.Hub) {
	e.catalog, e.commodityHub = catalog, hub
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
	// Without commodities their ticks channel stays nil, which Run's select never picks.
	var commodityWatcher *market.Watcher
	var commodityTicks <-chan market.Tick
	if e.commodityHub != nil {
		commodityWatcher = market.NewWatcher(e.commodityHub)
		defer commodityWatcher.Close()
		commodityTicks = commodityWatcher.Ticks()
	}
	trackers := make(map[string]*market.PriceTracker)
	bySymbol := make(map[string][]store.AlertRow)
	// Stock prices and derivatives figures come from pollers; each gets its latest list through a
	// one-slot channel that Run empties before each send, so Run never waits for them.
	var pollers sync.WaitGroup
	defer pollers.Wait()
	stockTicks := make(chan market.Tick, stockTickBuffer)
	stockSets := make(chan []string, 1)
	if e.stocks != nil {
		pollers.Go(func() { e.pollStocks(ctx, stockSets, stockTicks) })
	}
	classes := make(map[string]string)
	figuresTicks := make(chan figuresTick, figuresTickBuffer)
	assetSets := make(chan []string, 1)
	if e.recorded != nil {
		pollers.Go(func() { e.pollFigures(ctx, assetSets, figuresTicks) })
	}
	// Alerts on derivatives figures by base asset, the last figures of each asset, and the base
	// asset of each symbol ("" for one without recorded derivatives).
	byAsset := make(map[string][]store.AlertRow)
	figures := make(map[string]market.DerivativesFigures)
	assetOf := make(map[string]string)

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
		commodities := make(map[string]bool)
		var stocks []string
		nextByAsset := make(map[string][]store.AlertRow)
		for _, row := range rows {
			if WatchesDerivatives(row.Metric) {
				// An alert whose asset is not recorded (any more) stays active and waits.
				if asset := e.derivativesAsset(ctx, row.Symbol, assetOf); asset != "" {
					nextByAsset[asset] = append(nextByAsset[asset], row)
				}
				continue
			}
			if _, seen := next[row.Symbol]; !seen {
				switch e.classOf(ctx, row.Symbol, classes) {
				case market.AssetClassStock:
					stocks = append(stocks, row.Symbol)
				case market.AssetClassCommodity:
					commodities[row.Symbol] = true
				default:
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
		if e.recorded != nil {
			assets := slices.Sorted(maps.Keys(nextByAsset))
			select {
			case <-assetSets:
			default:
			}
			assetSets <- assets
		}
		byAsset = nextByAsset
		// Like a price tracker, an asset watched again later starts from its next reading.
		for asset := range figures {
			if _, watched := byAsset[asset]; !watched {
				delete(figures, asset)
			}
		}
		failed := watcher.Watch(ctx, crypto)
		if commodityWatcher != nil {
			maps.Copy(failed, commodityWatcher.Watch(ctx, commodities))
		}
		for symbol, err := range failed {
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

	// A figure moves from its previous reading to the new one like a price between two updates.
	advanceFigures := func(tick figuresTick) {
		previous, hasPrevious := figures[tick.asset]
		figures[tick.asset] = tick.figures
		byMetric := make(map[string][]store.AlertRow)
		for _, alert := range byAsset[tick.asset] {
			byMetric[alert.Metric] = append(byMetric[alert.Metric], alert)
		}
		var kept []store.AlertRow
		for metric, watched := range byMetric {
			value, ok := FigureOf(tick.figures, metric)
			if !ok {
				kept = append(kept, watched...)
				continue
			}
			prev, hasPrev := FigureOf(previous, metric)
			segment := market.Segment{Prev: prev, Last: value, Low: value, High: value}
			kept = append(kept, e.check(ctx, watched, segment, hasPrevious && hasPrev)...)
		}
		byAsset[tick.asset] = kept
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
		case t := <-commodityTicks:
			advance(t)
		case t := <-stockTicks:
			// The day bar works like a forming minute bar: its range only grows, so a new high or
			// low since the previous read reveals a level touched in between.
			advance(t)
		case tick := <-figuresTicks:
			advanceFigures(tick)
		}
	}
}

// derivativesAsset returns the base asset whose recorded derivatives an alert on symbol watches;
// "" when there is none (a stock, an asset that is not recorded). Answers are remembered in known;
// a symbol the catalog cannot answer for now is asked about again with the next reload.
func (e *Engine) derivativesAsset(ctx context.Context, symbol string, known map[string]string) string {
	if e.recorded == nil || e.catalog == nil {
		return ""
	}
	asset, ok := known[symbol]
	if !ok {
		info, err := e.catalog.Symbol(ctx, symbol)
		if err != nil {
			return ""
		}
		if info.AssetClass == market.AssetClassCrypto {
			asset = info.Base
		}
		known[symbol] = asset
	}
	if asset == "" || !e.recorded.Records(asset) {
		return ""
	}
	return asset
}

// pollFigures reads the derivatives figures of the assets with alerts every figuresPollInterval
// and hands them to Run when a newer reading was recorded; a new asset is read at once. sets
// carries the latest asset list. A failure is logged once until reads succeed again.
func (e *Engine) pollFigures(ctx context.Context, sets <-chan []string, ticks chan<- figuresTick) {
	var assets []string
	handed := make(map[string]time.Time)
	failing := false
	poll := func(only []string) {
		for _, asset := range only {
			current, fresh, err := e.readFigures(ctx, asset, handed[asset])
			if err != nil {
				if !failing && ctx.Err() == nil {
					e.logger.Warn(ctx, eventFiguresFailed, "derivatives figures for alerts could not be read; retrying",
						slog.String("asset", asset), slog.String("error", err.Error()))
				}
				failing = true
				return
			}
			if failing {
				e.logger.Info(ctx, eventFiguresRecovered, "derivatives figures for alerts are read again")
				failing = false
			}
			if !fresh {
				continue
			}
			handed[asset] = current.Time
			select {
			case ticks <- figuresTick{asset: asset, figures: current}:
			case <-ctx.Done():
				return
			}
		}
	}
	timer := time.NewTicker(e.figuresPollInterval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case next := <-sets:
			var added []string
			for _, asset := range next {
				if !slices.Contains(assets, asset) {
					added = append(added, asset)
				}
			}
			assets = next
			poll(added)
		case <-timer.C:
			poll(assets)
		}
	}
}

// readFigures returns the figures of an asset when a reading newer than after was recorded; fresh
// is false otherwise.
func (e *Engine) readFigures(ctx context.Context, asset string, after time.Time) (market.DerivativesFigures, bool, error) {
	queries := e.store.Queries()
	newest, err := queries.NewestDerivativesReading(ctx, asset)
	if err != nil || newest.IsZero() || !newest.After(after) {
		return market.DerivativesFigures{}, false, err
	}
	readings, err := queries.DerivativesReadings(ctx, asset, market.DerivativesInterval, newest.Add(-market.DerivativesFiguresSpan), newest.Add(time.Second), maxFigureReadings)
	if err != nil {
		return market.DerivativesFigures{}, false, err
	}
	current, ok := market.FiguresFromReadings(readings)
	return current, ok, nil
}

// classOf returns where the price of symbol comes from: market.AssetClassStock for a stock while
// stocks are watched, market.AssetClassCommodity for a commodity while commodities are, else
// market.AssetClassCrypto. Answers are remembered in known; a symbol the catalog cannot answer for
// (unknown, or the catalog is down) is watched as a crypto pair, as before the other classes
// existed, and asked about again with the next reload.
func (e *Engine) classOf(ctx context.Context, symbol string, known map[string]string) string {
	if e.catalog == nil || (e.stocks == nil && e.commodityHub == nil) {
		return market.AssetClassCrypto
	}
	class, ok := known[symbol]
	if !ok {
		info, err := e.catalog.Symbol(ctx, symbol)
		if err != nil {
			return market.AssetClassCrypto
		}
		class = info.AssetClass
		known[symbol] = class
	}
	switch {
	case class == market.AssetClassStock && e.stocks != nil:
		return market.AssetClassStock
	case class == market.AssetClassCommodity && e.commodityHub != nil:
		return market.AssetClassCommodity
	}
	return market.AssetClassCrypto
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
	return push.Message{Topic: push.TopicAlerts, Kind: push.KindAlert, ID: event.ID, Symbol: event.Symbol, Metric: event.Metric,
		Condition: event.Condition, Level: event.Level, Price: event.Price, Text: event.Message, At: event.TriggeredAt}
}
