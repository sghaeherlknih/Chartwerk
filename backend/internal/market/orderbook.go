package market

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"slices"
	"strconv"
	"time"

	"backend/internal/logging"
)

// Order book recording for the order book heatmap. The provider keeps no history of its order
// books, so the backend reads the books of a few configured pairs once a minute, sums the orders
// in price buckets and stores them; the heatmap shows what was recorded.
const (
	// OrderBookInterval is how often each configured book is read.
	OrderBookInterval = time.Minute
	// OrderBookRetention is how long recorded books are kept.
	OrderBookRetention = 7 * 24 * time.Hour
	// MaxOrderBookColumns bounds the columns of one heatmap request.
	MaxOrderBookColumns = 1000
	// MaxOrderBookSymbols bounds the recorded pairs: each read costs 250 of the provider's 6000
	// request weight a minute.
	MaxOrderBookSymbols = 5

	orderBookDepthLimit = 5000
	// Buckets reach at most this far from the mid price, and are about this high.
	orderBookRangeFraction  = 0.10
	orderBookBucketFraction = 0.0005
	orderBookCleanupEvery   = time.Hour
	// 5000 levels a side are about 300 KiB.
	maxDepthResponseBytes = 2 << 20

	eventOrderBookFailed    = "market.orderbook_failed"
	eventOrderBookRecovered = "market.orderbook_recovered"
	eventOrderBookCleanup   = "market.orderbook_cleanup_failed"
)

// OrderBookSnapshot is one recorded book in price buckets. Bucket k holds the value (price times
// quantity, in the quote currency) of the orders priced from k*Step up to (k+1)*Step. Bids[i] is
// bucket BidsFrom+i and Asks[i] bucket AsksFrom+i; buckets outside both ranges were not in the
// part of the book the provider sent.
type OrderBookSnapshot struct {
	Symbol   string
	Time     time.Time
	Step     float64
	BidsFrom int64
	Bids     []float32
	AsksFrom int64
	Asks     []float32
}

// OrderBookStore keeps the recorded books.
type OrderBookStore interface {
	SaveOrderBook(ctx context.Context, snapshot OrderBookSnapshot) error
	DeleteOrderBooksBefore(ctx context.Context, before time.Time) (int64, error)
}

// OrderBookRecorder reads and stores the books of the configured pairs.
type OrderBookRecorder struct {
	client   *binanceClient
	store    OrderBookStore
	symbols  []string
	logger   *logging.Logger
	now      func() time.Time
	interval time.Duration
	failing  map[string]bool
}

// NewOrderBookRecorder returns a recorder of the books of symbols. It shares the service's
// provider client, so its reads count against the same circuit breaker.
func (s *Service) NewOrderBookRecorder(store OrderBookStore, symbols []string, logger *logging.Logger) *OrderBookRecorder {
	return &OrderBookRecorder{
		client: s.client, store: store, symbols: slices.Clone(symbols), logger: logger,
		now: time.Now, interval: OrderBookInterval, failing: map[string]bool{},
	}
}

// Symbols returns the recorded pairs.
func (r *OrderBookRecorder) Symbols() []string {
	if r == nil {
		return []string{}
	}
	return slices.Clone(r.symbols)
}

// Records reports whether the book of symbol is recorded.
func (r *OrderBookRecorder) Records(symbol string) bool {
	return r != nil && slices.Contains(r.symbols, symbol)
}

// Run records every interval until ctx ends, and deletes books older than OrderBookRetention.
func (r *OrderBookRecorder) Run(ctx context.Context) {
	if len(r.symbols) == 0 {
		return
	}
	r.cleanup(ctx)
	r.recordAll(ctx)
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	lastCleanup := r.now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.recordAll(ctx)
			if r.now().Sub(lastCleanup) >= orderBookCleanupEvery {
				r.cleanup(ctx)
				lastCleanup = r.now()
			}
		}
	}
}

// recordAll reads and stores each book once. A failure is logged when a pair starts failing and
// when it recovers, not on every minute.
func (r *OrderBookRecorder) recordAll(ctx context.Context) {
	takenAt := r.now().UTC().Truncate(time.Minute)
	for _, symbol := range r.symbols {
		if ctx.Err() != nil {
			return
		}
		err := r.record(ctx, symbol, takenAt)
		switch {
		case err != nil && !r.failing[symbol]:
			r.failing[symbol] = true
			r.logger.Warn(ctx, eventOrderBookFailed, "order book could not be recorded",
				slog.String("symbol", symbol), slog.String("error", err.Error()))
		case err == nil && r.failing[symbol]:
			r.failing[symbol] = false
			r.logger.Info(ctx, eventOrderBookRecovered, "order book is recorded again", slog.String("symbol", symbol))
		}
	}
}

