// Package fakestocks imitates the stock data provider (Alpaca Market Data: REST and the IEX
// WebSocket stream, plus the asset list of the trading API) with synthetic data, so tests never
// call the real service. Bars are served within the requested start and end, from every feed
// alike. It is imported by tests only.
package fakestocks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Test credentials accepted by the fake (not real keys). The second and third pair are accepted
// once added with AddKey.
const (
	KeyID     = "PKTESTKEY0000001"
	SecretKey = "fake-secret-for-tests-only-0000000000000"

	KeyID2     = "PKTESTKEY0000002"
	SecretKey2 = "fake-secret-for-tests-only-0000000000002"
	KeyID3     = "PKTESTKEY0000003"
	SecretKey3 = "fake-secret-for-tests-only-0000000000003"
)

// rateWindow is the fake's rate limit window; its minutes start when the fake starts.
const rateWindow = time.Minute

// Bars of Monday 2026-11-30 (New York is UTC-5): a pre-market bar the app must drop, then the
// first two regular-hours hours in 30-minute bars.
var bars30 = []string{
	`{"t":"2026-11-30T14:00:00Z","o":99,"h":99.5,"l":98,"c":99,"v":100}`,
	`{"t":"2026-11-30T14:30:00Z","o":100,"h":102,"l":99,"c":101,"v":1000}`,
	`{"t":"2026-11-30T15:00:00Z","o":101,"h":104,"l":100,"c":103,"v":800}`,
	`{"t":"2026-11-30T15:30:00Z","o":103,"h":103.5,"l":101,"c":102,"v":600}`,
	`{"t":"2026-11-30T16:00:00Z","o":102,"h":105,"l":101.5,"c":104,"v":700}`,
}

// Day bars are stamped with midnight New York time.
var bars1Day = []string{
	`{"t":"2026-11-27T05:00:00Z","o":95,"h":98,"l":94,"c":97,"v":5000}`,
	`{"t":"2026-11-30T05:00:00Z","o":100,"h":105,"l":98,"c":104,"v":6000}`,
}

// DefaultAssets is the asset list the fake trading API serves: stocks the catalog lists (Circle,
// Ford with a one-letter symbol, a share class with a dot, a stock named like a crypto pair) and
// entries it must leave out (over the counter, untradable, inactive, a crypto asset, a malformed
// symbol).
var DefaultAssets = []string{
	`{"symbol":"CRCL","name":"Circle Internet Group, Inc.","exchange":"NYSE","class":"us_equity","status":"active","tradable":true}`,
	`{"symbol":"F","name":"Ford Motor Company Common Stock","exchange":"NYSE","class":"us_equity","status":"active","tradable":true}`,
	`{"symbol":"BRK.B","name":"BERKSHIRE HATHAWAY Class B","exchange":"NYSE","class":"us_equity","status":"active","tradable":true}`,
	`{"symbol":"IREN","name":"IREN Limited Ordinary Shares","exchange":"NASDAQ","class":"us_equity","status":"active","tradable":true}`,
	`{"symbol":"ETHUSDT","name":"Ether Tracking Shares","exchange":"ARCA","class":"us_equity","status":"active","tradable":true}`,
	`{"symbol":"AAPL","name":"Apple Inc. Common Stock","exchange":"NASDAQ","class":"us_equity","status":"active","tradable":true}`,
	`{"symbol":"OTCX","name":"Over The Counter Corp","exchange":"OTC","class":"us_equity","status":"active","tradable":true}`,
	`{"symbol":"NOTR","name":"Not Tradable Inc","exchange":"NYSE","class":"us_equity","status":"active","tradable":false}`,
	`{"symbol":"GONE","name":"Gone Inc","exchange":"NYSE","class":"us_equity","status":"inactive","tradable":true}`,
	`{"symbol":"BTC/USD","name":"Bitcoin","exchange":"CRYPTO","class":"crypto","status":"active","tradable":true}`,
	`{"symbol":"BAD SYMBOL","name":"Malformed","exchange":"NYSE","class":"us_equity","status":"active","tradable":true}`,
}

const snapshot = `{"latestTrade":{"t":"2026-11-30T16:10:00Z","p":104.5,"s":10},
 "dailyBar":{"t":"2026-11-30T05:00:00Z","o":100,"h":105,"l":98,"c":104,"v":6000},
 "prevDailyBar":{"t":"2026-11-27T05:00:00Z","o":95,"h":98,"l":94,"c":97,"v":5000}}`

