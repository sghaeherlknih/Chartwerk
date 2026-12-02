package market

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/logging"
	"backend/internal/testsupport/fakestocks"
)

// A Monday at 10:47:30 New York time, during regular hours.
var sessionMoment = time.Date(2026, time.November, 30, 15, 47, 30, 0, time.UTC)

func newTestStockHub(t *testing.T, now time.Time) (*StockHub, *fakestocks.Provider, *bytes.Buffer) {
	t.Helper()
	return newPooledStockHub(t, now, testCredentials)
}

// newPooledStockHub returns a hub with one lane per key at the fixed time now. The fake provider
// accepts the first three test keys.
func newPooledStockHub(t *testing.T, now time.Time, keys ...Credentials) (*StockHub, *fakestocks.Provider, *bytes.Buffer) {
	t.Helper()
	provider := fakestocks.New(t)
	provider.AddKey(fakestocks.KeyID2, fakestocks.SecretKey2)
	provider.AddKey(fakestocks.KeyID3, fakestocks.SecretKey3)
	var logs bytes.Buffer
	stocks := NewStocks(provider.REST.URL, []string{provider.Trading.URL}, keys, 5*time.Second, logging.New(&logs, slog.LevelDebug))
	stocks.now = func() time.Time { return now }
	hub := NewStockHub(provider.StreamURL(), keys, stocks, logging.New(&logs, slog.LevelDebug))
	for _, lane := range hub.lanes {
		lane.now = func() time.Time { return now }
	}
	return hub, provider, &logs
}

// subscribedSymbols lists the symbols of a subscription and the slots of the keys serving them.
func subscribedSymbols(subscription *StockSubscription) ([]string, []int) {
	var symbols []string
	var slots []int
	for _, part := range subscription.parts {
		symbols = append(symbols, part.symbols...)
		slots = append(slots, part.lane.slot)
	}
	return symbols, slots
}

// testSymbols returns n distinct two-letter symbols.
func testSymbols(n int) []string {
	symbols := make([]string, n)
	for i := range symbols {
		symbols[i] = string(rune('A'+i/26)) + string(rune('A'+i%26))
	}
	return symbols
}

func runHub(t *testing.T, hub *StockHub) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		hub.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

func nextStockEvent(t *testing.T, events <-chan Event, kind EventKind) Event {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case event := <-events:
			if event.Kind == kind {
				return event
			}
		case <-timeout:
			t.Fatalf("no %s event arrived", kind)
			return Event{}
		}
	}
}

func TestStockHubBuildsTheLiveBarFromSeedAndTrades(t *testing.T) {
	hub, provider, logs := newTestStockHub(t, sessionMoment)
	provider.Minutes = []string{`{"t":"2026-11-30T15:30:00Z","o":103,"h":104,"l":102,"c":103.5,"v":10}`}
	hour, _ := ParseInterval("1h")
	subscription, err := hub.SubscribeChart("AAPL", hour)
	require.NoError(t, err)
	defer subscription.Close()
	runHub(t, hub)

	action := provider.WaitForAction(t)
	assert.Equal(t, "subscribe", action["action"])
	assert.Equal(t, []any{"AAPL"}, action["trades"])
	assert.Equal(t, []any{"AAPL"}, action["bars"])
	assert.Equal(t, StatusLive, nextStockEvent(t, subscription.Events(), EventStatus).Status)

	// Wait until the seed has loaded, then trade within the forming minute.
	lane := hub.lanes[0]
	require.Eventually(t, func() bool {
		lane.mu.Lock()
		defer lane.mu.Unlock()
		topic := lane.topics["AAPL"]
		return topic.charts["1h"].seeded && topic.ticker.seeded
	}, 5*time.Second, 20*time.Millisecond)
	provider.Push(t, `[{"T":"t","S":"AAPL","i":1,"x":"V","p":106,"s":5,"t":"2026-11-30T15:47:10.5Z","c":["@"],"z":"C"},
		{"T":"t","S":"AAPL","i":2,"x":"V","p":200,"s":1,"t":"2026-11-30T21:30:00Z","c":["@"],"z":"C"}]`)

	candle := nextStockEvent(t, subscription.Events(), EventCandle).Candle
	assert.Equal(t, CandleUpdate{
		Symbol: "AAPL", Interval: "1h",
		Candle: Candle{Time: utc(2026, time.November, 30, 15, 30), Open: 103, High: 106, Low: 102, Close: 106, Volume: 15},
	}, candle, "the after-hours trade is ignored")
	ticker := nextStockEvent(t, subscription.Events(), EventTicker).Ticker
	assert.Equal(t, 106.0, ticker.LastPrice)
	assert.InDelta(t, (106-97)/97.0*100, ticker.ChangePercent, 1e-9)
	assert.NotContains(t, logs.String(), fakestocks.SecretKey)
	assert.NotContains(t, logs.String(), fakestocks.KeyID)
}

