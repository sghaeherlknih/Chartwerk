package market

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"backend/internal/logging"
)

// Recording of real forced liquidations of perpetual futures, which the chart marks on its bars.
// The provider publishes them only as a live stream (no history), and per contract at most the
// largest liquidation of each second, so the recording is a sample that starts with the
// installation.
const (
	// LiquidationRetention is how long recorded liquidations are kept, like the open interest.
	LiquidationRetention = 400 * 24 * time.Hour
	// MaxLiquidationBins bounds the bars of one request.
	MaxLiquidationBins = 1000

	// Liquidations are buffered and written together; at most this many wait for the database.
	liquidationFlushEvery  = 2 * time.Second
	maxPendingLiquidations = 10_000
	liquidationBufferSize  = 256
	// The provider pings every three minutes; the recorder's own pings notice a dead connection
	// sooner, and the first answered one shows that the connection works.
	liquidationPingEvery   = time.Minute
	liquidationPingTimeout = 10 * time.Second
	// A liquidation message is about 300 bytes.
	maxLiquidationMessageSize = 64 << 10
	liquidationCleanupEvery   = time.Hour
	finalFlushTimeout         = 5 * time.Second

	// Order sides as recorded: a sell order closes a long position, a buy order a short one.
	LiquidationSell = "sell"
	LiquidationBuy  = "buy"

	eventLiquidationsFailed     = "market.liquidations_failed"
	eventLiquidationsRecovered  = "market.liquidations_recovered"
	eventLiquidationsReconnect  = "market.liquidations_reconnecting"
	eventLiquidationsMalformed  = "market.liquidations_message_malformed"
	eventLiquidationsNotSaved   = "market.liquidations_not_saved"
	eventLiquidationsSavedAgain = "market.liquidations_saved_again"
	eventLiquidationsCleanup    = "market.liquidations_cleanup_failed"
)

// Liquidation is one forced order of a perpetual contract.
type Liquidation struct {
	// Symbol of the contract (BTCUSDT).
	Symbol string
	// Time of the trade.
	Time time.Time
	// Side of the forced order: LiquidationSell (a long was liquidated) or LiquidationBuy.
	Side string
	// Price is the average price of the order, in the contract's quote currency.
	Price float64
	// Quantity filled, in contracts.
	Quantity float64
}

// LiquidationBin sums the recorded liquidations of one side in one period.
type LiquidationBin struct {
	Time     time.Time
	Side     string
	Count    int64
	Quantity float64
	// Value is the sum of price times quantity, in the contract's quote currency.
	Value float64
}

// LiquidationStore keeps the recorded liquidations.
type LiquidationStore interface {
	SaveLiquidations(ctx context.Context, liquidations []Liquidation) error
	DeleteLiquidationsBefore(ctx context.Context, before time.Time) (int64, error)
}

// LiquidationRecorder receives the liquidations of the configured contracts and stores them.
type LiquidationRecorder struct {
	url     string
	store   LiquidationStore
	symbols []string
	logger  *logging.Logger
	now     func() time.Time

	flushEvery time.Duration
	pingEvery  time.Duration
	// failing reports a stream that does not work; only the stream loop touches it.
	failing bool
	// notSaved reports a database that does not take the liquidations; only the save loop touches it.
	notSaved bool
	// malformed is set while unreadable messages arrive, so they are logged once.
	malformed atomic.Bool
}

// NewLiquidationRecorder returns a recorder of the liquidations of the contracts named in symbols,
// from the provider's market stream endpoint at url.
func NewLiquidationRecorder(url string, store LiquidationStore, symbols []string, logger *logging.Logger) *LiquidationRecorder {
	return &LiquidationRecorder{
		url: url, store: store, symbols: slices.Clone(symbols), logger: logger, now: time.Now,
		flushEvery: liquidationFlushEvery, pingEvery: liquidationPingEvery,
	}
}

