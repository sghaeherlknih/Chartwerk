package market

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Limits of the stock provider's REST API (Alpaca Market Data v2, free plan: 200 requests per
// minute). The free plan streams and serves the latest data from the IEX exchange only; bars of
// all US exchanges ("sip") it serves up to 15 minutes before now.
const (
	alpacaLiveFeed         = "iex"
	alpacaHistoryFeed      = "sip"
	alpacaMaxPageSize      = 10000
	maxAlpacaBarsBytes     = 8 << 20
	maxAlpacaSnapshotBytes = 1 << 20
	maxAlpacaSymbols       = 30
)

// errFeedNotPermitted means the plan does not allow the requested feed for this range (the
// full-market feed for the last 15 minutes, or at all). The caller reads the IEX feed instead.
var errFeedNotPermitted = errors.New("stock provider refused the full-market feed")

// errCredentialsRejected means the provider refused the keys (wrapped in ErrUnavailable). Paper
// trading keys are refused by the live trading host and the other way round.
var errCredentialsRejected = errors.New("credentials rejected")

// Credentials authenticate the backend at the stock provider.
// Data classification: Confidential; never logged, returned or put into an error.
type Credentials struct {
	KeyID     string
	SecretKey string
}

// alpacaClient reads from one host of the Alpaca REST API: market data, or the asset list of the
// trading API. All paths are fixed; symbols come from the stock catalog only, so user input never
// shapes a URL.
type alpacaClient struct {
	baseURL     string
	credentials Credentials
	http        *http.Client
	breaker     *breaker
}

func newAlpacaClient(baseURL string, credentials Credentials, timeout time.Duration) *alpacaClient {
	return &alpacaClient{
		baseURL:     strings.TrimRight(baseURL, "/"),
		credentials: credentials,
		http:        &http.Client{Timeout: timeout},
		breaker:     newBreaker(breakerThreshold, breakerCooldown),
	}
}

// barsRequest selects bars of one symbol. Sort "desc" with a limit reads the newest bars first.
// feed is alpacaHistoryFeed or, when empty, alpacaLiveFeed.
type barsRequest struct {
	symbol    string
	feed      string
	timeframe string
	start     time.Time
	end       time.Time
	limit     int
	desc      bool
	pageToken string
}

// barsPage is one page of bars in the requested order; nextPage is empty on the last page.
type barsPage struct {
	bars     []Candle
	nextPage string
}

// bars returns one page of bars, each with its start time.
func (c *alpacaClient) bars(ctx context.Context, request barsRequest) (barsPage, error) {
	feed := request.feed
	if feed == "" {
		feed = alpacaLiveFeed
	}
	query := url.Values{
		"timeframe":  {request.timeframe},
		"start":      {request.start.UTC().Format(time.RFC3339)},
		"end":        {request.end.UTC().Format(time.RFC3339)},
		"limit":      {strconv.Itoa(min(request.limit, alpacaMaxPageSize))},
		"feed":       {feed},
		"adjustment": {"split"},
		"sort":       {"asc"},
	}
	if request.desc {
		query.Set("sort", "desc")
	}
	if request.pageToken != "" {
		query.Set("page_token", request.pageToken)
	}
	var raw struct {
		Bars          []alpacaBar `json:"bars"`
		NextPageToken *string     `json:"next_page_token"`
	}
	path := "/v2/stocks/" + url.PathEscape(request.symbol) + "/bars"
	if err := c.get(ctx, path, query, &raw, maxAlpacaBarsBytes); err != nil {
		return barsPage{}, err
	}
	page := barsPage{bars: make([]Candle, 0, len(raw.Bars))}
	for _, bar := range raw.Bars {
		candle, err := bar.candle()
		if err != nil {
			return barsPage{}, err
		}
		page.bars = append(page.bars, candle)
	}
	if raw.NextPageToken != nil {
		page.nextPage = *raw.NextPageToken
	}
	return page, nil
}

// alpacaSnapshot is the part of a symbol's snapshot the app uses.
type alpacaSnapshot struct {
	LatestTrade *struct {
		Time  string  `json:"t"`
		Price float64 `json:"p"`
	} `json:"latestTrade"`
	DailyBar     *alpacaBar `json:"dailyBar"`
	PrevDailyBar *alpacaBar `json:"prevDailyBar"`
}

// snapshots returns the latest trade and the current and previous day bar of each symbol.
func (c *alpacaClient) snapshots(ctx context.Context, symbols []string) (map[string]alpacaSnapshot, error) {
	if len(symbols) > maxAlpacaSymbols {
		return nil, fmt.Errorf("at most %d snapshots per request", maxAlpacaSymbols)
	}
	query := url.Values{"symbols": {strings.Join(symbols, ",")}, "feed": {alpacaLiveFeed}}
	var raw map[string]json.RawMessage
	if err := c.get(ctx, "/v2/stocks/snapshots", query, &raw, maxAlpacaSnapshotBytes); err != nil {
		return nil, err
	}
	result := make(map[string]alpacaSnapshot, len(raw))
	for symbol, data := range raw {
		if string(data) == "null" {
			continue // no data for this symbol on the feed
		}
		var snapshot alpacaSnapshot
		if err := json.Unmarshal(data, &snapshot); err != nil {
			return nil, fmt.Errorf("%w: snapshot: %v", ErrInvalidResponse, err)
		}
		result[symbol] = snapshot
	}
	return result, nil
}

