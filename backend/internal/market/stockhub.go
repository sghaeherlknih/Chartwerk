package market

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"

	"backend/internal/logging"
)

// Stock stream timings and limits. The provider's free plan allows one connection per account
// and 30 symbols; the hub keeps one connection per key (a lane) and subscribes only symbols
// someone watches.
const (
	StatusClosed = "closed"

	// stockTickerSlots is the part of a lane's symbol limit that ticker-only symbols (watchlists)
	// may take; the rest stays free for charts.
	stockTickerSlots = 20

	stockFlushInterval  = 250 * time.Millisecond
	stockSeedRetry      = 15 * time.Second
	stockRejectedDelay  = 5 * time.Minute
	stockHandshakeLimit = 10 * time.Second
	// The wait for the next session is re-checked at least hourly (clock changes, long sleeps).
	maxClosedWait = time.Hour

	eventStockStreamConnected = "market.stock_stream_connected"
	eventStockStreamLost      = "market.stock_stream_disconnected"
	eventStockStreamError     = "market.stock_stream_error"
	eventStockSeedFailed      = "market.stock_seed_failed"
)

// errStreamRejected means the provider refused the connection (wrong keys, connection limit).
var errStreamRejected = errors.New("stock stream rejected")

// StockHub spreads the watched stocks over one provider connection per key (lanes): the free
// plan allows one connection with 30 symbols per account, so each key adds 30 live symbols. A
// symbol stays on the lane that streams it already; a new one goes to the first lane with room,
// so only as many connections open as needed and an owner who also streams with the key
// elsewhere is rarely in the way. A lane whose key the provider refused takes no new symbols for
// stockRejectedDelay, and its subscriptions end so that their streams reconnect on another lane.
type StockHub struct {
	lanes  []*stockLane
	stocks *Stocks
	// route places one subscription at a time, so a new symbol is not opened on two lanes.
	route sync.Mutex
}

// stockLane keeps one WebSocket connection to the stock provider with one key during regular
// trading hours and turns its trades and minute bars into live bars and tickers. Nothing but the
// forming bar of each watched interval and each watched symbol's day statistics is kept; trades
// are not stored. Updates are sent at most every stockFlushInterval per bar and ticker.
type stockLane struct {
	// slot is the key's position in the configuration (logs name the key by it).
	slot        int
	url         string
	credentials Credentials
	stocks      *Stocks
	logger      *logging.Logger
	now         func() time.Time

	mu        sync.Mutex
	topics    map[string]*stockTopic
	connected bool
	// announced is the last status sent to subscribers.
	announced string
	epoch     int
	changed   chan struct{}
	// rejectedUntil keeps new symbols off the lane after the provider refused its key.
	rejectedUntil time.Time
}

type stockTopic struct {
	charts  map[string]*stockChart
	tickers map[*laneSubscription]struct{}
	ticker  runningTicker
	// tickerDirty marks an update not sent yet; tickerSeeding a seed that is loading.
	tickerDirty   bool
	tickerSeeding bool
	tickerRetryAt time.Time
}

type stockChart struct {
	plan    stockPlan
	bar     *runningBar
	subs    map[*laneSubscription]struct{}
	dirty   bool
	seeded  bool
	seeding bool
	retryAt time.Time
}

// StockSubscription receives the live updates it was created for, from one lane or (tickers)
// several. Close it when done.
type StockSubscription struct {
	events  chan Event
	parts   []*laneSubscription
	ended   chan struct{}
	endOnce sync.Once
}

// laneSubscription is the part of a subscription one lane serves; it sends to its parent's
// events.
type laneSubscription struct {
	lane     *stockLane
	parent   *StockSubscription
	symbols  []string
	chart    string // symbol of the chart, empty for ticker-only subscriptions
	interval string
	events   chan Event
	once     sync.Once
}

// NewStockHub returns a hub for the provider stream at url with one lane per key. Call Run to
// start it.
func NewStockHub(url string, keys []Credentials, stocks *Stocks, logger *logging.Logger) *StockHub {
	lanes := make([]*stockLane, 0, len(keys))
	for i, key := range keys {
		lanes = append(lanes, &stockLane{
			slot: i + 1, url: url, credentials: key, stocks: stocks, logger: logger, now: time.Now,
			topics: make(map[string]*stockTopic), changed: make(chan struct{}, 1),
		})
	}
	return &StockHub{lanes: lanes, stocks: stocks}
}

