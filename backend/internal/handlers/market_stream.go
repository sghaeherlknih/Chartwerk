package handlers

import (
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
// Events: "status" ({"state":"live"|"reconnecting"}), "candle" (the forming bar) and "ticker"
// (24h statistics). The browser's EventSource reconnects on its own after the stream ends.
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
	if _, err := h.market.Symbol(r.Context(), symbol); err != nil {
		h.writeMarketError(w, r, "stream symbol", err)
		return
	}
	if !h.streams.acquire(principal.UserID) {
		h.writeMarketError(w, r, "open stream", market.ErrTooManyStreams)
		return
	}
	defer h.streams.release(principal.UserID)

	parsed, _ := market.ParseInterval(interval) // validated above
	subscription, err := h.hub.Subscribe(market.CandleStream(symbol, parsed.Base), market.TickerStream(symbol))
	if err != nil {
		h.writeMarketError(w, r, "subscribe stream", err)
		return
	}
	defer subscription.Close()

	filter := passThrough
	if parsed.Aggregated() {
		// Seeded after subscribing, so no base update between seed and stream is lost.
		filter = h.aggregatingFilter(r, symbol, parsed)
	}
	if err := h.pump(w, r, subscription, filter); err != nil {
		h.logger.Info(r.Context(), eventStreamWriteFailed, "live stream ended by a write error",
			slog.String("error", err.Error()))
	}
}

// eventFilter turns a hub event into the event sent to the client; false drops it.
type eventFilter func(market.Event) (market.Event, bool)

func passThrough(event market.Event) (market.Event, bool) { return event, true }

// aggregatingFilter builds bars of an aggregated interval from the base interval's updates. It
// loads the base bars of the forming bar at the start and again after the provider connection
// was lost, since updates missed meanwhile would leave the bar incomplete.
func (h *MarketHandler) aggregatingFilter(r *http.Request, symbol string, interval market.Interval) eventFilter {
	seed := func() *market.Aggregator {
		bars, err := h.market.CurrentBars(r.Context(), symbol, interval)
		if err != nil {
			h.logger.Warn(r.Context(), eventStreamSeedFailed, "forming bar could not be loaded; live updates start with the next bar",
				slog.String("error", err.Error()))
			return market.NewAggregator(interval, nil, false)
		}
		return market.NewAggregator(interval, bars, true)
	}
	aggregator := seed()
	status := h.hub.Status()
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
	streams := make([]string, 0, len(symbols))
	for _, symbol := range symbols {
		if _, err := h.market.Symbol(r.Context(), symbol); err != nil {
			h.writeMarketError(w, r, "ticker stream symbol", err)
			return
		}
		streams = append(streams, market.TickerStream(symbol))
	}
	if !h.streams.acquire(principal.UserID) {
		h.writeMarketError(w, r, "open ticker stream", market.ErrTooManyStreams)
		return
	}
	defer h.streams.release(principal.UserID)
	subscription, err := h.hub.Subscribe(streams...)
	if err != nil {
		h.writeMarketError(w, r, "subscribe tickers", err)
		return
	}
	defer subscription.Close()
	if err := h.pump(w, r, subscription, passThrough); err != nil {
		h.logger.Info(r.Context(), eventStreamWriteFailed, "ticker stream ended by a write error", slog.String("error", err.Error()))
	}
}

// pump writes events to the client until it disconnects, the maximum duration passes, or a
// write fails.
func (h *MarketHandler) pump(w http.ResponseWriter, r *http.Request, subscription *market.Subscription, filter eventFilter) error {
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
		return writeSSE(out, string(market.EventStatus), statusPayload{State: h.hub.Status()})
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
}

func writeMarketEvent(out io.Writer, event market.Event) error {
	switch event.Kind {
	case market.EventCandle:
		return writeSSE(out, string(event.Kind), event.Candle)
	case market.EventTicker:
		return writeSSE(out, string(event.Kind), event.Ticker)
	default:
		return writeSSE(out, string(market.EventStatus), statusPayload{State: event.Status})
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