// assets returns the provider's active US stocks and ETFs (trading API, read only).
func (c *alpacaClient) assets(ctx context.Context) ([]alpacaAsset, error) {
	query := url.Values{"status": {"active"}, "asset_class": {"us_equity"}}
	var assets []alpacaAsset
	if err := c.get(ctx, "/v2/assets", query, &assets, maxAlpacaAssetsBytes); err != nil {
		return nil, err
	}
	return assets, nil
}

// alpacaBar is a bar as the provider sends it (REST and stream use the same keys). The stream
// adds "T" and "S", which differ from "t" only in case; streamed bars are therefore decoded
// with exact keys (alpacastream.go), REST bars, which lack those keys, with this struct.
type alpacaBar struct {
	Time   string  `json:"t"`
	Open   float64 `json:"o"`
	High   float64 `json:"h"`
	Low    float64 `json:"l"`
	Close  float64 `json:"c"`
	Volume float64 `json:"v"`
}

func (b alpacaBar) candle() (Candle, error) {
	start, err := time.Parse(time.RFC3339Nano, b.Time)
	if err != nil {
		return Candle{}, fmt.Errorf("%w: bar time %q", ErrInvalidResponse, b.Time)
	}
	for _, value := range []float64{b.Open, b.High, b.Low, b.Close, b.Volume} {
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			return Candle{}, fmt.Errorf("%w: bar value", ErrInvalidResponse)
		}
	}
	return Candle{Time: start.Unix(), Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume}, nil
}

// get performs one authenticated GET through the circuit breaker and decodes the JSON body.
func (c *alpacaClient) get(ctx context.Context, path string, query url.Values, dst any, maxBytes int64) error {
	if !c.breaker.allow() {
		return ErrUnavailable
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path+"?"+query.Encode(), nil)
	if err != nil {
		return fmt.Errorf("build stock provider request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("APCA-API-KEY-ID", c.credentials.KeyID)
	request.Header.Set("APCA-API-SECRET-KEY", c.credentials.SecretKey)
	response, err := c.http.Do(request)
	if err != nil {
		c.breaker.failure()
		// The error names the URL (path and query only: no credentials are part of it).
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer func() { _ = response.Body.Close() }()

	if err := c.checkStatus(response, query.Get("feed") == alpacaHistoryFeed); err != nil {
		return err
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
	if err != nil {
		c.breaker.failure()
		return fmt.Errorf("%w: read body: %v", ErrUnavailable, err)
	}
	if int64(len(body)) > maxBytes {
		return fmt.Errorf("%w: response exceeds %d bytes", ErrInvalidResponse, maxBytes)
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	c.breaker.success()
	return nil
}

// checkStatus maps provider status codes to errors and feeds the circuit breaker. historyFeed marks
// a request for the full-market feed, which the provider refuses with 403 when the plan does not
// cover the range; that says nothing about the keys, which the IEX request that follows checks.
func (c *alpacaClient) checkStatus(response *http.Response, historyFeed bool) error {
	switch {
	case response.StatusCode == http.StatusOK:
		return nil
	case response.StatusCode == http.StatusForbidden && historyFeed:
		return errFeedNotPermitted
	case response.StatusCode == http.StatusTooManyRequests:
		c.breaker.openFor(alpacaRetryAfter(response.Header.Get("X-RateLimit-Reset"), time.Now()))
		return fmt.Errorf("%w: rate limited", ErrUnavailable)
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		// Wrong or revoked keys: retrying soon does not help.
		c.breaker.openFor(breakerCooldown)
		return fmt.Errorf("%w: %w with status %d", ErrUnavailable, errCredentialsRejected, response.StatusCode)
	case response.StatusCode >= http.StatusInternalServerError:
		c.breaker.failure()
		return fmt.Errorf("%w: status %d", ErrUnavailable, response.StatusCode)
	case response.StatusCode == http.StatusNotFound:
		return ErrUnknownSymbol
	default:
		return fmt.Errorf("%w: status %d", ErrInvalidResponse, response.StatusCode)
	}
}

// alpacaRetryAfter reads the Unix time at which the rate limit resets.
func alpacaRetryAfter(header string, now time.Time) time.Duration {
	reset, err := strconv.ParseInt(header, 10, 64)
	if err != nil {
		return defaultRateLimitWait
	}
	wait := time.Unix(reset, 0).Sub(now)
	if wait <= 0 || wait > defaultRateLimitWait {
		return defaultRateLimitWait
	}
	return wait
}
