// Package fakemarket imitates the market data provider (REST and WebSocket) with synthetic data,
// so HTTP integration tests never call the real exchange. It is imported by tests only.
package fakemarket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const exchangeInfo = `{"symbols":[
 {"symbol":"BTCUSDT","status":"TRADING","baseAsset":"BTC","quoteAsset":"USDT","filters":[{"filterType":"PRICE_FILTER","tickSize":"0.01000000"}]},
 {"symbol":"ETHUSDT","status":"TRADING","baseAsset":"ETH","quoteAsset":"USDT","filters":[{"filterType":"PRICE_FILTER","tickSize":"0.01000000"}]}
]}`

const klines = `[[1700000000000,"100","110","90","105","12",1700000059999,"0",1,"0","0","0"]]`

const tickers = `[{"symbol":"BTCUSDT","lastPrice":"105","openPrice":"100","highPrice":"110","lowPrice":"95",
 "volume":"1000","quoteVolume":"100000","priceChangePercent":"5.0"}]`

// allTickers is the compact form of every symbol's statistics, including one the catalog lacks.
const allTickers = `[
 {"symbol":"BTCUSDT","lastPrice":"105","openPrice":"100","highPrice":"110","lowPrice":"90","volume":"1000","quoteVolume":"100000","count":500},
 {"symbol":"ETHUSDT","lastPrice":"45","openPrice":"50","highPrice":"52","lowPrice":"40","volume":"100","quoteVolume":"5000","count":50},
 {"symbol":"GONEUSDT","lastPrice":"1","openPrice":"1","highPrice":"1","lowPrice":"1","volume":"0","quoteVolume":"0","count":0}
]`

// depth is a small order book around 105.
const depth = `{"lastUpdateId":1,"bids":[["104.90","2"],["104.50","1"]],"asks":[["105.10","1"],["106.00","3"]]}`

// openInterest is the history of the one perpetual the provider lists (BTCUSDT unless a test
// lists another with ListPerpetual); other symbols have none.
const openInterest = `[
 {"symbol":"BTCUSDT","sumOpenInterest":"1000","sumOpenInterestValue":"105000","timestamp":1700000000000},
 {"symbol":"BTCUSDT","sumOpenInterest":"1200","sumOpenInterestValue":"127200","timestamp":1700000900000}
]`

// openInterestHourly is the same perpetual's hourly history: five readings from 20:00 to midnight
// (UTC), so the first and the last are also four-hourly ones.
const openInterestHourly = `[
 {"symbol":"BTCUSDT","sumOpenInterest":"900","sumOpenInterestValue":"90000","timestamp":1699992000000},
 {"symbol":"BTCUSDT","sumOpenInterest":"950","sumOpenInterestValue":"96900","timestamp":1699995600000},
 {"symbol":"BTCUSDT","sumOpenInterest":"940","sumOpenInterestValue":"97760","timestamp":1699999200000},
 {"symbol":"BTCUSDT","sumOpenInterest":"1100","sumOpenInterestValue":"115500","timestamp":1700002800000},
 {"symbol":"BTCUSDT","sumOpenInterest":"1150","sumOpenInterestValue":"121900","timestamp":1700006400000}
]`

// Provider is a fake REST API plus a fake combined-stream WebSocket endpoint.
type Provider struct {
	REST     *httptest.Server
	Stream   *httptest.Server
	failREST atomic.Bool
	// perpetual is the contract with an open interest history; nil: BTCUSDT.
	perpetual atomic.Pointer[string]

	mu          sync.Mutex
	streamConns []*websocket.Conn
	subscribed  chan []string
	// connected receives the path and query of each new stream connection.
	connected chan string
}

// New starts both fake endpoints; they stop when the test ends.
func New(t *testing.T) *Provider {
	t.Helper()
	provider := &Provider{subscribed: make(chan []string, 16), connected: make(chan string, 16)}
	provider.REST = httptest.NewServer(http.HandlerFunc(provider.serveREST))
	provider.Stream = httptest.NewServer(http.HandlerFunc(provider.serveStream))
	t.Cleanup(func() {
		provider.Stream.Close()
		provider.REST.Close()
	})
	return provider
}

