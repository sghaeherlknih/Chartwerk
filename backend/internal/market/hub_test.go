package market

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/logging"
)

// fakeStream imitates the provider's combined-stream WebSocket endpoint. It records control
// messages and lets the test push stream payloads or drop the connection.
type fakeStream struct {
	server *httptest.Server
	mu     sync.Mutex
	conns  []*websocket.Conn
	calls  []controlMessage
	notify chan controlMessage
}

type controlMessage struct {
	Method string   `json:"method"`
	Params []string `json:"params"`
	ID     int      `json:"id"`
}

func newFakeStream(t *testing.T) *fakeStream {
	t.Helper()
	fake := &fakeStream{notify: make(chan controlMessage, 32)}
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		fake.mu.Lock()
		fake.conns = append(fake.conns, conn)
		fake.mu.Unlock()
		for {
			_, data, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			var message controlMessage
			if json.Unmarshal(data, &message) == nil {
				fake.mu.Lock()
				fake.calls = append(fake.calls, message)
				fake.mu.Unlock()
				fake.notify <- message
				_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"result":null,"id":`+jsonNumber(message.ID)+`}`))
			}
		}
	}))
	t.Cleanup(fake.server.Close)
	return fake
}

func jsonNumber(n int) string {
	encoded, _ := json.Marshal(n)
	return string(encoded)
}

func (f *fakeStream) url() string {
	return "ws" + strings.TrimPrefix(f.server.URL, "http")
}

// latestConn returns the most recent provider connection.
func (f *fakeStream) latestConn(t *testing.T) *websocket.Conn {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	require.NotEmpty(t, f.conns)
	return f.conns[len(f.conns)-1]
}

func (f *fakeStream) push(t *testing.T, stream, data string) {
	t.Helper()
	payload := `{"stream":"` + stream + `","data":` + data + `}`
	require.NoError(t, f.latestConn(t).Write(context.Background(), websocket.MessageText, []byte(payload)))
}

func (f *fakeStream) waitForControl(t *testing.T, method string) controlMessage {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case message := <-f.notify:
			if message.Method == method {
				return message
			}
		case <-deadline:
			t.Fatalf("no %s message arrived", method)
		}
	}
}

func startHub(t *testing.T, fake *fakeStream) (*Hub, *bytes.Buffer) {
	t.Helper()
	logs := &bytes.Buffer{}
	hub := NewHub(fake.url(), logging.New(logs, slog.LevelDebug))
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
	return hub, logs
}

func nextEvent(t *testing.T, subscription *Subscription, kind EventKind) Event {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case event := <-subscription.Events():
			if event.Kind == kind {
				return event
			}
		case <-deadline:
			t.Fatalf("no %s event arrived", kind)
		}
	}
}

// syntheticKline mirrors the provider's full payload, including the keys that differ from others
// only in case (T, L, V, Q, B) - they must not overwrite t, l, v.
const syntheticKline = `{"e":"kline","E":1700000030123,"s":"BTCUSDT","k":{"t":1700000000000,"T":1700000059999,` +
	`"s":"BTCUSDT","i":"1m","f":100,"L":200,"o":"100","c":"105","h":"110","l":"90","v":"7.5","n":100,` +
	`"x":false,"q":"787.5","V":"3.25","Q":"341.25","B":"0"}}`

func TestHubSubscribesUpstreamAndDeliversCandles(t *testing.T) {
	fake := newFakeStream(t)
	hub, _ := startHub(t, fake)

	subscription, err := hub.Subscribe(CandleStream("BTCUSDT", "1m"), TickerStream("BTCUSDT"))
	require.NoError(t, err)
	defer subscription.Close()

	subscribe := fake.waitForControl(t, "SUBSCRIBE")
	assert.ElementsMatch(t, []string{"btcusdt@kline_1m", "btcusdt@miniTicker"}, subscribe.Params)
	assert.Equal(t, StatusLive, nextEvent(t, subscription, EventStatus).Status)

	fake.push(t, "btcusdt@kline_1m", syntheticKline)
	event := nextEvent(t, subscription, EventCandle)

	assert.Equal(t, CandleUpdate{
		Symbol: "BTCUSDT", Interval: "1m",
		Candle: Candle{Time: 1700000000, Open: 100, High: 110, Low: 90, Close: 105, Volume: 7.5, BuyVolume: ptr(3.25)},
	}, event.Candle)
	assert.Equal(t, StatusLive, hub.Status())
}

func TestHubDeliversTickers(t *testing.T) {
	fake := newFakeStream(t)
	hub, _ := startHub(t, fake)
	subscription, err := hub.Subscribe(TickerStream("ETHUSDT"))
	require.NoError(t, err)
	defer subscription.Close()
	fake.waitForControl(t, "SUBSCRIBE")

	fake.push(t, "ethusdt@miniTicker", `{"e":"24hrMiniTicker","E":1700000030123,"s":"ETHUSDT","c":"110","o":"100","h":"120","l":"95","v":"5","q":"550"}`)
	event := nextEvent(t, subscription, EventTicker)

	assert.Equal(t, "ETHUSDT", event.Ticker.Symbol)
	assert.InDelta(t, 10.0, event.Ticker.ChangePercent, 1e-9)
}

func TestHubSharesStreamsAndUnsubscribesWhenTheLastSubscriberLeaves(t *testing.T) {
	fake := newFakeStream(t)
	hub, _ := startHub(t, fake)
	stream := CandleStream("BTCUSDT", "5m")
	keep := CandleStream("ETHUSDT", "5m")

	first, err := hub.Subscribe(stream, keep)
	require.NoError(t, err)
	defer first.Close()
	fake.waitForControl(t, "SUBSCRIBE")
	second, err := hub.Subscribe(stream)
	require.NoError(t, err)

	second.Close()
	select {
	case message := <-fake.notify:
		t.Fatalf("no control message expected while a subscriber remains, got %v", message)
	case <-time.After(500 * time.Millisecond):
	}

	first.Close()
	assert.Eventually(t, func() bool { return hub.topicCount() == 0 }, 2*time.Second, 20*time.Millisecond)
}

func TestHubReconnectsAndResubscribesAfterADroppedConnection(t *testing.T) {
	fake := newFakeStream(t)
	hub, logs := startHub(t, fake)
	subscription, err := hub.Subscribe(CandleStream("BTCUSDT", "1m"))
	require.NoError(t, err)
	defer subscription.Close()
	fake.waitForControl(t, "SUBSCRIBE")
	nextEvent(t, subscription, EventStatus)

	require.NoError(t, fake.latestConn(t).Close(websocket.StatusGoingAway, "provider maintenance"))

	assert.Equal(t, StatusReconnecting, nextEvent(t, subscription, EventStatus).Status)
	resubscribe := fake.waitForControl(t, "SUBSCRIBE")
	assert.Equal(t, []string{"btcusdt@kline_1m"}, resubscribe.Params)
	assert.Equal(t, StatusLive, nextEvent(t, subscription, EventStatus).Status)
	assert.Contains(t, logs.String(), "market.stream_disconnected")
}

func TestHubIgnoresMalformedMessages(t *testing.T) {
	fake := newFakeStream(t)
	hub, logs := startHub(t, fake)
	subscription, err := hub.Subscribe(CandleStream("BTCUSDT", "1m"))
	require.NoError(t, err)
	defer subscription.Close()
	fake.waitForControl(t, "SUBSCRIBE")

	require.NoError(t, fake.latestConn(t).Write(context.Background(), websocket.MessageText, []byte("not json")))
	fake.push(t, "btcusdt@kline_1m", `{"k":{"o":"x"}}`)
	fake.push(t, "btcusdt@kline_1m", syntheticKline)

	event := nextEvent(t, subscription, EventCandle)
	assert.Equal(t, 105.0, event.Candle.Candle.Close, "valid messages still arrive after broken ones")
	assert.Contains(t, logs.String(), "market.stream_message_malformed")
}

func TestParseKlineEventRejectsIncompletePayloads(t *testing.T) {
	for name, payload := range map[string]string{
		"not an object":   `[1,2,3]`,
		"missing body":    `{"s":"BTCUSDT"}`,
		"missing close":   `{"s":"BTCUSDT","k":{"t":1,"i":"1m","o":"1","h":"1","l":"1","v":"1","x":false}}`,
		"number as price": `{"s":"BTCUSDT","k":{"t":1,"i":"1m","o":1,"h":"1","l":"1","c":"1","v":"1","x":false}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parseKlineEvent([]byte(payload))
			assert.Error(t, err)
		})
	}
}

