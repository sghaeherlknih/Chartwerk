package market

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/logging"
)

// memoryLiquidations keeps received liquidations in memory.
type memoryLiquidations struct {
	mu      sync.Mutex
	saved   []Liquidation
	deleted []time.Time
	// err, when set, is the answer to every call (a database outage).
	err error
}

func (m *memoryLiquidations) SaveLiquidations(_ context.Context, liquidations []Liquidation) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	m.saved = append(m.saved, liquidations...)
	return nil
}

func (m *memoryLiquidations) DeleteLiquidationsBefore(_ context.Context, before time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return 0, m.err
	}
	m.deleted = append(m.deleted, before)
	return 0, nil
}

func (m *memoryLiquidations) fail(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.err = err
}

func (m *memoryLiquidations) all() []Liquidation {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.saved)
}

// syncLogs collects the log output of goroutines that log at the same time.
type syncLogs struct {
	mu   sync.Mutex
	text strings.Builder
}

func (s *syncLogs) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.Write(p)
}

func (s *syncLogs) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.String()
}

// fakeLiquidationStream imitates the provider's market stream endpoint: it remembers the address
// of each connection and lets the test push messages or drop the connection.
type fakeLiquidationStream struct {
	server    *httptest.Server
	connected chan string
	mu        sync.Mutex
	conns     []*websocket.Conn
}

func newFakeLiquidationStream(t *testing.T) *fakeLiquidationStream {
	t.Helper()
	fake := &fakeLiquidationStream{connected: make(chan string, 16)}
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		fake.mu.Lock()
		fake.conns = append(fake.conns, conn)
		fake.mu.Unlock()
		fake.connected <- r.URL.RequestURI()
		// Reading answers the client's pings.
		for {
			if _, _, err := conn.Read(r.Context()); err != nil {
				return
			}
		}
	}))
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *fakeLiquidationStream) url() string {
	return "ws" + strings.TrimPrefix(f.server.URL, "http") + "/market/stream"
}

func (f *fakeLiquidationStream) waitForConnection(t *testing.T) string {
	t.Helper()
	select {
	case target := <-f.connected:
		return target
	case <-time.After(5 * time.Second):
		t.Fatal("the recorder did not connect")
		return ""
	}
}

func (f *fakeLiquidationStream) latest(t *testing.T) *websocket.Conn {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	require.NotEmpty(t, f.conns)
	return f.conns[len(f.conns)-1]
}

func (f *fakeLiquidationStream) push(t *testing.T, message string) {
	t.Helper()
	require.NoError(t, f.latest(t).Write(context.Background(), websocket.MessageText, []byte(message)))
}

// forceOrder is a liquidation message as the provider sends it, with every key of the order -
// "s" and "S" differ only in case.
func forceOrder(symbol, side string, tradeTime int64, price, quantity string) string {
	return `{"stream":"` + strings.ToLower(symbol) + `@forceOrder","data":{"e":"forceOrder","E":` + strconv.FormatInt(tradeTime+5, 10) +
		`,"o":{"s":"` + symbol + `","S":"` + side + `","o":"LIMIT","f":"IOC","q":"` + quantity + `","p":"1","ap":"` + price +
		`","X":"FILLED","l":"` + quantity + `","z":"` + quantity + `","T":` + strconv.FormatInt(tradeTime, 10) + `}}}`
}

// startLiquidationRecorder runs a recorder of symbols against fake until the test ends. It flushes
// every few milliseconds and pings every ping.
func startLiquidationRecorder(t *testing.T, fake *fakeLiquidationStream, store *memoryLiquidations, ping time.Duration, symbols ...string) *syncLogs {
	t.Helper()
	logs := &syncLogs{}
	recorder := NewLiquidationRecorder(fake.url(), store, symbols, logging.New(logs, slog.LevelDebug))
	recorder.flushEvery = 10 * time.Millisecond
	recorder.pingEvery = ping
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		recorder.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return logs
}