func TestStockHubSwitchesSymbolsRightAway(t *testing.T) {
	hub, provider, _ := newTestStockHub(t, sessionMoment)
	minute, _ := ParseInterval("1m")
	first, err := hub.SubscribeChart("AAPL", minute)
	require.NoError(t, err)
	runHub(t, hub)
	assert.Equal(t, []any{"AAPL"}, provider.WaitForAction(t)["trades"])

	second, err := hub.SubscribeChart("NVDA", minute)
	require.NoError(t, err)
	defer second.Close()
	first.Close()

	actions := map[string]map[string]any{}
	for len(actions) < 2 {
		action := provider.WaitForAction(t)
		actions[action["action"].(string)] = action
	}
	assert.Equal(t, []any{"NVDA"}, actions["subscribe"]["trades"])
	assert.Equal(t, []any{"AAPL"}, actions["unsubscribe"]["trades"])
	assert.Equal(t, []any{"AAPL"}, actions["unsubscribe"]["bars"])
}

func TestStockHubStaysOfflineWhileTheMarketIsClosed(t *testing.T) {
	saturday := time.Date(2026, time.December, 5, 15, 0, 0, 0, time.UTC)
	hub, provider, _ := newTestStockHub(t, saturday)
	minute, _ := ParseInterval("1m")
	subscription, err := hub.SubscribeChart("AAPL", minute)
	require.NoError(t, err)
	defer subscription.Close()
	runHub(t, hub)

	status := hub.Status()
	assert.Equal(t, StatusClosed, status.Status)
	assert.Equal(t, time.Date(2026, time.December, 7, 14, 30, 0, 0, time.UTC).Unix(), status.NextOpen)
	time.Sleep(300 * time.Millisecond)
	assert.Empty(t, provider.Requests())
	lane := hub.lanes[0]
	lane.mu.Lock()
	defer lane.mu.Unlock()
	assert.False(t, lane.connected, "no connection outside regular hours")
}

func TestStockHubReportsRejectedKeys(t *testing.T) {
	hub, _, _ := newTestStockHub(t, sessionMoment)
	lane := hub.lanes[0]
	lane.credentials = Credentials{KeyID: "PKWRONGKEY000001", SecretKey: "wrong-secret-000000000"}
	lane.topic("AAPL")

	err := lane.session(context.Background())

	require.ErrorIs(t, err, errStreamRejected)
	assert.Contains(t, err.Error(), "402")
	assert.NotContains(t, err.Error(), "wrong-secret")
}

func TestStockHubLimitsTheNumberOfSymbols(t *testing.T) {
	hub, _, _ := newTestStockHub(t, sessionMoment)
	symbols := testSymbols(maxAlpacaSymbols + 1)

	// Tickers take at most stockTickerSlots of the limit and hand the rest back for polling.
	subscription, rest := hub.SubscribeTickers(append([]string{"AA"}, symbols...))
	require.NotNil(t, subscription)
	live, _ := subscribedSymbols(subscription)
	assert.Len(t, live, stockTickerSlots+1, "a repeated symbol takes no second slot")
	assert.Equal(t, symbols[stockTickerSlots:], rest)
	none, rest := hub.SubscribeTickers(symbols[stockTickerSlots:])
	assert.Nil(t, none)
	assert.Len(t, rest, len(symbols)-stockTickerSlots)

	// Charts may use the slots left free.
	minute, _ := ParseInterval("1m")
	for _, symbol := range symbols[stockTickerSlots:maxAlpacaSymbols] {
		chart, err := hub.SubscribeChart(symbol, minute)
		require.NoError(t, err)
		defer chart.Close()
	}
	_, err := hub.SubscribeChart(symbols[maxAlpacaSymbols], minute)
	assert.ErrorIs(t, err, ErrTooManyStreams)
	seconds, _ := ParseInterval("1s")
	_, err = hub.SubscribeChart("AAPL", seconds)
	assert.ErrorIs(t, err, ErrUnsupportedInterval)
}

