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

const klines = `[[1700000000000,"100","110","90","105","12",1700000059999,"0",1,"7","0","0"]]`

const tickers = `[{"symbol":"BTCUSDT","lastPrice":"105","openPrice":"100","highPrice":"110","lowPrice":"95",
 "volume":"1000","quoteVolume":"100000","priceChangePercent":"5.0"}]`

// allTickers is the compact form of every symbol's statistics, including one the catalog lacks.
const allTickers = `[
 {"symbol":"BTCUSDT","lastPrice":"105","openPrice":"100","highPrice":"110","lowPrice":"90","volume":"1000","quoteVolume":"100000","count":500},
 {"symbol":"ETHUSDT","lastPrice":"45","openPrice":"50","highPrice":"52","lowPrice":"40","volume":"100","quoteVolume":"5000","count":50},
 {"symbol":"GONEUSDT","lastPrice":"1","openPrice":"1","highPrice":"1","lowPrice":"1","volume":"0","quoteVolume":"0","count":0}
]`

// futuresExchangeInfo lists the futures provider's contracts: the gold contract, a commodity the
// app does not offer and a coin's perpetual.
const futuresExchangeInfo = `{"symbols":[
 {"symbol":"XAUUSDT","status":"TRADING","contractType":"TRADIFI_PERPETUAL","underlyingType":"COMMODITY","baseAsset":"XAU","quoteAsset":"USDT","filters":[{"filterType":"PRICE_FILTER","tickSize":"0.01"}]},
 {"symbol":"NATGASUSDT","status":"TRADING","contractType":"TRADIFI_PERPETUAL","underlyingType":"COMMODITY","baseAsset":"NATGAS","quoteAsset":"USDT","filters":[]},
 {"symbol":"BTCUSDT","status":"TRADING","contractType":"PERPETUAL","underlyingType":"COIN","baseAsset":"BTC","quoteAsset":"USDT","filters":[]}
]}`

// futuresKlines is one minute bar of the gold contract.
const futuresKlines = `[[1700000000000,"2000","2010","1990","2005","3",1700000059999,"6000",9,"2","4000","0"]]`

// futuresTicker is the gold contract's 24h statistics.
const futuresTicker = `{"symbol":"XAUUSDT","lastPrice":"2005","openPrice":"2000","highPrice":"2010","lowPrice":"1990",
 "volume":"30","quoteVolume":"60000","priceChangePercent":"0.25","count":90}`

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

// funding is the settled funding of the listed perpetual: three eight-hourly settlements.
const funding = `[
 {"symbol":"BTCUSDT","fundingTime":1699977600000,"fundingRate":"0.00010000","markPrice":"100"},
 {"symbol":"BTCUSDT","fundingTime":1700006400000,"fundingRate":"-0.00002500","markPrice":"101"},
 {"symbol":"BTCUSDT","fundingTime":1700035200000,"fundingRate":"0.00005000","markPrice":"102"}
]`

// fundingEstimate is the listed perpetual's rate for its next settlement.
const fundingEstimate = `{"symbol":"BTCUSDT","markPrice":"105","indexPrice":"104.9","lastFundingRate":"0.00007500",
 "interestRate":"0.00010000","nextFundingTime":1700064000000,"time":1700040000000}`

// premiumKlines are three fifteen-minute bars of the listed perpetual's premium index, from
// 00:00 to 00:30 (UTC) of 2023-11-15, so they make up one 45-minute bar.
const premiumKlines = `[
 [1700006400000,"0.0010","0.0020","0.0005","0.0015","0",1700007299999,"0",60,"0","0","0"],
 [1700007300000,"0.0015","0.0030","0.0010","0.0012","0",1700008199999,"0",60,"0","0","0"],
 [1700008200000,"0.0012","0.0014","-0.0004","-0.0002","0",1700009099999,"0",60,"0","0","0"]
]`