func (r *OrderBookRecorder) record(ctx context.Context, symbol string, takenAt time.Time) error {
	bids, asks, err := r.client.depth(ctx, symbol, orderBookDepthLimit)
	if err != nil {
		return err
	}
	snapshot, ok := bucketBook(bids, asks)
	if !ok {
		return fmt.Errorf("%w: empty order book", ErrInvalidResponse)
	}
	snapshot.Symbol = symbol
	snapshot.Time = takenAt
	return r.store.SaveOrderBook(ctx, snapshot)
}

func (r *OrderBookRecorder) cleanup(ctx context.Context) {
	if _, err := r.store.DeleteOrderBooksBefore(ctx, r.now().Add(-OrderBookRetention)); err != nil && ctx.Err() == nil {
		r.logger.Warn(ctx, eventOrderBookCleanup, "old order books could not be deleted", slog.String("error", err.Error()))
	}
}

// depthLevel is one price level of the book.
type depthLevel struct {
	price, quantity float64
}

// depth returns up to limit levels a side: bids from the best (highest) down, asks from the best
// (lowest) up.
func (c *binanceClient) depth(ctx context.Context, symbol string, limit int) ([]depthLevel, []depthLevel, error) {
	query := url.Values{"symbol": {symbol}, "limit": {strconv.Itoa(limit)}}
	var body struct {
		Bids [][2]json.RawMessage `json:"bids"`
		Asks [][2]json.RawMessage `json:"asks"`
	}
	if err := c.get(ctx, "/api/v3/depth", query, &body, maxDepthResponseBytes); err != nil {
		return nil, nil, err
	}
	bids, err := parseDepthLevels(body.Bids)
	if err != nil {
		return nil, nil, err
	}
	asks, err := parseDepthLevels(body.Asks)
	if err != nil {
		return nil, nil, err
	}
	return bids, asks, nil
}

func parseDepthLevels(rows [][2]json.RawMessage) ([]depthLevel, error) {
	levels := make([]depthLevel, 0, len(rows))
	for _, row := range rows {
		var texts [2]string
		if json.Unmarshal(row[0], &texts[0]) != nil || json.Unmarshal(row[1], &texts[1]) != nil {
			return nil, fmt.Errorf("%w: depth level", ErrInvalidResponse)
		}
		values, err := parseFloats(texts[0], texts[1])
		if err != nil || values[0] <= 0 || values[1] < 0 {
			return nil, fmt.Errorf("%w: depth level", ErrInvalidResponse)
		}
		levels = append(levels, depthLevel{price: values[0], quantity: values[1]})
	}
	return levels, nil
}

// bucketBook sums the levels within orderBookRangeFraction of the mid price into buckets of
// about orderBookBucketFraction of it. It reports false for a book without bids or asks.
func bucketBook(bids, asks []depthLevel) (OrderBookSnapshot, bool) {
	if len(bids) == 0 || len(asks) == 0 {
		return OrderBookSnapshot{}, false
	}
	mid := (bids[0].price + asks[0].price) / 2
	step := niceStep(mid * orderBookBucketFraction)
	bidsFrom, bidValues := sumBuckets(bids, step, func(price float64) bool { return price >= mid*(1-orderBookRangeFraction) })
	asksFrom, askValues := sumBuckets(asks, step, func(price float64) bool { return price <= mid*(1+orderBookRangeFraction) })
	return OrderBookSnapshot{Step: step, BidsFrom: bidsFrom, Bids: bidValues, AsksFrom: asksFrom, Asks: askValues}, true
}

// sumBuckets sums levels (sorted away from the mid price) into consecutive buckets while inRange
// holds. It returns the lowest bucket and the values from there up.
func sumBuckets(levels []depthLevel, step float64, inRange func(price float64) bool) (int64, []float32) {
	sums := map[int64]float64{}
	lowest, highest := int64(math.MaxInt64), int64(math.MinInt64)
	for _, level := range levels {
		if !inRange(level.price) {
			break
		}
		bucket := bucketOf(level.price, step)
		sums[bucket] += level.price * level.quantity
		lowest, highest = min(lowest, bucket), max(highest, bucket)
	}
	if len(sums) == 0 {
		return 0, []float32{}
	}
	values := make([]float32, highest-lowest+1)
	for bucket, sum := range sums {
		values[bucket-lowest] = float32(sum)
	}
	return lowest, values
}

// bucketOf returns the bucket of price; the small tolerance keeps prices on a bucket boundary
// (53825 with step 25) from slipping into the bucket below through rounding.
func bucketOf(price, step float64) int64 {
	return int64(math.Floor(price/step + 1e-9))
}

// niceStep rounds a positive value to 1, 2, 2.5 or 5 times a power of ten, so bucket edges fall
// on round prices.
func niceStep(value float64) float64 {
	magnitude := math.Pow(10, math.Floor(math.Log10(value)))
	best := magnitude
	for _, factor := range []float64{1, 2, 2.5, 5, 10} {
		if math.Abs(factor*magnitude-value) < math.Abs(best-value) {
			best = factor * magnitude
		}
	}
	return best
}