// Provider is a fake REST API plus a fake stream endpoint and a fake trading API (asset list).
type Provider struct {
	REST    *httptest.Server
	Stream  *httptest.Server
	Trading *httptest.Server

	mu       sync.Mutex
	conns    []*websocket.Conn
	requests []*http.Request
	actions  chan map[string]any
	// Minute bars returned for "1Min" requests (seeds), as JSON objects.
	Minutes []string
	// RefuseSIP answers requests for the full-market feed with 403, as the provider does for a
	// plan or range that does not cover it.
	RefuseSIP bool
	// Assets is the asset list (JSON objects); FailAssets answers it with 500 instead.
	Assets        []string
	FailAssets    bool
	assetRequests int

	// keys are the accepted key pairs (ID to secret).
	keys map[string]string
	// RateLimit, when set, is the number of market data requests a key may make per minute: the
	// answers carry the provider's X-RateLimit headers, and requests beyond it get 429.
	// UsedElsewhere counts requests a key's owner made with it outside the app this minute.
	RateLimit     int
	UsedElsewhere map[string]int
	started       time.Time
	used          map[string]int
	byKey         map[string]int
	// OneConnectionPerKey refuses a second stream connection with the same key (code 406), as
	// the provider's free plan does.
	OneConnectionPerKey bool
	streaming           map[string]bool
}

// New starts both fake endpoints; they stop when the test ends.
func New(t *testing.T) *Provider {
	t.Helper()
	provider := &Provider{
		actions: make(chan map[string]any, 64), Assets: slices.Clone(DefaultAssets),
		keys: map[string]string{KeyID: SecretKey}, UsedElsewhere: map[string]int{}, started: time.Now(),
		used: map[string]int{}, byKey: map[string]int{}, streaming: map[string]bool{},
	}
	provider.REST = httptest.NewServer(http.HandlerFunc(provider.serveREST))
	provider.Stream = httptest.NewServer(http.HandlerFunc(provider.serveStream))
	provider.Trading = httptest.NewServer(http.HandlerFunc(provider.serveTrading))
	t.Cleanup(func() {
		provider.Trading.Close()
		provider.Stream.Close()
		provider.REST.Close()
	})
	return provider
}

// StreamURL returns the ws:// address of the fake stream endpoint.
func (p *Provider) StreamURL() string {
	return "ws" + strings.TrimPrefix(p.Stream.URL, "http")
}

// AddKey makes the fake accept another key pair.
func (p *Provider) AddKey(keyID, secret string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.keys[keyID] = secret
}

// RequestsByKey returns how many market data requests each key ID made (accepted or not).
func (p *Provider) RequestsByKey() map[string]int {
	p.mu.Lock()
	defer p.mu.Unlock()
	counts := make(map[string]int, len(p.byKey))
	for key, count := range p.byKey {
		counts[key] = count
	}
	return counts
}

// accepts reports whether the request carries an accepted key pair. Callers hold p.mu.
func (p *Provider) accepts(keyID, secret string) bool {
	known, ok := p.keys[keyID]
	return ok && known == secret
}

// AssetRequests returns how often the asset list was asked for.
func (p *Provider) AssetRequests() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.assetRequests
}

// SetAssets replaces the asset list; fail makes it answer with 500.
func (p *Provider) SetAssets(assets []string, fail bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.Assets, p.FailAssets = assets, fail
}

// Requests returns the market data requests received so far (not the asset list's).
func (p *Provider) Requests() []*http.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.requests)
}

// WaitForAction returns the next subscribe or unsubscribe message.
func (p *Provider) WaitForAction(t *testing.T) map[string]any {
	t.Helper()
	select {
	case action := <-p.actions:
		return action
	case <-time.After(5 * time.Second):
		t.Fatal("no subscribe message arrived at the fake stock stream")
		return nil
	}
}

// Push sends a raw message (a JSON array) to every authenticated client.
func (p *Provider) Push(t *testing.T, message string) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, conn := range p.conns {
		if err := conn.Write(context.Background(), websocket.MessageText, []byte(message)); err != nil {
			t.Fatalf("push to fake stock stream: %v", err)
		}
	}
}