// Symbols returns the recorded contracts.
func (r *LiquidationRecorder) Symbols() []string {
	if r == nil {
		return []string{}
	}
	return slices.Clone(r.symbols)
}

// ContractFor returns the recorded contract that stands for a crypto pair: the closest of the
// pair's own perpetual, the base asset's USDT contract and its contract of 1000 units. It reports
// false when none of them is recorded.
func (r *LiquidationRecorder) ContractFor(pair SymbolInfo) (Perpetual, bool) {
	if r == nil {
		return Perpetual{}, false
	}
	for _, candidate := range perpetualsFor(pair) {
		if slices.Contains(r.symbols, candidate.Symbol) {
			return candidate, true
		}
	}
	return Perpetual{}, false
}

// streamURL returns the combined stream of the configured contracts.
func (r *LiquidationRecorder) streamURL() string {
	streams := make([]string, len(r.symbols))
	for i, symbol := range r.symbols {
		streams[i] = strings.ToLower(symbol) + "@forceOrder"
	}
	return r.url + "?streams=" + strings.Join(streams, "/")
}

// Run receives and stores liquidations until ctx ends, and deletes those older than
// LiquidationRetention.
func (r *LiquidationRecorder) Run(ctx context.Context) {
	if len(r.symbols) == 0 {
		return
	}
	incoming := make(chan Liquidation, liquidationBufferSize)
	var streaming sync.WaitGroup
	streaming.Go(func() { r.receive(ctx, incoming) })
	r.save(ctx, incoming)
	streaming.Wait()
}

// receive keeps a connection to the stream until ctx ends, reconnecting with exponential backoff.
// The provider closes every connection after 24 hours; after a connection that worked, the next
// one starts at once.
func (r *LiquidationRecorder) receive(ctx context.Context, incoming chan<- Liquidation) {
	delay := minReconnectDelay
	for {
		healthy, err := r.session(ctx, incoming)
		if ctx.Err() != nil {
			return
		}
		if healthy {
			r.logger.Debug(ctx, eventLiquidationsReconnect, "liquidation stream closed; reconnecting", slog.String("error", errorText(err)))
			delay = minReconnectDelay
		} else if !r.failing {
			r.failing = true
			r.logger.Warn(ctx, eventLiquidationsFailed, "liquidations could not be received", slog.String("error", errorText(err)))
		}
		if !sleep(ctx, delay) {
			return
		}
		if !healthy {
			delay = min(delay*2, maxReconnectDelay)
		}
	}
}

// session runs one connection until it fails or ctx ends. It reports whether the connection
// worked: whether the provider answered a ping.
func (r *LiquidationRecorder) session(ctx context.Context, incoming chan<- Liquidation) (bool, error) {
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	conn, _, err := websocket.Dial(dialCtx, r.streamURL(), nil)
	cancel()
	if err != nil {
		return false, fmt.Errorf("dial liquidation stream: %w", err)
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(maxLiquidationMessageSize)

	sessionCtx, stop := context.WithCancel(ctx)
	defer stop()
	readErr := make(chan error, 1)
	go func() { readErr <- r.readLoop(sessionCtx, conn, incoming) }()

	healthy := false
	ticker := time.NewTicker(r.pingEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return healthy, ctx.Err()
		case err := <-readErr:
			return healthy, err
		case <-ticker.C:
			// Ping needs the concurrent read loop, which takes in the answer.
			pingCtx, cancel := context.WithTimeout(sessionCtx, liquidationPingTimeout)
			err := conn.Ping(pingCtx)
			cancel()
			if err != nil {
				return healthy, fmt.Errorf("ping liquidation stream: %w", err)
			}
			if !healthy {
				healthy = true
				if r.failing {
					r.failing = false
					r.logger.Info(ctx, eventLiquidationsRecovered, "liquidations are received again")
				}
			}
		}
	}
}

