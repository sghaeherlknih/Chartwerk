package market

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"backend/internal/logging"
)

// Stream limits and timings. The provider allows 5 control messages per second and 1024 streams
// per connection; the hub stays well below both.
const (
	maxHubStreams          = 400
	maxStreamsPerMessage   = 100
	subscribeMessageGap    = 300 * time.Millisecond
	subscriberBufferSize   = 64
	dialTimeout            = 10 * time.Second
	writeTimeout           = 5 * time.Second
	readIdleTimeout        = 90 * time.Second
	maxUpstreamMessageSize = 1 << 20
	minReconnectDelay      = time.Second
	maxReconnectDelay      = 30 * time.Second

	eventStreamConnected    = "market.stream_connected"
	eventStreamDisconnected = "market.stream_disconnected"
	eventStreamMalformed    = "market.stream_message_malformed"
)

// Connection states reported to subscribers.
const (
	StatusLive         = "live"
	StatusReconnecting = "reconnecting"
)

// EventKind tells which field of an Event is set.
type EventKind string

const (
	EventCandle EventKind = "candle"
	EventTicker EventKind = "ticker"
	EventStatus EventKind = "status"
)

// Event is one live update delivered to a subscriber.
type Event struct {
	Kind   EventKind
	Candle CandleUpdate
	Ticker Ticker
	Status string
	// NextOpen is the Unix time the market opens next; set with the stock status "closed".
	NextOpen int64
}

// CandleUpdate is the current state of a forming (or just closed) bar.
type CandleUpdate struct {
	Symbol   string `json:"symbol"`
	Interval string `json:"interval"`
	Candle   Candle `json:"candle"`
	Closed   bool   `json:"closed"`
}

// CandleStream and TickerStream return the provider's stream names for a symbol.
func CandleStream(symbol, interval string) string {
	return strings.ToLower(symbol) + "@kline_" + interval
}

func TickerStream(symbol string) string {
	return strings.ToLower(symbol) + "@miniTicker"
}

// Hub keeps one WebSocket connection to the provider and fans its updates out to subscribers.
// It subscribes to a provider stream while at least one subscriber wants it, reconnects with
// exponential backoff, and resubscribes everything after a reconnect.
type Hub struct {
	url    string
	logger *logging.Logger

	mu        sync.Mutex
	topics    map[string]map[*Subscription]struct{}
	connected bool
	changed   chan struct{}
}

// Subscription receives the events of the streams it was created for. Close it when done.
type Subscription struct {
	hub     *Hub
	streams []string
	events  chan Event
	once    sync.Once
}

// NewHub returns a hub for the provider's combined-stream endpoint at url. Call Run to start it.
func NewHub(url string, logger *logging.Logger) *Hub {
	return &Hub{
		url:     url,
		logger:  logger,
		topics:  make(map[string]map[*Subscription]struct{}),
		changed: make(chan struct{}, 1),
	}
}

// Subscribe registers interest in streams. It fails with ErrTooManyStreams when the hub would
// exceed its stream limit.
func (h *Hub) Subscribe(streams ...string) (*Subscription, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	added := 0
	for _, stream := range streams {
		if _, exists := h.topics[stream]; !exists {
			added++
		}
	}
	if len(h.topics)+added > maxHubStreams {
		return nil, ErrTooManyStreams
	}
	subscription := &Subscription{hub: h, streams: streams, events: make(chan Event, subscriberBufferSize)}
	for _, stream := range streams {
		if h.topics[stream] == nil {
			h.topics[stream] = make(map[*Subscription]struct{})
		}
		h.topics[stream][subscription] = struct{}{}
	}
	h.signalChange()
	return subscription, nil
}

// Status returns the current connection state.
func (h *Hub) Status() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.connected {
		return StatusLive
	}
	return StatusReconnecting
}

// Events returns the channel on which the subscription receives updates.
func (s *Subscription) Events() <-chan Event {
	return s.events
}

// Close ends the subscription; streams nobody else wants are unsubscribed upstream.
func (s *Subscription) Close() {
	s.once.Do(func() {
		h := s.hub
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, stream := range s.streams {
			delete(h.topics[stream], s)
			if len(h.topics[stream]) == 0 {
				delete(h.topics, stream)
			}
		}
		h.signalChange()
	})
}

// signalChange wakes the connection loop. Callers must hold h.mu.
func (h *Hub) signalChange() {
	select {
	case h.changed <- struct{}{}:
	default:
	}
}

// Run maintains the provider connection until ctx ends. It only connects while at least one
// stream is wanted.
func (h *Hub) Run(ctx context.Context) {
	delay := minReconnectDelay
	for {
		if !h.waitForTopics(ctx) {
			return
		}
		startedAt := time.Now()
		err := h.session(ctx)
		h.setConnected(false)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			delay = minReconnectDelay // closed on purpose because no stream is wanted
			continue
		}
		h.logger.Warn(ctx, eventStreamDisconnected, "market stream disconnected; reconnecting", slog.String("url", h.url),
			slog.String("error", errorText(err)), slog.Duration("retry_in", delay))
		if time.Since(startedAt) > maxReconnectDelay {
			delay = minReconnectDelay // the connection was healthy for a while: start over
		}
		if !sleep(ctx, delay) {
			return
		}
		delay = min(delay*2, maxReconnectDelay)
	}
}