func newStockSubscription() *StockSubscription {
	return &StockSubscription{events: make(chan Event, subscriberBufferSize), ended: make(chan struct{})}
}

// SubscribeChart follows the forming bar of symbol at interval and its ticker. It fails with
// ErrTooManyStreams when no lane has room (PollChart serves the chart then).
func (h *StockHub) SubscribeChart(symbol string, interval Interval) (*StockSubscription, error) {
	plan, ok := stockPlanFor(interval)
	if !ok {
		return nil, ErrUnsupportedInterval
	}
	h.route.Lock()
	defer h.route.Unlock()
	subscription := newStockSubscription()
	for _, lane := range h.usableLanes([]string{symbol}) {
		if part, ok := lane.subscribeChart(symbol, plan, interval.Code, subscription); ok {
			subscription.parts = []*laneSubscription{part}
			return subscription, nil
		}
	}
	return nil, ErrTooManyStreams
}

// SubscribeTickers follows the day statistics of symbols, as far as the lanes' symbol limits
// allow: ticker-only symbols take at most stockTickerSlots of a lane, so a long watchlist leaves
// room for charts. The symbols that do not fit are returned as rest (PollTickers serves them); the
// subscription is nil when none fits.
func (h *StockHub) SubscribeTickers(symbols []string) (*StockSubscription, []string) {
	h.route.Lock()
	defer h.route.Unlock()
	subscription := newStockSubscription()
	rest := symbols
	lanes := h.usableLanes(symbols)
	// Symbols a lane streams already stay there; the others fill the lanes in order.
	for _, knownOnly := range []bool{true, false} {
		for _, lane := range lanes {
			if len(rest) == 0 {
				break
			}
			var part *laneSubscription
			part, rest = lane.subscribeTickers(rest, subscription, knownOnly)
			if part != nil {
				subscription.parts = append(subscription.parts, part)
			}
		}
	}
	if len(subscription.parts) == 0 {
		return nil, rest
	}
	return subscription, rest
}

// usableLanes returns the lanes that may take new symbols: those streaming one of symbols already
// first, then the others in key order.
func (h *StockHub) usableLanes(symbols []string) []*stockLane {
	var holding, others []*stockLane
	for _, lane := range h.lanes {
		holds, usable := lane.state(symbols)
		switch {
		case !usable:
		case holds:
			holding = append(holding, lane)
		default:
			others = append(others, lane)
		}
	}
	return append(holding, others...)
}

// PollChart serves a chart the stream has no room for (SubscribeChart failed with
// ErrTooManyStreams) by reading its bar and ticker every few seconds.
func (h *StockHub) PollChart(ctx context.Context, symbol string, interval Interval) *StockPoll {
	return h.stocks.PollChart(ctx, symbol, interval)
}

// PollTickers serves the tickers SubscribeTickers had no room for.
func (h *StockHub) PollTickers(ctx context.Context, symbols []string) *StockPoll {
	return h.stocks.PollTickers(ctx, symbols)
}

// Status returns "closed" outside regular trading hours, else "live" while a lane is connected,
// else "reconnecting".
func (h *StockHub) Status() Event {
	if len(h.lanes) == 0 {
		return Event{Kind: EventStatus, Status: StatusReconnecting}
	}
	for _, lane := range h.lanes {
		if status := lane.Status(); status.Status == StatusLive {
			return status
		}
	}
	return h.lanes[0].Status()
}

// Run keeps the lanes' provider connections open while someone watches their stocks during
// regular trading hours, until ctx ends.
func (h *StockHub) Run(ctx context.Context) {
	var lanes sync.WaitGroup
	for _, lane := range h.lanes {
		lanes.Go(func() { lane.Run(ctx) })
	}
	lanes.Wait()
}

// Events returns the channel on which the subscription receives updates.
func (s *StockSubscription) Events() <-chan Event {
	return s.events
}