func TestParseLiquidationMessageReadsTheForcedOrder(t *testing.T) {
	liquidation, ok, err := parseLiquidationMessage([]byte(forceOrder("BTCUSDT", "SELL", 1_796_292_000_123, "95000.5", "0.014")))

	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, Liquidation{
		Symbol: "BTCUSDT", Time: time.UnixMilli(1_796_292_000_123).UTC(), Side: LiquidationSell, Price: 95000.5, Quantity: 0.014,
	}, liquidation)

	short, _, err := parseLiquidationMessage([]byte(forceOrder("BTCUSDT", "BUY", 1_796_292_000_123, "95000.5", "0.014")))
	require.NoError(t, err)
	assert.Equal(t, LiquidationBuy, short.Side)
}

func TestParseLiquidationMessageSkipsAnswersAndRejectsOddPayloads(t *testing.T) {
	_, ok, err := parseLiquidationMessage([]byte(`{"result":null,"id":1}`))
	require.NoError(t, err)
	assert.False(t, ok, "answers to control messages carry no liquidation")

	for name, message := range map[string]string{
		"not json":       `nope`,
		"other stream":   `{"stream":"btcusdt@kline_1m","data":{}}`,
		"other event":    `{"stream":"btcusdt@forceOrder","data":{"e":"kline","o":{}}}`,
		"missing price":  `{"stream":"btcusdt@forceOrder","data":{"e":"forceOrder","o":{"s":"BTCUSDT","S":"SELL","z":"1","T":1}}}`,
		"unknown side":   forceOrder("BTCUSDT", "CLOSE", 1_796_292_000_000, "1", "1"),
		"zero quantity":  forceOrder("BTCUSDT", "SELL", 1_796_292_000_000, "1", "0"),
		"negative price": forceOrder("BTCUSDT", "SELL", 1_796_292_000_000, "-1", "1"),
		"bad symbol":     forceOrder("btc<x>", "SELL", 1_796_292_000_000, "1", "1"),
	} {
		_, _, err := parseLiquidationMessage([]byte(message))
		assert.Error(t, err, name)
	}
}

func TestTheRecorderStoresTheLiquidationsOfItsContracts(t *testing.T) {
	fake := newFakeLiquidationStream(t)
	store := &memoryLiquidations{}
	startLiquidationRecorder(t, fake, store, 20*time.Millisecond, "BTCUSDT", "1000PEPEUSDT")

	assert.Equal(t, "/market/stream?streams=btcusdt@forceOrder/1000pepeusdt@forceOrder", fake.waitForConnection(t))
	fake.push(t, `{"result":null,"id":1}`)
	fake.push(t, forceOrder("ETHUSDT", "SELL", 1_796_292_000_000, "3000", "1"))
	fake.push(t, forceOrder("BTCUSDT", "SELL", 1_796_292_001_000, "95000", "0.5"))
	fake.push(t, forceOrder("1000PEPEUSDT", "BUY", 1_796_292_002_000, "0.012", "100"))

	require.Eventually(t, func() bool { return len(store.all()) == 2 }, 5*time.Second, 10*time.Millisecond)
	saved := store.all()
	assert.Equal(t, "BTCUSDT", saved[0].Symbol, "a contract that is not recorded is skipped")
	assert.Equal(t, LiquidationSell, saved[0].Side)
	assert.Equal(t, "1000PEPEUSDT", saved[1].Symbol)
	assert.InDelta(t, 100, saved[1].Quantity, 1e-12)
}

func TestTheRecorderReconnectsAndReportsTheOutageOnce(t *testing.T) {
	fake := newFakeLiquidationStream(t)
	store := &memoryLiquidations{}
	logs := startLiquidationRecorder(t, fake, store, 300*time.Millisecond, "BTCUSDT")

	fake.waitForConnection(t)
	// Dropped before the first ping was answered: the connection did not work.
	require.NoError(t, fake.latest(t).Close(websocket.StatusGoingAway, "maintenance"))
	fake.waitForConnection(t)
	fake.push(t, forceOrder("BTCUSDT", "SELL", 1_796_292_001_000, "95000", "0.5"))

	require.Eventually(t, func() bool { return len(store.all()) == 1 }, 5*time.Second, 10*time.Millisecond)
	require.Eventually(t, func() bool { return strings.Contains(logs.String(), eventLiquidationsRecovered) }, 5*time.Second, 10*time.Millisecond)
	assert.Equal(t, 1, strings.Count(logs.String(), eventLiquidationsFailed))
}