// readLoop hands every liquidation of the recorded contracts to incoming until the connection
// fails.
func (r *LiquidationRecorder) readLoop(ctx context.Context, conn *websocket.Conn, incoming chan<- Liquidation) error {
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return fmt.Errorf("read liquidation stream: %w", err)
		}
		liquidation, ok, err := parseLiquidationMessage(data)
		if err != nil {
			if !r.malformed.Swap(true) {
				r.logger.Warn(ctx, eventLiquidationsMalformed, "unexpected liquidation message", slog.String("error", err.Error()))
			}
			continue
		}
		r.malformed.Store(false)
		if !ok || !slices.Contains(r.symbols, liquidation.Symbol) {
			continue
		}
		select {
		case incoming <- liquidation:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// save writes the incoming liquidations every flushEvery and once more when ctx ends. While the
// database fails they wait, up to maxPendingLiquidations (the oldest are dropped first).
func (r *LiquidationRecorder) save(ctx context.Context, incoming <-chan Liquidation) {
	ticker := time.NewTicker(r.flushEvery)
	defer ticker.Stop()
	var pending []Liquidation
	var cleaned time.Time
	for {
		select {
		case <-ctx.Done():
			// What is still in the buffer is kept as well.
			for drained := false; !drained; {
				select {
				case liquidation := <-incoming:
					pending = append(pending, liquidation)
				default:
					drained = true
				}
			}
			flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finalFlushTimeout)
			r.flush(flushCtx, pending)
			cancel()
			return
		case liquidation := <-incoming:
			pending = append(pending, liquidation)
			if excess := len(pending) - maxPendingLiquidations; excess > 0 {
				pending = slices.Delete(pending, 0, excess)
			}
		case <-ticker.C:
			pending = r.flush(ctx, pending)
			if r.now().Sub(cleaned) >= liquidationCleanupEvery {
				r.cleanup(ctx)
				cleaned = r.now()
			}
		}
	}
}

// flush stores pending and returns what is still to be stored. A failure is logged when it starts
// and when the database takes liquidations again.
func (r *LiquidationRecorder) flush(ctx context.Context, pending []Liquidation) []Liquidation {
	if len(pending) == 0 {
		return pending
	}
	err := r.store.SaveLiquidations(ctx, pending)
	switch {
	case err != nil && !r.notSaved:
		r.notSaved = true
		r.logger.Warn(ctx, eventLiquidationsNotSaved, "liquidations could not be saved; keeping them for the next try",
			slog.Int("pending", len(pending)), slog.String("error", err.Error()))
	case err == nil && r.notSaved:
		r.notSaved = false
		r.logger.Info(ctx, eventLiquidationsSavedAgain, "liquidations are saved again")
	}
	if err != nil {
		return pending
	}
	return pending[:0]
}

func (r *LiquidationRecorder) cleanup(ctx context.Context) {
	if _, err := r.store.DeleteLiquidationsBefore(ctx, r.now().Add(-LiquidationRetention)); err != nil && ctx.Err() == nil {
		r.logger.Warn(ctx, eventLiquidationsCleanup, "old liquidations could not be deleted", slog.String("error", err.Error()))
	}
}

// parseLiquidationMessage reads one combined-stream message. It reports false for messages
// without a liquidation (answers to control messages).
func parseLiquidationMessage(data []byte) (Liquidation, bool, error) {
	var message providerMessage
	if err := json.Unmarshal(data, &message); err != nil {
		return Liquidation{}, false, fmt.Errorf("decode message: %w", err)
	}
	if message.Stream == "" {
		return Liquidation{}, false, nil
	}
	if !strings.HasSuffix(message.Stream, "@forceOrder") {
		return Liquidation{}, false, fmt.Errorf("unknown stream %q", message.Stream)
	}
	liquidation, err := parseForceOrder(message.Data)
	if err != nil {
		return Liquidation{}, false, err
	}
	return liquidation, true, nil
}