// waitForTopics blocks until a stream is wanted or ctx ends.
func (h *Hub) waitForTopics(ctx context.Context) bool {
	for {
		if h.topicCount() > 0 {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-h.changed:
		}
	}
}

// session runs one provider connection until it fails, ctx ends, or no stream is wanted anymore.
func (h *Hub) session(ctx context.Context) error {
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	conn, _, err := websocket.Dial(dialCtx, h.url, nil)
	cancel()
	if err != nil {
		return fmt.Errorf("dial provider stream: %w", err)
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(maxUpstreamMessageSize)

	sessionCtx, stop := context.WithCancel(ctx)
	defer stop()
	readErr := make(chan error, 1)
	go func() { readErr <- h.readLoop(sessionCtx, conn) }()

	h.setConnected(true)
	h.logger.Info(ctx, eventStreamConnected, "market stream connected", slog.String("url", h.url))
	return h.syncLoop(sessionCtx, conn, readErr)
}

// syncLoop keeps the provider's subscriptions in line with the wanted streams.
func (h *Hub) syncLoop(ctx context.Context, conn *websocket.Conn, readErr <-chan error) error {
	subscribed := make(map[string]bool)
	requestID := 0
	for {
		wanted := h.wantedStreams()
		if len(wanted) == 0 {
			// A failed close handshake does not matter here: the connection is discarded anyway.
			_ = conn.Close(websocket.StatusNormalClosure, "no streams wanted")
			return nil
		}
		toAdd, toRemove := diffStreams(subscribed, wanted)
		if err := h.sendBatches(ctx, conn, "SUBSCRIBE", toAdd, &requestID); err != nil {
			return err
		}
		if err := h.sendBatches(ctx, conn, "UNSUBSCRIBE", toRemove, &requestID); err != nil {
			return err
		}
		for _, stream := range toAdd {
			subscribed[stream] = true
		}
		for _, stream := range toRemove {
			delete(subscribed, stream)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-readErr:
			return err
		case <-h.changed:
		}
	}
}

// sendBatches sends method for streams in batches, pausing between messages to respect the
// provider's control-message limit.
func (h *Hub) sendBatches(ctx context.Context, conn *websocket.Conn, method string, streams []string, requestID *int) error {
	for start := 0; start < len(streams); start += maxStreamsPerMessage {
		batch := streams[start:min(start+maxStreamsPerMessage, len(streams))]
		*requestID++
		message, err := json.Marshal(map[string]any{"method": method, "params": batch, "id": *requestID})
		if err != nil {
			return fmt.Errorf("encode %s: %w", method, err)
		}
		writeCtx, cancel := context.WithTimeout(ctx, writeTimeout)
		err = conn.Write(writeCtx, websocket.MessageText, message)
		cancel()
		if err != nil {
			return fmt.Errorf("send %s: %w", method, err)
		}
		if !sleep(ctx, subscribeMessageGap) {
			return ctx.Err()
		}
	}
	return nil
}

// readLoop reads provider messages and dispatches them until the connection fails.
func (h *Hub) readLoop(ctx context.Context, conn *websocket.Conn) error {
	for {
		readCtx, cancel := context.WithTimeout(ctx, readIdleTimeout)
		_, data, err := conn.Read(readCtx)
		cancel()
		if err != nil {
			return fmt.Errorf("read provider stream: %w", err)
		}
		h.dispatch(ctx, data)
	}
}

// providerMessage is the combined-stream envelope; subscription acknowledgements have no stream.
type providerMessage struct {
	Stream string          `json:"stream"`
	Data   json.RawMessage `json:"data"`
}

func (h *Hub) dispatch(ctx context.Context, data []byte) {
	var message providerMessage
	if err := json.Unmarshal(data, &message); err != nil {
		h.logger.Warn(ctx, eventStreamMalformed, "unreadable market stream message", slog.String("error", err.Error()))
		return
	}
	if message.Stream == "" {
		return
	}
	event, err := parseStreamEvent(message.Stream, message.Data)
	if err != nil {
		h.logger.Warn(ctx, eventStreamMalformed, "unexpected market stream payload",
			slog.String("stream", message.Stream), slog.String("error", err.Error()))
		return
	}
	h.deliver(message.Stream, event)
}

// deliver hands event to every subscriber of stream without blocking. A subscriber whose buffer
// is full misses this update; the next one carries the full current state again.
func (h *Hub) deliver(stream string, event Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for subscription := range h.topics[stream] {
		select {
		case subscription.events <- event:
		default:
		}
	}
}

func (h *Hub) setConnected(connected bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.connected == connected {
		return
	}
	h.connected = connected
	status := StatusReconnecting
	if connected {
		status = StatusLive
	}
	notified := make(map[*Subscription]bool)
	for _, subscribers := range h.topics {
		for subscription := range subscribers {
			if notified[subscription] {
				continue
			}
			notified[subscription] = true
			select {
			case subscription.events <- Event{Kind: EventStatus, Status: status}:
			default:
			}
		}
	}
}

func (h *Hub) topicCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.topics)
}