func TestLiquidationsWaitWhileTheDatabaseFails(t *testing.T) {
	fake := newFakeLiquidationStream(t)
	store := &memoryLiquidations{}
	store.fail(errors.New("database down"))
	logs := startLiquidationRecorder(t, fake, store, 20*time.Millisecond, "BTCUSDT")

	fake.waitForConnection(t)
	fake.push(t, forceOrder("BTCUSDT", "SELL", 1_796_292_001_000, "95000", "0.5"))
	fake.push(t, forceOrder("BTCUSDT", "BUY", 1_796_292_002_000, "95100", "0.25"))
	require.Eventually(t, func() bool { return strings.Contains(logs.String(), eventLiquidationsNotSaved) }, 5*time.Second, 10*time.Millisecond)
	time.Sleep(50 * time.Millisecond) // several failed flushes
	store.fail(nil)

	require.Eventually(t, func() bool { return len(store.all()) == 2 }, 5*time.Second, 10*time.Millisecond)
	require.Eventually(t, func() bool { return strings.Contains(logs.String(), eventLiquidationsSavedAgain) }, 5*time.Second, 10*time.Millisecond)
	assert.Equal(t, 1, strings.Count(logs.String(), eventLiquidationsNotSaved), "the outage is logged once")
}

func TestTheRecorderKeepsTheNewestWhenTooManyWait(t *testing.T) {
	store := &memoryLiquidations{}
	store.fail(errors.New("database down"))
	recorder := NewLiquidationRecorder("ws://unused", store, []string{"BTCUSDT"}, logging.New(&syncLogs{}, slog.LevelDebug))
	recorder.flushEvery = 5 * time.Millisecond
	incoming := make(chan Liquidation)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		recorder.save(ctx, incoming)
		close(done)
	}()
	defer func() {
		cancel()
		<-done
	}()

	start := time.Unix(1_796_292_000, 0)
	for i := range maxPendingLiquidations + 5 {
		incoming <- Liquidation{Symbol: "BTCUSDT", Time: start.Add(time.Duration(i) * time.Second), Side: LiquidationSell, Price: 1, Quantity: 1}
	}
	store.fail(nil)

	require.Eventually(t, func() bool { return len(store.all()) == maxPendingLiquidations }, 5*time.Second, 5*time.Millisecond)
	assert.True(t, store.all()[0].Time.Equal(start.Add(5*time.Second)), "the oldest are dropped first")
}

func TestTheRecorderSavesWhatWaitsWhenItStops(t *testing.T) {
	store := &memoryLiquidations{}
	recorder := NewLiquidationRecorder("ws://unused", store, []string{"BTCUSDT"}, logging.New(&syncLogs{}, slog.LevelDebug))
	recorder.flushEvery = time.Hour
	incoming := make(chan Liquidation, 4)
	incoming <- Liquidation{Symbol: "BTCUSDT", Time: time.Unix(1_796_292_000, 0), Side: LiquidationSell, Price: 1, Quantity: 1}
	incoming <- Liquidation{Symbol: "BTCUSDT", Time: time.Unix(1_796_292_001, 0), Side: LiquidationBuy, Price: 1, Quantity: 1}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	recorder.save(ctx, incoming)

	assert.Len(t, store.all(), 2)
}

func TestLiquidationCleanupDeletesBeforeTheRetention(t *testing.T) {
	store := &memoryLiquidations{}
	recorder := NewLiquidationRecorder("ws://unused", store, []string{"BTCUSDT"}, logging.New(&syncLogs{}, slog.LevelDebug))
	now := time.Unix(1_796_292_000, 0)
	recorder.now = func() time.Time { return now }

	recorder.cleanup(context.Background())

	require.Len(t, store.deleted, 1)
	assert.True(t, store.deleted[0].Equal(now.Add(-400*24*time.Hour)))
}

