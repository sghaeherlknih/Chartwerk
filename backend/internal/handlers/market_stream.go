package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"backend/internal/apierror"
	"backend/internal/market"
	"backend/internal/security"
)

// Live stream limits. Every stream ends after maxStreamDuration so the browser reconnects and
// the session is checked again (a disabled account loses live data within that time).
const (
	maxStreamsPerUser  = 12
	maxStreamsTotal    = 300
	maxStreamDuration  = 15 * time.Minute
	streamHeartbeat    = 15 * time.Second
	streamWriteTimeout = 10 * time.Second
	streamRetryMillis  = 3000

	eventStreamWriteFailed = "market.client_stream_write_failed"
	eventStreamSeedFailed  = "market.stream_seed_failed"
)

// streamLimiter bounds how many live streams are open per user and in total.
type streamLimiter struct {
	mu         sync.Mutex
	perUser    map[string]int
	total      int
	maxPerUser int
	maxTotal   int
}

func newStreamLimiter() *streamLimiter {
	return newStreamLimiterWith(maxStreamsPerUser, maxStreamsTotal)
}

func newStreamLimiterWith(maxPerUser, maxTotal int) *streamLimiter {
	return &streamLimiter{perUser: make(map[string]int), maxPerUser: maxPerUser, maxTotal: maxTotal}
}

func (l *streamLimiter) acquire(userID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.total >= l.maxTotal || l.perUser[userID] >= l.maxPerUser {
		return false
	}
	l.perUser[userID]++
	l.total++
	return true
}

func (l *streamLimiter) release(userID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.perUser[userID]--
	if l.perUser[userID] <= 0 {
		delete(l.perUser, userID)
	}
	l.total--
}

// Stream sends live candle and ticker updates of one symbol as Server-Sent Events.
//
// Events: "status" ({"state":"live"|"reconnecting"}, for stocks also "closed" with "nextOpen"),
// "candle" (the forming bar) and "ticker" (24h or day statistics). The browser's EventSource
// reconnects on its own after the stream ends.
func (h *MarketHandler) Stream(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
		return
	}
	symbol := strings.ToUpper(r.URL.Query().Get(fieldSymbol))
	interval := r.URL.Query().Get(fieldInterval)
	if issues := validateSymbolAndInterval(symbol, interval); len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	info, err := h.markets.Symbol(r.Context(), symbol)
	if err != nil {
		h.writeMarketError(w, r, "stream symbol", err)
		return
	}
	parsed, _ := market.ParseInterval(interval) // validated above
	if info.AssetClass == market.AssetClassStock && (h.stockHub == nil || !market.StockIntervalSupported(parsed)) {
		h.writeMarketError(w, r, "stream symbol", market.ErrUnsupportedInterval)
		return
	}
	if info.AssetClass == market.AssetClassCommodity && (h.commodityHub == nil || !market.CommodityIntervalSupported(parsed)) {
		h.writeMarketError(w, r, "stream symbol", market.ErrUnsupportedInterval)
		return
	}
	if !h.streams.acquire(principal.UserID) {
		h.writeMarketError(w, r, "open stream", market.ErrTooManyStreams)
		return
	}
	defer h.streams.release(principal.UserID)

	if info.AssetClass == market.AssetClassStock {
		h.streamStock(w, r, symbol, parsed)
		return
	}
	live := h.liveOf(info.AssetClass)
	subscription, err := live.hub.Subscribe(market.CandleStream(symbol, parsed.Base), market.TickerStream(symbol))
	if err != nil {
		h.writeMarketError(w, r, "subscribe stream", err)
		return
	}
	defer subscription.Close()

	filter := passThrough
	if parsed.Aggregated() {
		// Seeded after subscribing, so no base update between seed and stream is lost.
		filter = h.aggregatingFilter(r, live, symbol, parsed)
	}
	if err := h.pump(w, r, subscription, filter, hubStatus(live.hub)); err != nil {
		h.logger.Info(r.Context(), eventStreamWriteFailed, "live stream ended by a write error",
			slog.String("error", err.Error()))
	}
}

// streamStock sends the live bar and day statistics of a stock. The stock hub builds the bar
// itself (from the loaded minutes, minute bars and trades) and sends at most four updates a
// second; outside regular trading hours the stream only reports "closed". When the provider's
// live symbol limit is reached, the bar and ticker are read every few seconds instead and the
// stream reports "limited".
func (h *MarketHandler) streamStock(w http.ResponseWriter, r *http.Request, symbol string, interval market.Interval) {
	subscription, err := h.stockHub.SubscribeChart(symbol, interval)
	if errors.Is(err, market.ErrTooManyStreams) {
		poll := h.stockHub.PollChart(r.Context(), symbol, interval)
		if err := h.pump(w, r, poll, passThrough, poll.Status()); err != nil {
			h.logger.Info(r.Context(), eventStreamWriteFailed, "live stream ended by a write error",
				slog.String("error", err.Error()))
		}
		return
	}
	if err != nil {
		h.writeMarketError(w, r, "subscribe stock stream", err)
		return
	}
	defer subscription.Close()
	if err := h.pump(w, r, subscription, passThrough, subscription.Status()); err != nil {
		h.logger.Info(r.Context(), eventStreamWriteFailed, "live stream ended by a write error",
			slog.String("error", err.Error()))
	}
}