func (p *Provider) serveREST(w http.ResponseWriter, r *http.Request) {
	keyID := r.Header.Get("APCA-API-KEY-ID")
	p.mu.Lock()
	p.requests = append(p.requests, r)
	p.byKey[keyID]++
	minutes := slices.Clone(p.Minutes)
	refuseSIP := p.RefuseSIP
	accepted := p.accepts(keyID, r.Header.Get("APCA-API-SECRET-KEY"))
	limited := false
	if accepted && p.RateLimit > 0 {
		windows := int64(time.Since(p.started) / rateWindow)
		reset := p.started.Add(time.Duration(windows+1) * rateWindow)
		p.used[keyID]++
		remaining := p.RateLimit - p.UsedElsewhere[keyID] - p.used[keyID]
		limited = remaining < 0
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(p.RateLimit))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(max(remaining, 0)))
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
	}
	p.mu.Unlock()
	if !accepted {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if limited {
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	query := r.URL.Query()
	switch {
	case r.URL.Path == "/v2/stocks/snapshots":
		parts := make([]string, 0)
		for _, symbol := range strings.Split(query.Get("symbols"), ",") {
			parts = append(parts, `"`+symbol+`":`+snapshot)
		}
		_, _ = w.Write([]byte("{" + strings.Join(parts, ",") + "}"))
	case strings.HasPrefix(r.URL.Path, "/v2/stocks/") && strings.HasSuffix(r.URL.Path, "/bars"):
		if refuseSIP && query.Get("feed") == "sip" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		var all []string
		switch query.Get("timeframe") {
		case "30Min":
			all = bars30
		case "1Day":
			all = bars1Day
		case "1Min":
			all = minutes
		}
		rows := inRange(all, query.Get("start"), query.Get("end"))
		if query.Get("sort") == "desc" {
			slices.Reverse(rows)
		}
		_, _ = w.Write([]byte(`{"bars":[` + strings.Join(rows, ",") + `],"symbol":"X","next_page_token":null}`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (p *Provider) serveTrading(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	p.assetRequests++
	assets, fail := slices.Clone(p.Assets), p.FailAssets
	p.mu.Unlock()
	p.mu.Lock()
	accepted := p.accepts(r.Header.Get("APCA-API-KEY-ID"), r.Header.Get("APCA-API-SECRET-KEY"))
	p.mu.Unlock()
	if !accepted {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	query := r.URL.Query()
	switch {
	case r.URL.Path != "/v2/assets" || query.Get("status") != "active" || query.Get("asset_class") != "us_equity":
		w.WriteHeader(http.StatusNotFound)
	case fail:
		w.WriteHeader(http.StatusInternalServerError)
	default:
		_, _ = w.Write([]byte("[" + strings.Join(assets, ",") + "]"))
	}
}

// inRange keeps the rows whose time lies within start and end (RFC 3339, both included; an empty
// or unreadable bound does not limit).
func inRange(rows []string, start, end string) []string {
	from, fromErr := time.Parse(time.RFC3339, start)
	to, toErr := time.Parse(time.RFC3339, end)
	kept := make([]string, 0, len(rows))
	for _, row := range rows {
		var bar struct {
			Time time.Time `json:"t"`
		}
		if json.Unmarshal([]byte(row), &bar) != nil {
			continue
		}
		if (fromErr == nil && bar.Time.Before(from)) || (toErr == nil && bar.Time.After(to)) {
			continue
		}
		kept = append(kept, row)
	}
	return kept
}

func (p *Provider) serveStream(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ctx := r.Context()
	if err := conn.Write(ctx, websocket.MessageText, []byte(`[{"T":"success","msg":"connected"}]`)); err != nil {
		return
	}
	_, data, err := conn.Read(ctx)
	if err != nil {
		return
	}
	var auth map[string]string
	p.mu.Lock()
	accepted := json.Unmarshal(data, &auth) == nil && auth["action"] == "auth" && p.accepts(auth["key"], auth["secret"])
	busy := accepted && p.OneConnectionPerKey && p.streaming[auth["key"]]
	if accepted && !busy {
		p.streaming[auth["key"]] = true
	}
	p.mu.Unlock()
	switch {
	case !accepted:
		_ = conn.Write(ctx, websocket.MessageText, []byte(`[{"T":"error","code":402,"msg":"auth failed"}]`))
		_ = conn.Close(websocket.StatusPolicyViolation, "auth failed")
		return
	case busy:
		_ = conn.Write(ctx, websocket.MessageText, []byte(`[{"T":"error","code":406,"msg":"connection limit exceeded"}]`))
		_ = conn.Close(websocket.StatusPolicyViolation, "connection limit exceeded")
		return
	}
	key := auth["key"]
	defer func() {
		p.mu.Lock()
		delete(p.streaming, key)
		p.mu.Unlock()
	}()
	if err := conn.Write(ctx, websocket.MessageText, []byte(`[{"T":"success","msg":"authenticated"}]`)); err != nil {
		return
	}
	p.mu.Lock()
	p.conns = append(p.conns, conn)
	p.mu.Unlock()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var action map[string]any
		if json.Unmarshal(data, &action) == nil {
			action["key"] = key // which key's connection sent it
			p.actions <- action
		}
	}
}

// HoldStream takes the stream connection of keyID as if its owner streamed with it elsewhere
// (with OneConnectionPerKey, the app's connection is then refused).
func (p *Provider) HoldStream(keyID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.streaming[keyID] = true
}