// Done is closed when the provider refused the key of a lane serving the subscription: the
// stream should end, so that the browser reconnects and lands on another lane.
func (s *StockSubscription) Done() <-chan struct{} {
	return s.ended
}

func (s *StockSubscription) end() {
	s.endOnce.Do(func() { close(s.ended) })
}

// Status returns the status of the first lane serving the subscription that is not live, else
// "live" (or "closed" outside regular trading hours).
func (s *StockSubscription) Status() Event {
	for _, part := range s.parts {
		if status := part.lane.Status(); status.Status != StatusLive {
			return status
		}
	}
	return s.parts[0].lane.Status()
}

// Close ends the subscription; symbols nobody watches anymore are unsubscribed at once.
func (s *StockSubscription) Close() {
	for _, part := range s.parts {
		part.close()
	}
}

// state reports whether the lane streams one of symbols and whether it may take new ones.
func (h *stockLane) state(symbols []string) (holds, usable bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.now().Before(h.rejectedUntil) {
		return false, false
	}
	for _, symbol := range symbols {
		if h.topics[symbol] != nil {
			return true, true
		}
	}
	return false, true
}

// subscribeChart adds a chart subscription when symbol fits into the lane's symbol limit.
func (h *stockLane) subscribeChart(symbol string, plan stockPlan, code string, parent *StockSubscription) (*laneSubscription, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.roomFor([]string{symbol}) {
		return nil, false
	}
	part := h.newSubscription([]string{symbol}, parent)
	part.chart, part.interval = symbol, code
	topic := h.topic(symbol)
	chart := topic.charts[code]
	if chart == nil {
		chart = &stockChart{plan: plan, bar: newRunningBar(), subs: make(map[*laneSubscription]struct{})}
		topic.charts[code] = chart
	}
	chart.subs[part] = struct{}{}
	h.signalChange()
	return part, true
}

// subscribeTickers takes the symbols the lane streams already and, unless knownOnly, new ones
// while its ticker slots last. The others are returned as rest, in their order.
func (h *stockLane) subscribeTickers(symbols []string, parent *StockSubscription, knownOnly bool) (*laneSubscription, []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var live, rest []string
	added := make(map[string]bool)
	for _, symbol := range symbols {
		switch {
		case h.topics[symbol] != nil || added[symbol]:
			live = append(live, symbol)
		case !knownOnly && len(h.topics)+len(added) < stockTickerSlots:
			added[symbol] = true
			live = append(live, symbol)
		default:
			rest = append(rest, symbol)
		}
	}
	if len(live) == 0 {
		return nil, rest
	}
	part := h.newSubscription(live, parent)
	h.signalChange()
	return part, rest
}

// newSubscription registers a ticker subscription for symbols. Callers hold h.mu.
func (h *stockLane) newSubscription(symbols []string, parent *StockSubscription) *laneSubscription {
	part := &laneSubscription{lane: h, parent: parent, symbols: symbols, events: parent.events}
	for _, symbol := range symbols {
		h.topic(symbol).tickers[part] = struct{}{}
	}
	return part
}

// roomFor reports whether symbols fit into the provider's symbol limit. Callers hold h.mu.
func (h *stockLane) roomFor(symbols []string) bool {
	added := 0
	for _, symbol := range symbols {
		if h.topics[symbol] == nil {
			added++
		}
	}
	return len(h.topics)+added <= maxAlpacaSymbols
}

func (h *stockLane) topic(symbol string) *stockTopic {
	topic := h.topics[symbol]
	if topic == nil {
		topic = &stockTopic{charts: make(map[string]*stockChart), tickers: make(map[*laneSubscription]struct{})}
		h.topics[symbol] = topic
	}
	return topic
}

// close removes the part from its lane; symbols nobody watches anymore are unsubscribed at once.
func (s *laneSubscription) close() {
	s.once.Do(func() {
		h := s.lane
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, symbol := range s.symbols {
			topic := h.topics[symbol]
			if topic == nil {
				continue
			}
			delete(topic.tickers, s)
			if chart := topic.charts[s.interval]; chart != nil && s.chart == symbol {
				delete(chart.subs, s)
				if len(chart.subs) == 0 {
					delete(topic.charts, s.interval)
				}
			}
			if len(topic.tickers) == 0 && len(topic.charts) == 0 {
				delete(h.topics, symbol)
			}
		}
		h.signalChange()
	})
}