func (h *MarketHandler) cryptoStatus() market.Event {
	return hubStatus(h.hub)
}

func hubStatus(hub *market.Hub) market.Event {
	return market.Event{Kind: market.EventStatus, Status: hub.Status()}
}

// binanceLive is a source of live data in the crypto provider's stream format: the crypto pairs,
// or the commodity contracts on the futures provider.
type binanceLive struct {
	service *market.Service
	hub     *market.Hub
}

// liveOf returns the live source of a crypto pair or commodity contract.
func (h *MarketHandler) liveOf(assetClass string) binanceLive {
	if assetClass == market.AssetClassCommodity {
		return binanceLive{service: h.commodities, hub: h.commodityHub}
	}
	return binanceLive{service: h.market, hub: h.hub}
}

// liveFeed is a source of live events: a crypto hub or stock hub subscription.
type liveFeed interface {
	Events() <-chan market.Event
}

// eventFilter turns a hub event into the event sent to the client; false drops it.
type eventFilter func(market.Event) (market.Event, bool)

func passThrough(event market.Event) (market.Event, bool) { return event, true }

// aggregatingFilter builds bars of an aggregated interval from the base interval's updates. It
// loads the base bars of the forming bar at the start and again after the provider connection
// was lost, since updates missed meanwhile would leave the bar incomplete.
func (h *MarketHandler) aggregatingFilter(r *http.Request, live binanceLive, symbol string, interval market.Interval) eventFilter {
	seed := func() *market.Aggregator {
		bars, err := live.service.CurrentBars(r.Context(), symbol, interval)
		if err != nil {
			h.logger.Warn(r.Context(), eventStreamSeedFailed, "forming bar could not be loaded; live updates start with the next bar",
				slog.String("error", err.Error()))
			return market.NewAggregator(interval, nil, false)
		}
		return market.NewAggregator(interval, bars, true)
	}
	aggregator := seed()
	status := live.hub.Status()
	return func(event market.Event) (market.Event, bool) {
		switch event.Kind {
		case market.EventStatus:
			if event.Status == market.StatusLive && status != market.StatusLive {
				aggregator = seed()
			}
			status = event.Status
		case market.EventCandle:
			update, ok := aggregator.Update(event.Candle)
			if !ok {
				return event, false
			}
			event.Candle = update
		}
		return event, true
	}
}

// TickerStream sends live 24h statistics ("ticker" events) of up to maxTickerSymbols symbols,
// e.g. the symbols of a watchlist. The app loads the current values once via Tickers first.
func (h *MarketHandler) TickerStream(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
		return
	}
	symbols := strings.Split(strings.ToUpper(r.URL.Query().Get(fieldSymbols)), ",")
	if len(symbols) == 0 || len(symbols) > maxTickerSymbols || !allValidSymbols(symbols) {
		rejectFields(w, r, h.logger, []apierror.FieldIssue{{Field: fieldSymbols, Code: security.IssueInvalidValue}})
		return
	}
	var streams, commodities, stocks []string
	for _, symbol := range symbols {
		info, err := h.markets.Symbol(r.Context(), symbol)
		if err != nil {
			h.writeMarketError(w, r, "ticker stream symbol", err)
			return
		}
		switch info.AssetClass {
		case market.AssetClassStock:
			stocks = append(stocks, symbol)
		case market.AssetClassCommodity:
			commodities = append(commodities, market.TickerStream(symbol))
		default:
			streams = append(streams, market.TickerStream(symbol))
		}
	}
	if !h.streams.acquire(principal.UserID) {
		h.writeMarketError(w, r, "open ticker stream", market.ErrTooManyStreams)
		return
	}
	defer h.streams.release(principal.UserID)
	var feeds []liveFeed
	// The first status is the crypto connection's when crypto pairs are watched, else that of the
	// commodities' or the stocks' connection.
	var statuses []market.Event
	for _, group := range []struct {
		hub     *market.Hub
		streams []string
	}{{h.hub, streams}, {h.commodityHub, commodities}} {
		if len(group.streams) == 0 || group.hub == nil {
			continue
		}
		subscription, err := group.hub.Subscribe(group.streams...)
		if err != nil {
			h.writeMarketError(w, r, "subscribe tickers", err)
			return
		}
		defer subscription.Close()
		feeds = append(feeds, subscription)
		statuses = append(statuses, hubStatus(group.hub))
	}
	if len(stocks) > 0 && h.stockHub != nil {
		// Stocks beyond the provider's live symbol limit are read every few seconds instead.
		subscription, rest := h.stockHub.SubscribeTickers(stocks)
		if subscription != nil {
			defer subscription.Close()
			feeds = append(feeds, subscription)
		}
		if len(rest) > 0 {
			feeds = append(feeds, h.stockHub.PollTickers(r.Context(), rest))
		}
		if subscription != nil {
			statuses = append(statuses, subscription.Status())
		} else {
			statuses = append(statuses, h.stockHub.Status())
		}
	}
	status := h.cryptoStatus()
	if len(statuses) > 0 {
		status = statuses[0]
	}
	if err := h.pump(w, r, mergeFeeds(r.Context(), feeds), passThrough, status); err != nil {
		h.logger.Info(r.Context(), eventStreamWriteFailed, "ticker stream ended by a write error", slog.String("error", err.Error()))
	}
}