func TestStockHubOpensTheNextKeysStreamWhenOneIsFull(t *testing.T) {
	hub, provider, logs := newPooledStockHub(t, sessionMoment, testCredentials, testCredentials2)
	provider.OneConnectionPerKey = true
	minute, _ := ParseInterval("1m")
	symbols := testSymbols(2*maxAlpacaSymbols + 1)

	// The first key's lane fills up before the second one opens.
	slots := map[int]int{}
	for _, symbol := range symbols[:2*maxAlpacaSymbols] {
		chart, err := hub.SubscribeChart(symbol, minute)
		require.NoError(t, err, symbol)
		defer chart.Close()
		_, lanes := subscribedSymbols(chart)
		slots[lanes[0]]++
	}
	assert.Equal(t, map[int]int{1: maxAlpacaSymbols, 2: maxAlpacaSymbols}, slots)
	_, err := hub.SubscribeChart(symbols[2*maxAlpacaSymbols], minute)
	assert.ErrorIs(t, err, ErrTooManyStreams, "every key's stream is full")
	again, err := hub.SubscribeChart(symbols[maxAlpacaSymbols], minute)
	require.NoError(t, err, "a symbol a lane streams already needs no room")
	defer again.Close()
	_, lanes := subscribedSymbols(again)
	assert.Equal(t, []int{2}, lanes)

	// Each key's connection subscribes its own symbols.
	runHub(t, hub)
	subscribed := map[string]int{}
	for len(subscribed) < 2 {
		action := provider.WaitForAction(t)
		if action["action"] == "subscribe" {
			subscribed[action["key"].(string)] = len(action["trades"].([]any))
		}
	}
	assert.Equal(t, map[string]int{fakestocks.KeyID: maxAlpacaSymbols, fakestocks.KeyID2: maxAlpacaSymbols}, subscribed)
	assert.Equal(t, StatusLive, nextStockEvent(t, again.Events(), EventStatus).Status)
	assert.NotContains(t, logs.String(), fakestocks.SecretKey2)
}

func TestStockHubSpreadsWatchlistsOverTheKeys(t *testing.T) {
	hub, _, _ := newPooledStockHub(t, sessionMoment, testCredentials, testCredentials2)
	symbols := testSymbols(2*stockTickerSlots + 5)
	minute, _ := ParseInterval("1m")
	chart, err := hub.SubscribeChart(symbols[30], minute)
	require.NoError(t, err)
	defer chart.Close()

	subscription, rest := hub.SubscribeTickers(symbols)

	require.NotNil(t, subscription)
	defer subscription.Close()
	live, lanes := subscribedSymbols(subscription)
	assert.Len(t, live, 2*stockTickerSlots, "the symbol of the chart counts toward its lane's slots")
	assert.ElementsMatch(t, []int{1, 1, 2}, lanes, "first the symbol the first lane streams, then the lanes in order")
	assert.Len(t, rest, 5)
}

func TestStockHubMovesSubscribersOffAKeyTheProviderRefuses(t *testing.T) {
	hub, provider, logs := newPooledStockHub(t, sessionMoment, testCredentials, testCredentials2)
	provider.OneConnectionPerKey = true
	provider.HoldStream(fakestocks.KeyID) // the first key's owner streams with it elsewhere
	minute, _ := ParseInterval("1m")
	first, err := hub.SubscribeChart("AAPL", minute)
	require.NoError(t, err)
	_, lanes := subscribedSymbols(first)
	require.Equal(t, []int{1}, lanes)
	runHub(t, hub)

	select {
	case <-first.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the subscription on the refused key did not end")
	}
	first.Close()

	// The browser reconnects and lands on the second key's stream.
	second, err := hub.SubscribeChart("AAPL", minute)
	require.NoError(t, err)
	defer second.Close()
	_, lanes = subscribedSymbols(second)
	assert.Equal(t, []int{2}, lanes)
	for {
		action := provider.WaitForAction(t)
		if action["action"] == "subscribe" {
			assert.Equal(t, fakestocks.KeyID2, action["key"])
			break
		}
	}
	assert.Contains(t, logs.String(), "406")
	assert.Contains(t, logs.String(), `"key_slot":1`)
}