// Status returns "closed" outside regular trading hours, else "live" or "reconnecting".
func (h *stockLane) Status() Event {
	h.mu.Lock()
	connected := h.connected
	h.mu.Unlock()
	return h.statusEvent(connected)
}

func (h *stockLane) statusEvent(connected bool) Event {
	now := h.now()
	switch {
	case !MarketOpen(now):
		return Event{Kind: EventStatus, Status: StatusClosed, NextOpen: NextMarketOpen(now).Unix()}
	case connected:
		return Event{Kind: EventStatus, Status: StatusLive}
	default:
		return Event{Kind: EventStatus, Status: StatusReconnecting}
	}
}

func (h *stockLane) signalChange() {
	select {
	case h.changed <- struct{}{}:
	default:
	}
}

// Run keeps the provider connection open while someone watches a stock of the lane during regular
// trading hours, until ctx ends.
func (h *stockLane) Run(ctx context.Context) {
	delay := minReconnectDelay
	for {
		if !h.waitForSession(ctx) {
			return
		}
		startedAt := time.Now()
		err := h.session(ctx)
		h.setConnected(false)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			delay = minReconnectDelay // closed on purpose: market closed or nobody watches
			continue
		}
		wait := delay
		if errors.Is(err, errStreamRejected) {
			wait = stockRejectedDelay
			h.reject(wait)
		}
		h.logger.Warn(ctx, eventStockStreamLost, "stock stream disconnected; reconnecting",
			slog.Int("key_slot", h.slot), slog.String("error", err.Error()), slog.Duration("retry_in", wait))
		if time.Since(startedAt) > maxReconnectDelay {
			delay = minReconnectDelay
		}
		if !sleep(ctx, wait) {
			return
		}
		delay = min(delay*2, maxReconnectDelay)
	}
}

// reject keeps new symbols off the lane for d and ends its subscriptions, so that their streams
// reconnect on another lane (or are polled when none has room).
func (h *stockLane) reject(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.rejectedUntil = h.now().Add(d)
	for _, topic := range h.topics {
		for part := range topic.tickers {
			part.parent.end()
		}
	}
}

// waitForSession blocks until someone watches a stock while the market is open.
func (h *stockLane) waitForSession(ctx context.Context) bool {
	for {
		now := h.now()
		wanted := h.topicCount() > 0
		open := MarketOpen(now)
		if wanted && open {
			return true
		}
		var wake <-chan time.Time
		var timer *time.Timer
		if wanted {
			h.announce(h.statusEvent(false))
			timer = time.NewTimer(min(NextMarketOpen(now).Sub(now), maxClosedWait))
			wake = timer.C
		}
		select {
		case <-ctx.Done():
			stopTimer(timer)
			return false
		case <-h.changed:
		case <-wake:
		}
		stopTimer(timer)
	}
}

func stopTimer(timer *time.Timer) {
	if timer != nil {
		timer.Stop()
	}
}