// mergeFeeds delivers the events of several feeds on one channel until ctx ends.
func mergeFeeds(ctx context.Context, feeds []liveFeed) liveFeed {
	if len(feeds) == 1 {
		return feeds[0]
	}
	merged := make(chan market.Event)
	for _, feed := range feeds {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case event := <-feed.Events():
					select {
					case merged <- event:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
	}
	return channelFeed(merged)
}

type channelFeed chan market.Event

func (c channelFeed) Events() <-chan market.Event { return c }

// endingFeed is a feed that can end from the provider's side (a stock subscription whose key the
// provider refused); the stream then ends so that the browser reconnects.
type endingFeed interface {
	Done() <-chan struct{}
}

// pump writes events to the client until it disconnects, the maximum duration passes, the feed
// ends or a write fails. initial is the status sent first.
func (h *MarketHandler) pump(w http.ResponseWriter, r *http.Request, subscription liveFeed, filter eventFilter, initial market.Event) error {
	var ended <-chan struct{}
	if feed, ok := subscription.(endingFeed); ok {
		ended = feed.Done()
	}
	controller := http.NewResponseController(w)
	header := w.Header()
	header.Set("Content-Type", "text/event-stream")
	// no-transform keeps proxies from compressing (and thereby buffering) the stream.
	header.Set("Cache-Control", "no-cache, no-transform")
	header.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	write := func(writeEvent func(io.Writer) error) error {
		// Each write gets its own deadline: the server-wide write timeout would otherwise end
		// every stream after a few seconds, and a dead client is still detected quickly.
		if err := controller.SetWriteDeadline(time.Now().Add(streamWriteTimeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
		if err := writeEvent(w); err != nil {
			return err
		}
		return controller.Flush()
	}

	if err := write(func(out io.Writer) error {
		if _, err := fmt.Fprintf(out, "retry: %d\n\n", streamRetryMillis); err != nil {
			return err
		}
		return writeSSE(out, string(market.EventStatus), statusPayload{State: initial.Status, NextOpen: initial.NextOpen})
	}); err != nil {
		return err
	}

	heartbeat := time.NewTicker(streamHeartbeat)
	defer heartbeat.Stop()
	deadline := time.NewTimer(maxStreamDuration)
	defer deadline.Stop()
	for {
		select {
		case <-r.Context().Done():
			return nil
		case <-deadline.C:
			return nil
		case <-ended:
			return nil
		case <-heartbeat.C:
			if err := write(func(out io.Writer) error { _, err := io.WriteString(out, ": heartbeat\n\n"); return err }); err != nil {
				return err
			}
		case received := <-subscription.Events():
			event, ok := filter(received)
			if !ok {
				continue
			}
			if err := write(func(out io.Writer) error { return writeMarketEvent(out, event) }); err != nil {
				return err
			}
		}
	}
}

type statusPayload struct {
	State string `json:"state"`
	// NextOpen is the Unix time the market opens next (stocks, state "closed").
	NextOpen int64 `json:"nextOpen,omitempty"`
}

func writeMarketEvent(out io.Writer, event market.Event) error {
	switch event.Kind {
	case market.EventCandle:
		return writeSSE(out, string(event.Kind), event.Candle)
	case market.EventTicker:
		return writeSSE(out, string(event.Kind), event.Ticker)
	default:
		return writeSSE(out, string(market.EventStatus), statusPayload{State: event.Status, NextOpen: event.NextOpen})
	}
}

// writeSSE writes one event. JSON never contains raw newlines, so data fits on one line.
func writeSSE(out io.Writer, name string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode %s event: %w", name, err)
	}
	_, err = fmt.Fprintf(out, "event: %s\ndata: %s\n\n", name, data)
	return err
}