func (h *Hub) wantedStreams() map[string]bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	wanted := make(map[string]bool, len(h.topics))
	for stream := range h.topics {
		wanted[stream] = true
	}
	return wanted
}

func diffStreams(subscribed, wanted map[string]bool) (toAdd, toRemove []string) {
	for stream := range wanted {
		if !subscribed[stream] {
			toAdd = append(toAdd, stream)
		}
	}
	for stream := range subscribed {
		if !wanted[stream] {
			toRemove = append(toRemove, stream)
		}
	}
	return toAdd, toRemove
}

// parseStreamEvent decodes a kline or mini-ticker payload.
func parseStreamEvent(stream string, data json.RawMessage) (Event, error) {
	switch {
	case strings.Contains(stream, "@kline_"):
		return parseKlineEvent(data)
	case strings.HasSuffix(stream, "@miniTicker"):
		return parseTickerEvent(data)
	}
	return Event{}, errors.New("unknown stream type")
}

// The provider's stream payloads use single-letter keys that differ only in case ("l" is the low
// price, "L" the last trade id; "v" and "V", "t" and "T" likewise). encoding/json matches keys
// case-insensitively, so the payloads are read through exact-key maps instead of structs.

func parseKlineEvent(data json.RawMessage) (Event, error) {
	payload, err := exactKeys(data)
	if err != nil {
		return Event{}, fmt.Errorf("decode kline: %w", err)
	}
	kline, err := exactKeys(payload["k"])
	if err != nil {
		return Event{}, fmt.Errorf("decode kline body: %w", err)
	}
	var symbol, interval string
	var openTime int64
	var closed bool
	if err := decodeKeys(payload, map[string]any{"s": &symbol}); err != nil {
		return Event{}, err
	}
	if err := decodeKeys(kline, map[string]any{"t": &openTime, "i": &interval, "x": &closed}); err != nil {
		return Event{}, err
	}
	values, err := floatKeys(kline, "o", "h", "l", "c", "v", "V")
	if err != nil {
		return Event{}, err
	}
	return Event{Kind: EventCandle, Candle: CandleUpdate{
		Symbol:   symbol,
		Interval: interval,
		Candle:   Candle{Time: openTime / 1000, Open: values[0], High: values[1], Low: values[2], Close: values[3], Volume: values[4], BuyVolume: &values[5]},
		Closed:   closed,
	}}, nil
}

func parseTickerEvent(data json.RawMessage) (Event, error) {
	payload, err := exactKeys(data)
	if err != nil {
		return Event{}, fmt.Errorf("decode mini ticker: %w", err)
	}
	var symbol string
	if err := decodeKeys(payload, map[string]any{"s": &symbol}); err != nil {
		return Event{}, err
	}
	values, err := floatKeys(payload, "c", "o", "h", "l", "v", "q")
	if err != nil {
		return Event{}, err
	}
	change := 0.0
	if values[1] != 0 {
		change = (values[0] - values[1]) / values[1] * 100
	}
	return Event{Kind: EventTicker, Ticker: Ticker{
		Symbol: symbol, LastPrice: values[0], OpenPrice: values[1], HighPrice: values[2], LowPrice: values[3],
		Volume: values[4], QuoteVolume: values[5], ChangePercent: change,
	}}, nil
}

// exactKeys decodes a JSON object into its raw values, keyed exactly as sent.
func exactKeys(data json.RawMessage) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, errors.New("payload is not an object")
	}
	return fields, nil
}

// decodeKeys decodes each listed key into its target; every key must be present.
// Targets are `any` because each key has its own type.
func decodeKeys(fields map[string]json.RawMessage, targets map[string]any) error {
	for key, target := range targets {
		raw, ok := fields[key]
		if !ok {
			return fmt.Errorf("missing field %q", key)
		}
		if err := json.Unmarshal(raw, target); err != nil {
			return fmt.Errorf("field %q: %w", key, err)
		}
	}
	return nil
}

// floatKeys reads decimal strings stored under keys, in the given order.
func floatKeys(fields map[string]json.RawMessage, keys ...string) ([]float64, error) {
	texts := make([]string, len(keys))
	for i, key := range keys {
		if err := decodeKeys(fields, map[string]any{key: &texts[i]}); err != nil {
			return nil, err
		}
	}
	return parseFloats(texts...)
}

// sleep waits for d or until ctx ends; it reports whether the full time passed.
func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