func TestALiquidationRecorderWithoutContractsDoesNothing(t *testing.T) {
	recorder := NewLiquidationRecorder("ws://127.0.0.1:1", &memoryLiquidations{}, nil, logging.New(&syncLogs{}, slog.LevelDebug))

	recorder.Run(context.Background()) // returns at once

	var none *LiquidationRecorder
	assert.Equal(t, []string{}, none.Symbols())
	_, ok := none.ContractFor(SymbolInfo{Symbol: "BTCUSDT", Base: "BTC", Quote: "USDT"})
	assert.False(t, ok)
}

func TestTheClosestRecordedContractStandsForAPair(t *testing.T) {
	recorder := NewLiquidationRecorder("ws://unused", &memoryLiquidations{}, []string{"BTCUSDT", "1000PEPEUSDT"}, nil)

	for _, tc := range []struct {
		pair SymbolInfo
		want Perpetual
		ok   bool
	}{
		{SymbolInfo{Symbol: "BTCUSDT", Base: "BTC", Quote: "USDT"}, Perpetual{Symbol: "BTCUSDT", Units: 1, SameQuote: true}, true},
		{SymbolInfo{Symbol: "BTCEUR", Base: "BTC", Quote: "EUR"}, Perpetual{Symbol: "BTCUSDT", Units: 1}, true},
		{SymbolInfo{Symbol: "PEPEUSDT", Base: "PEPE", Quote: "USDT"}, Perpetual{Symbol: "1000PEPEUSDT", Units: 1000, SameQuote: true}, true},
		{SymbolInfo{Symbol: "ETHUSDT", Base: "ETH", Quote: "USDT"}, Perpetual{}, false},
	} {
		contract, ok := recorder.ContractFor(tc.pair)

		assert.Equal(t, tc.ok, ok, tc.pair.Symbol)
		assert.Equal(t, tc.want, contract, tc.pair.Symbol)
	}
}

func TestLiquidationBinsFollowTheBars(t *testing.T) {
	for code, want := range map[string]time.Duration{
		"1s": time.Second, "15m": 15 * time.Minute, "4h": 4 * time.Hour, "1d": 24 * time.Hour,
		"3d": 24 * time.Hour, "1w": 24 * time.Hour, "1M": 24 * time.Hour,
	} {
		interval, ok := ParseInterval(code)
		require.True(t, ok, code)

		assert.Equal(t, want, LiquidationBinSize(interval), code)
	}
}

func TestSummariesGroupDaysIntoWeeksInUnitsOfThePair(t *testing.T) {
	weekly, _ := ParseInterval("1w")
	monday := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	bins := []LiquidationBin{
		{Time: monday.Add(-24 * time.Hour), Side: LiquidationBuy, Count: 1, Quantity: 1, Value: 0.01},
		{Time: monday, Side: LiquidationSell, Count: 2, Quantity: 3, Value: 0.03},
		{Time: monday.Add(48 * time.Hour), Side: LiquidationSell, Count: 1, Quantity: 1, Value: 0.012},
		{Time: monday.Add(48 * time.Hour), Side: LiquidationBuy, Count: 4, Quantity: 2, Value: 0.024},
	}

	summaries := SummarizeLiquidations(bins, Perpetual{Symbol: "1000PEPEUSDT", Units: 1000, SameQuote: true}, weekly)

	require.Len(t, summaries, 3)
	assert.Equal(t, monday.Add(-7*24*time.Hour).Unix(), summaries[0].Time, "Sunday belongs to the week before")
	assert.Equal(t, "short", summaries[0].Side)
	assert.InDelta(t, 1000, summaries[0].Quantity, 1e-9)
	assert.InDelta(t, 0.00001, summaries[0].Price, 1e-15)
	assert.Equal(t, monday.Unix(), summaries[1].Time)
	assert.Equal(t, "long", summaries[1].Side, "a forced sell liquidated a long")
	assert.EqualValues(t, 3, summaries[1].Count)
	assert.InDelta(t, 4000, summaries[1].Quantity, 1e-9)
	assert.InDelta(t, 0.042, summaries[1].Value, 1e-12)
	assert.InDelta(t, 0.0000105, summaries[1].Price, 1e-15)
	assert.Equal(t, "short", summaries[2].Side)
	assert.EqualValues(t, 4, summaries[2].Count)
}