// StreamURL returns the ws:// address of the fake stream endpoint.
func (p *Provider) StreamURL() string {
	return "ws" + strings.TrimPrefix(p.Stream.URL, "http")
}

// ListPerpetual makes symbol the only contract with an open interest history.
func (p *Provider) ListPerpetual(symbol string) {
	p.perpetual.Store(&symbol)
}

// FailREST makes every REST call answer 502 from now on.
func (p *Provider) FailREST() {
	p.failREST.Store(true)
}

// WaitForSubscribe returns the stream names of the next SUBSCRIBE message.
func (p *Provider) WaitForSubscribe(t *testing.T) []string {
	t.Helper()
	select {
	case streams := <-p.subscribed:
		return streams
	case <-time.After(5 * time.Second):
		t.Fatal("no SUBSCRIBE message arrived at the fake provider")
		return nil
	}
}

// WaitForConnection returns the path and query of the next stream connection, e.g. the streams a
// client names in the address.
func (p *Provider) WaitForConnection(t *testing.T) string {
	t.Helper()
	select {
	case target := <-p.connected:
		return target
	case <-time.After(5 * time.Second):
		t.Fatal("no client connected to the fake stream")
		return ""
	}
}

// Push sends a combined-stream message to every connected client.
func (p *Provider) Push(t *testing.T, stream, data string) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, conn := range p.streamConns {
		message := `{"stream":"` + stream + `","data":` + data + `}`
		if err := conn.Write(context.Background(), websocket.MessageText, []byte(message)); err != nil {
			t.Fatalf("push to fake stream: %v", err)
		}
	}
}

func (p *Provider) serveREST(w http.ResponseWriter, r *http.Request) {
	if p.failREST.Load() {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	switch r.URL.Path {
	case "/api/v3/exchangeInfo":
		_, _ = w.Write([]byte(exchangeInfo))
	case "/api/v3/klines":
		_, _ = w.Write([]byte(klines))
	case "/api/v3/depth":
		_, _ = w.Write([]byte(depth))
	case "/futures/data/openInterestHist":
		listed := "BTCUSDT"
		if perpetual := p.perpetual.Load(); perpetual != nil {
			listed = *perpetual
		}
		switch {
		case r.URL.Query().Get("symbol") != listed:
			_, _ = w.Write([]byte("[]"))
		case r.URL.Query().Get("period") == "1h":
			_, _ = w.Write([]byte(openInterestHourly))
		default:
			_, _ = w.Write([]byte(openInterest))
		}
	case "/api/v3/ticker/24hr":
		if r.URL.Query().Has("symbols") {
			_, _ = w.Write([]byte(tickers))
		} else {
			_, _ = w.Write([]byte(allTickers))
		}
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (p *Provider) serveStream(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	p.mu.Lock()
	p.streamConns = append(p.streamConns, conn)
	p.mu.Unlock()
	select {
	case p.connected <- r.URL.RequestURI():
	default: // nobody waits for it
	}
	for {
		_, data, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		if streams, ok := parseSubscribe(string(data)); ok {
			p.subscribed <- streams
		}
	}
}

// parseSubscribe extracts the params of a SUBSCRIBE message without a JSON dependency on the
// production types.
func parseSubscribe(message string) ([]string, bool) {
	if !strings.Contains(message, `"SUBSCRIBE"`) {
		return nil, false
	}
	start := strings.Index(message, `"params":[`)
	if start < 0 {
		return nil, false
	}
	rest := message[start+len(`"params":[`):]
	end := strings.Index(rest, "]")
	if end < 0 {
		return nil, false
	}
	var streams []string
	for _, part := range strings.Split(rest[:end], ",") {
		streams = append(streams, strings.Trim(part, `" `))
	}
	return streams, true
}