// session runs one connection until it fails, the session closes, nobody watches or ctx ends.
func (h *stockLane) session(ctx context.Context) error {
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	conn, _, err := websocket.Dial(dialCtx, h.url, nil)
	cancel()
	if err != nil {
		return fmt.Errorf("dial stock stream: %w", err)
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(maxUpstreamMessageSize)
	if err := h.authenticate(ctx, conn); err != nil {
		return err
	}

	sessionCtx, stop := context.WithCancel(ctx)
	defer stop()
	h.mu.Lock()
	h.epoch++
	for _, topic := range h.topics {
		resetTopic(topic)
	}
	h.mu.Unlock()
	readErr := make(chan error, 1)
	go func() { readErr <- h.readLoop(sessionCtx, conn) }()
	h.setConnected(true)
	h.logger.Info(ctx, eventStockStreamConnected, "stock stream connected", slog.Int("key_slot", h.slot))
	return h.syncLoop(sessionCtx, conn, readErr)
}

// resetTopic forgets what the previous connection built: trades were missed in between.
func resetTopic(topic *stockTopic) {
	topic.ticker.seeded = false
	topic.tickerSeeding, topic.tickerDirty, topic.tickerRetryAt = false, false, time.Time{}
	for _, chart := range topic.charts {
		chart.bar = newRunningBar()
		chart.seeded, chart.seeding, chart.dirty, chart.retryAt = false, false, false, time.Time{}
	}
}

// authenticate reads the greeting, sends the credentials and waits for the confirmation.
func (h *stockLane) authenticate(ctx context.Context, conn *websocket.Conn) error {
	handshakeCtx, cancel := context.WithTimeout(ctx, stockHandshakeLimit)
	defer cancel()
	if _, err := h.expectControl(handshakeCtx, conn, "connected"); err != nil {
		return err
	}
	// The message carries the secret: it is written to the connection only, never logged.
	message, err := json.Marshal(map[string]string{"action": "auth", "key": h.credentials.KeyID, "secret": h.credentials.SecretKey})
	if err != nil {
		return fmt.Errorf("encode stock stream auth: %w", err)
	}
	if err := conn.Write(handshakeCtx, websocket.MessageText, message); err != nil {
		return fmt.Errorf("send stock stream auth: %w", err)
	}
	_, err = h.expectControl(handshakeCtx, conn, "authenticated")
	return err
}

// expectControl reads one message and checks that it is the success message msg.
func (h *stockLane) expectControl(ctx context.Context, conn *websocket.Conn, msg string) (bool, error) {
	_, data, err := conn.Read(ctx)
	if err != nil {
		return false, fmt.Errorf("read stock stream handshake: %w", err)
	}
	var messages []struct {
		Type string `json:"T"`
		Msg  string `json:"msg"`
		Code int    `json:"code"`
	}
	if err := json.Unmarshal(data, &messages); err != nil || len(messages) == 0 {
		return false, fmt.Errorf("%w: unreadable handshake message", ErrInvalidResponse)
	}
	first := messages[0]
	if first.Type == "error" {
		// The provider's codes and texts are fixed strings such as 402 "auth failed".
		return false, fmt.Errorf("%w: code %d (%s)", errStreamRejected, first.Code, first.Msg)
	}
	if first.Type != "success" || first.Msg != msg {
		return false, fmt.Errorf("%w: unexpected handshake message %q", ErrInvalidResponse, first.Msg)
	}
	return true, nil
}

// syncLoop keeps the subscriptions in line with the watched symbols, sends the collected
// updates, seeds new bars and ends the connection when the session closes.
func (h *stockLane) syncLoop(ctx context.Context, conn *websocket.Conn, readErr <-chan error) error {
	trades, bars := make(map[string]bool), make(map[string]bool)
	flush := time.NewTicker(stockFlushInterval)
	defer flush.Stop()
	closeAt, open := MarketClose(h.now())
	if !open {
		_ = conn.Close(websocket.StatusNormalClosure, "market closed")
		return nil
	}
	sessionEnd := time.NewTimer(closeAt.Sub(h.now()))
	defer sessionEnd.Stop()
	for {
		wantTrades, wantBars := h.wanted()
		if len(wantTrades) == 0 {
			_ = conn.Close(websocket.StatusNormalClosure, "no symbols watched")
			return nil
		}
		addTrades, removeTrades := diffStreams(trades, wantTrades)
		addBars, removeBars := diffStreams(bars, wantBars)
		if err := sendStockAction(ctx, conn, "subscribe", addTrades, addBars); err != nil {
			return err
		}
		if err := sendStockAction(ctx, conn, "unsubscribe", removeTrades, removeBars); err != nil {
			return err
		}
		trades, bars = wantTrades, wantBars
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-readErr:
			return err
		case <-h.changed:
		case <-flush.C:
			h.flush()
			h.startSeeds(ctx)
		case <-sessionEnd.C:
			_ = conn.Close(websocket.StatusNormalClosure, "market closed")
			return nil
		}
	}
}