// parseForceOrder decodes a forceOrder payload. Its keys differ only in case ("S" is the side,
// "s" the symbol; "T" the trade time), hence the exact-key maps.
func parseForceOrder(data json.RawMessage) (Liquidation, error) {
	payload, err := exactKeys(data)
	if err != nil {
		return Liquidation{}, fmt.Errorf("decode liquidation: %w", err)
	}
	var event string
	if err := decodeKeys(payload, map[string]any{"e": &event}); err != nil {
		return Liquidation{}, err
	}
	if event != "forceOrder" {
		return Liquidation{}, fmt.Errorf("unexpected event %q", event)
	}
	order, err := exactKeys(payload["o"])
	if err != nil {
		return Liquidation{}, fmt.Errorf("decode liquidation order: %w", err)
	}
	var symbol, side string
	var tradeTime int64
	if err := decodeKeys(order, map[string]any{"s": &symbol, "S": &side, "T": &tradeTime}); err != nil {
		return Liquidation{}, err
	}
	values, err := floatKeys(order, "ap", "z")
	if err != nil {
		return Liquidation{}, err
	}
	liquidation := Liquidation{Symbol: symbol, Time: time.UnixMilli(tradeTime).UTC(), Price: values[0], Quantity: values[1]}
	switch side {
	case "SELL":
		liquidation.Side = LiquidationSell
	case "BUY":
		liquidation.Side = LiquidationBuy
	default:
		return Liquidation{}, fmt.Errorf("unexpected side %q", side)
	}
	if !ValidSymbolFormat(symbol) || tradeTime <= 0 || liquidation.Price <= 0 || liquidation.Quantity <= 0 {
		return Liquidation{}, errors.New("liquidation out of range")
	}
	return liquidation, nil
}

// LiquidationSummary is what the chart shows for one bar and one side.
type LiquidationSummary struct {
	// Time is the open time of the bar, in Unix seconds.
	Time int64 `json:"time"`
	// Side is the liquidated position: "long" (by a forced sell) or "short".
	Side  string `json:"side"`
	Count int64  `json:"count"`
	// Quantity in units of the pair's base asset.
	Quantity float64 `json:"quantity"`
	// Value in the contract's quote currency.
	Value float64 `json:"value"`
	// Price is the average price of one unit of the base asset, in the contract's quote currency.
	Price float64 `json:"price"`
}

// LiquidationBinSize returns the period the store sums liquidations in for bars of interval: the
// bar itself up to a day, days for longer bars (which BucketStart then groups into weeks and
// months, whose starts are not multiples of their length).
func LiquidationBinSize(interval Interval) time.Duration {
	if interval.unit == 'w' || interval.unit == 'M' || interval.Duration() > daySeconds*time.Second {
		return daySeconds * time.Second
	}
	return interval.Duration()
}

// SummarizeLiquidations groups the bins of contract into the bars of interval, in units of the
// pair's base asset, oldest first and long before short within a bar.
func SummarizeLiquidations(bins []LiquidationBin, contract Perpetual, interval Interval) []LiquidationSummary {
	type key struct {
		time int64
		side string
	}
	sums := map[key]*LiquidationSummary{}
	for _, bin := range bins {
		side := "short"
		if bin.Side == LiquidationSell {
			side = "long"
		}
		k := key{time: interval.BucketStart(bin.Time.Unix()), side: side}
		sum := sums[k]
		if sum == nil {
			sum = &LiquidationSummary{Time: k.time, Side: side}
			sums[k] = sum
		}
		sum.Count += bin.Count
		sum.Quantity += bin.Quantity * contract.Units
		sum.Value += bin.Value
	}
	summaries := make([]LiquidationSummary, 0, len(sums))
	for _, sum := range sums {
		if sum.Quantity > 0 {
			sum.Price = sum.Value / sum.Quantity
		}
		summaries = append(summaries, *sum)
	}
	slices.SortFunc(summaries, func(a, b LiquidationSummary) int {
		return cmp.Or(cmp.Compare(a.Time, b.Time), strings.Compare(a.Side, b.Side))
	})
	return summaries
}