func TestHubLimitsTheNumberOfStreams(t *testing.T) {
	hub := NewHub("ws://127.0.0.1:1", logging.New(&bytes.Buffer{}, slog.LevelInfo))
	streams := make([]string, maxHubStreams)
	for i := range streams {
		streams[i] = "stream-" + jsonNumber(i)
	}
	subscription, err := hub.Subscribe(streams...)
	require.NoError(t, err)

	_, err = hub.Subscribe("one-too-many")
	assert.ErrorIs(t, err, ErrTooManyStreams)

	subscription.Close()
	_, err = hub.Subscribe("one-too-many")
	assert.NoError(t, err)
}

func TestSlowSubscribersDoNotBlockOthers(t *testing.T) {
	hub := NewHub("ws://127.0.0.1:1", logging.New(&bytes.Buffer{}, slog.LevelInfo))
	stream := CandleStream("BTCUSDT", "1m")
	slow, err := hub.Subscribe(stream)
	require.NoError(t, err)
	fast, err := hub.Subscribe(stream)
	require.NoError(t, err)

	done := make(chan struct{})
	go func() {
		for range subscriberBufferSize * 3 {
			hub.deliver(stream, Event{Kind: EventCandle})
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("delivery blocked on a subscriber that does not read")
	}
	assert.Len(t, slow.events, subscriberBufferSize)
	assert.Len(t, fast.events, subscriberBufferSize)
}

func TestHubStopsWhenItsContextEnds(t *testing.T) {
	hub := NewHub("ws://127.0.0.1:1", logging.New(&bytes.Buffer{}, slog.LevelInfo))
	_, err := hub.Subscribe(CandleStream("BTCUSDT", "1m"))
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		hub.Run(ctx)
		close(done)
	}()
	cancel()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("hub did not stop after its context was cancelled")
	}
}