func sendStockAction(ctx context.Context, conn *websocket.Conn, action string, trades, bars []string) error {
	if len(trades) == 0 && len(bars) == 0 {
		return nil
	}
	slices.Sort(trades)
	slices.Sort(bars)
	message, err := json.Marshal(map[string]any{"action": action, "trades": nonNil(trades), "bars": nonNil(bars)})
	if err != nil {
		return fmt.Errorf("encode %s: %w", action, err)
	}
	writeCtx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	if err := conn.Write(writeCtx, websocket.MessageText, message); err != nil {
		return fmt.Errorf("send %s: %w", action, err)
	}
	return nil
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// wanted returns the symbols whose trades and whose minute bars are needed.
func (h *stockLane) wanted() (trades, bars map[string]bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	trades, bars = make(map[string]bool, len(h.topics)), make(map[string]bool)
	for symbol, topic := range h.topics {
		trades[symbol] = true
		if len(topic.charts) > 0 {
			bars[symbol] = true
		}
	}
	return trades, bars
}

func (h *stockLane) topicCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.topics)
}

// readLoop reads provider messages until the connection fails.
func (h *stockLane) readLoop(ctx context.Context, conn *websocket.Conn) error {
	for {
		readCtx, cancel := context.WithTimeout(ctx, readIdleTimeout)
		_, data, err := conn.Read(readCtx)
		cancel()
		if err != nil {
			return fmt.Errorf("read stock stream: %w", err)
		}
		h.dispatch(ctx, data)
	}
}

// dispatch handles one provider message: an array of trades, bars and control messages.
func (h *stockLane) dispatch(ctx context.Context, data []byte) {
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err != nil {
		h.logger.Warn(ctx, eventStreamMalformed, "unreadable stock stream message", slog.String("error", err.Error()))
		return
	}
	for _, item := range items {
		if err := h.handleItem(ctx, item); err != nil {
			h.logger.Warn(ctx, eventStreamMalformed, "unexpected stock stream payload", slog.String("error", err.Error()))
		}
	}
}

// Trades and bars carry keys that differ only in case ("T" type and "t" time, "S" symbol and
// "s" size), so they are read through exact-key maps (see exactKeys).
func (h *stockLane) handleItem(ctx context.Context, item json.RawMessage) error {
	fields, err := exactKeys(item)
	if err != nil {
		return err
	}
	var kind string
	if err := decodeKeys(fields, map[string]any{"T": &kind}); err != nil {
		return err
	}
	switch kind {
	case "t":
		var symbol, stamp string
		var price, size float64
		if err := decodeKeys(fields, map[string]any{"S": &symbol, "t": &stamp, "p": &price, "s": &size}); err != nil {
			return err
		}
		at, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil || price <= 0 || size < 0 {
			return fmt.Errorf("invalid trade of %s", symbol)
		}
		h.onTrade(symbol, at, price, size)
	case "b":
		var symbol, stamp string
		var bar Candle
		if err := decodeKeys(fields, map[string]any{
			"S": &symbol, "t": &stamp, "o": &bar.Open, "h": &bar.High, "l": &bar.Low, "c": &bar.Close, "v": &bar.Volume,
		}); err != nil {
			return err
		}
		start, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil {
			return fmt.Errorf("invalid bar of %s", symbol)
		}
		bar.Time = start.Unix()
		h.onMinuteBar(symbol, bar)
	case "error":
		var code int
		var msg string
		_ = decodeKeys(fields, map[string]any{"code": &code, "msg": &msg})
		h.logger.Warn(ctx, eventStockStreamError, "stock stream reported an error", slog.Int("code", code), slog.String("message", msg))
	}
	// "success" and "subscription" confirmations need no action.
	return nil
}

func (h *stockLane) onTrade(symbol string, at time.Time, price, size float64) {
	if !MarketOpen(at) {
		return // extended-hours trade: charts show regular hours only
	}
	minute := at.Truncate(time.Minute).Unix()
	h.mu.Lock()
	defer h.mu.Unlock()
	topic := h.topics[symbol]
	if topic == nil {
		return
	}
	for _, chart := range topic.charts {
		if bucket, ok := chart.plan.bucket(at); ok && chart.bar.trade(bucket, minute, price, size) {
			chart.dirty = true
		}
	}
	if topic.ticker.trade(at, price, size) {
		topic.tickerDirty = true
	}
}