// basis is two hourly readings of BTCUSDT's quarterly contract: 0.5 % above the index of 100,
// then 0.25 % below.
const basis = `[
 {"indexPrice":"100","contractType":"CURRENT_QUARTER","basisRate":"0.0050","futuresPrice":"100.5","annualizedBasisRate":"0.0600","basis":"0.5","pair":"BTCUSDT","timestamp":1699999200000},
 {"indexPrice":"100","contractType":"CURRENT_QUARTER","basisRate":"-0.0025","futuresPrice":"99.75","annualizedBasisRate":"-0.0300","basis":"-0.25","pair":"BTCUSDT","timestamp":1700002800000}
]`

// coinbaseCandles are Coinbase's one-minute candles around the provider's one bar (1700000000,
// close 105), newest first: [time, low, high, open, close, volume]. Other products answer 404.
const coinbaseCandles = `[[1700000040,104,106,105,105.21,3],[1699999980,104,106,105,104.9,2],[1699999920,104,106,105,104.8,1]]`

// Provider is a fake REST API plus a fake combined-stream WebSocket endpoint.
type Provider struct {
	REST     *httptest.Server
	Stream   *httptest.Server
	failREST atomic.Bool
	// failedVenues answer 502 (venues.go); guarded by mu.
	failedVenues map[string]bool
	bybitHistory atomic.Int64
	// perpetual is the one contract the provider lists (open interest, funding, premium); nil:
	// BTCUSDT.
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
	provider := &Provider{subscribed: make(chan []string, 16), connected: make(chan string, 16), failedVenues: map[string]bool{}}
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

// ListPerpetual makes symbol the only contract the provider lists.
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
	if serveBinanceUSDC(w, r) || p.serveVenue(w, r) {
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
		switch {
		case r.URL.Query().Get("symbol") != p.listedPerpetual():
			_, _ = w.Write([]byte("[]"))
		case r.URL.Query().Get("period") == "1h":
			_, _ = w.Write([]byte(openInterestHourly))
		default:
			_, _ = w.Write([]byte(openInterest))
		}
	case "/futures/data/basis":
		if r.URL.Query().Get("pair") != "BTCUSDT" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":-4144,"msg":"Invalid pair."}`))
			return
		}
		_, _ = w.Write([]byte(basis))
	case "/products/BTC-USD/candles":
		_, _ = w.Write([]byte(coinbaseCandles))
	case "/fapi/v1/fundingRate":
		p.servePerpetual(w, r, funding)
	case "/fapi/v1/premiumIndexKlines":
		p.servePerpetual(w, r, premiumKlines)
	case "/fapi/v1/openInterest":
		if r.URL.Query().Get("symbol") != p.listedPerpetual() {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":-1121,"msg":"Invalid symbol."}`))
			return
		}
		_, _ = w.Write([]byte(`{"symbol":"` + p.listedPerpetual() + `","openInterest":"100","time":1700000000000}`))
	case "/fapi/v1/premiumIndex":
		if r.URL.Query().Get("symbol") != p.listedPerpetual() {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":-1121,"msg":"Invalid symbol."}`))
			return
		}
		_, _ = w.Write([]byte(fundingEstimate))
	case "/fapi/v1/exchangeInfo":
		_, _ = w.Write([]byte(futuresExchangeInfo))
	case "/fapi/v1/klines":
		_, _ = w.Write([]byte(futuresKlines))
	case "/fapi/v1/ticker/24hr":
		_, _ = w.Write([]byte(futuresTicker))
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

// listedPerpetual is the one contract the provider lists.
func (p *Provider) listedPerpetual() string {
	if perpetual := p.perpetual.Load(); perpetual != nil {
		return *perpetual
	}
	return "BTCUSDT"
}

// servePerpetual answers body for the listed contract and, like the provider, an empty list for
// any other.
func (p *Provider) servePerpetual(w http.ResponseWriter, r *http.Request, body string) {
	if r.URL.Query().Get("symbol") != p.listedPerpetual() {
		_, _ = w.Write([]byte("[]"))
		return
	}
	_, _ = w.Write([]byte(body))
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