func (h *stockLane) onMinuteBar(symbol string, bar Candle) {
	start := time.Unix(bar.Time, 0)
	if !MarketOpen(start) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	topic := h.topics[symbol]
	if topic == nil {
		return
	}
	for _, chart := range topic.charts {
		if bucket, ok := chart.plan.bucket(start); ok && chart.bar.minuteBar(bucket, bar) {
			chart.dirty = true
		}
	}
}

// flush sends the bars and tickers that changed since the last flush.
func (h *stockLane) flush() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for symbol, topic := range h.topics {
		for code, chart := range topic.charts {
			if !chart.dirty {
				continue
			}
			chart.dirty = false
			bar, ok := chart.bar.current()
			if !ok {
				continue
			}
			event := Event{Kind: EventCandle, Candle: CandleUpdate{Symbol: symbol, Interval: code, Candle: bar}}
			for subscription := range chart.subs {
				offer(subscription.events, event)
			}
		}
		if topic.tickerDirty {
			topic.tickerDirty = false
			event := Event{Kind: EventTicker, Ticker: topic.ticker.ticker}
			for subscription := range topic.tickers {
				offer(subscription.events, event)
			}
		}
	}
}

// offer hands event over without blocking; a full buffer drops it (the next carries the full
// current state again).
func offer(events chan Event, event Event) {
	select {
	case events <- event:
	default:
	}
}

// startSeeds loads the completed part of new bars and the day statistics of new tickers.
func (h *stockLane) startSeeds(ctx context.Context) {
	now := h.now()
	h.mu.Lock()
	defer h.mu.Unlock()
	epoch := h.epoch
	for symbol, topic := range h.topics {
		if !topic.ticker.seeded && !topic.tickerSeeding && !now.Before(topic.tickerRetryAt) {
			topic.tickerSeeding = true
			go h.seedTicker(ctx, epoch, symbol, topic)
		}
		for _, chart := range topic.charts {
			if !chart.seeded && !chart.seeding && !now.Before(chart.retryAt) {
				chart.seeding = true
				go h.seedChart(ctx, epoch, symbol, chart)
			}
		}
	}
}

func (h *stockLane) seedChart(ctx context.Context, epoch int, symbol string, chart *stockChart) {
	seed, err := h.stocks.formingBar(ctx, symbol, chart.plan, h.now())
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.epoch != epoch {
		return // a newer connection seeds again
	}
	chart.seeding = false
	if err != nil {
		chart.retryAt = h.now().Add(stockSeedRetry)
		if ctx.Err() == nil {
			h.logger.Warn(ctx, eventStockSeedFailed, "forming stock bar could not be loaded; retrying",
				slog.String("error", err.Error()))
		}
		return
	}
	if chart.bar.seedWith(seed) || chart.bar.reliable {
		chart.seeded = true
		chart.dirty = true
	}
}

func (h *stockLane) seedTicker(ctx context.Context, epoch int, symbol string, topic *stockTopic) {
	seed, err := h.stocks.dayTicker(ctx, symbol)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.epoch != epoch {
		return
	}
	topic.tickerSeeding = false
	if err != nil {
		topic.tickerRetryAt = h.now().Add(stockSeedRetry)
		return
	}
	topic.ticker.seedWith(seed)
}

// setConnected records the connection state and tells every subscriber.
func (h *stockLane) setConnected(connected bool) {
	h.mu.Lock()
	h.connected = connected
	h.mu.Unlock()
	h.announce(h.statusEvent(connected))
}

// announce sends a status event to every subscriber when the status changed.
func (h *stockLane) announce(event Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.announced == event.Status {
		return
	}
	h.announced = event.Status
	notified := make(map[*laneSubscription]bool)
	for _, topic := range h.topics {
		for subscription := range topic.tickers {
			if !notified[subscription] {
				notified[subscription] = true
				offer(subscription.events, event)
			}
		}
	}
}
