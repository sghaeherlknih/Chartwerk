package market

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Response size caps protect the backend from an oversized or runaway upstream response.
const (
	maxCandleResponseBytes = 2 << 20
	maxTickerResponseBytes = 1 << 20
	maxSymbolResponseBytes = 32 << 20
	// All symbols' 24h statistics (about 4000 entries in the compact form) are about 1 MiB.
	maxAllTickersResponseBytes = 8 << 20
	maxTickersPerRequest       = 100

	breakerThreshold     = 3
	breakerCooldown      = 30 * time.Second
	defaultRateLimitWait = time.Minute
)

// binanceClient reads public market data from the Binance REST API, and from the other venues'
// JSON APIs (venues.go), which answer alike. All paths are fixed; only validated symbols and
// intervals are passed, as query parameters or a fixed request body.
type binanceClient struct {
	baseURL string
	http    *http.Client
	breaker *breaker
}

func newBinanceClient(baseURL string, timeout time.Duration) *binanceClient {
	return &binanceClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		// TLS verification stays at the default (on); every request is bounded by the timeout.
		http:    &http.Client{Timeout: timeout},
		breaker: newBreaker(breakerThreshold, breakerCooldown),
	}
}

// candles returns up to limit bars ending at endTime (zero: the latest bars), oldest first.
func (c *binanceClient) candles(ctx context.Context, symbol, interval string, limit int, endTime time.Time) ([]Candle, error) {
	return c.klines(ctx, "/api/v3/klines", symbol, interval, limit, endTime)
}

// klines reads bars from path, which answers in the spot provider's kline format (the futures
// provider's klines do too).
func (c *binanceClient) klines(ctx context.Context, path, symbol, interval string, limit int, endTime time.Time) ([]Candle, error) {
	query := url.Values{"symbol": {symbol}, "interval": {interval}, "limit": {strconv.Itoa(limit)}}
	if !endTime.IsZero() {
		query.Set("endTime", strconv.FormatInt(endTime.UnixMilli(), 10))
	}
	var rows [][]json.RawMessage
	if err := c.get(ctx, path, query, &rows, maxCandleResponseBytes); err != nil {
		return nil, err
	}
	candles := make([]Candle, 0, len(rows))
	for _, row := range rows {
		candle, err := parseKlineRow(row)
		if err != nil {
			return nil, err
		}
		candles = append(candles, candle)
	}
	return candles, nil
}

// tickers returns the 24h statistics of the given symbols.
func (c *binanceClient) tickers(ctx context.Context, symbols []string) ([]Ticker, error) {
	if len(symbols) > maxTickersPerRequest {
		return nil, fmt.Errorf("at most %d tickers per request", maxTickersPerRequest)
	}
	encoded, err := json.Marshal(symbols)
	if err != nil {
		return nil, fmt.Errorf("encode symbols: %w", err)
	}
	var raw []rawTicker
	query := url.Values{"symbols": {string(encoded)}, "type": {"FULL"}}
	if err := c.get(ctx, "/api/v3/ticker/24hr", query, &raw, maxTickerResponseBytes); err != nil {
		return nil, err
	}
	tickers := make([]Ticker, 0, len(raw))
	for _, item := range raw {
		ticker, err := item.ticker()
		if err != nil {
			return nil, err
		}
		tickers = append(tickers, ticker)
	}
	return tickers, nil
}

// rawTicker is one symbol's 24h statistics as the spot and the futures provider send them.
type rawTicker struct {
	Symbol             string `json:"symbol"`
	LastPrice          string `json:"lastPrice"`
	OpenPrice          string `json:"openPrice"`
	HighPrice          string `json:"highPrice"`
	LowPrice           string `json:"lowPrice"`
	Volume             string `json:"volume"`
	QuoteVolume        string `json:"quoteVolume"`
	PriceChangePercent string `json:"priceChangePercent"`
}

func (item rawTicker) ticker() (Ticker, error) {
	values, err := parseFloats(item.LastPrice, item.OpenPrice, item.HighPrice, item.LowPrice,
		item.Volume, item.QuoteVolume, item.PriceChangePercent)
	if err != nil {
		return Ticker{}, err
	}
	return Ticker{
		Symbol: item.Symbol, LastPrice: values[0], OpenPrice: values[1], HighPrice: values[2], LowPrice: values[3],
		Volume: values[4], QuoteVolume: values[5], ChangePercent: values[6],
	}, nil
}

// allTickers returns the compact 24h statistics of every symbol in one request. The compact form
// has no change percentage, so it is computed from the open and last price.
func (c *binanceClient) allTickers(ctx context.Context) ([]Ticker, []int64, error) {
	var raw []struct {
		Symbol      string `json:"symbol"`
		LastPrice   string `json:"lastPrice"`
		OpenPrice   string `json:"openPrice"`
		HighPrice   string `json:"highPrice"`
		LowPrice    string `json:"lowPrice"`
		Volume      string `json:"volume"`
		QuoteVolume string `json:"quoteVolume"`
		Count       int64  `json:"count"`
	}
	query := url.Values{"type": {"MINI"}}
	if err := c.get(ctx, "/api/v3/ticker/24hr", query, &raw, maxAllTickersResponseBytes); err != nil {
		return nil, nil, err
	}
	tickers := make([]Ticker, 0, len(raw))
	trades := make([]int64, 0, len(raw))
	for _, item := range raw {
		values, err := parseFloats(item.LastPrice, item.OpenPrice, item.HighPrice, item.LowPrice, item.Volume, item.QuoteVolume)
		if err != nil {
			return nil, nil, err
		}
		change := 0.0
		if values[1] > 0 {
			change = (values[0] - values[1]) / values[1] * 100
		}
		tickers = append(tickers, Ticker{
			Symbol: item.Symbol, LastPrice: values[0], OpenPrice: values[1], HighPrice: values[2], LowPrice: values[3],
			Volume: values[4], QuoteVolume: values[5], ChangePercent: change,
		})
		trades = append(trades, max(item.Count, 0))
	}
	return tickers, trades, nil
}

// symbols returns every symbol that is currently trading.
func (c *binanceClient) symbols(ctx context.Context) ([]SymbolInfo, error) {
	var raw struct {
		Symbols []struct {
			Symbol     string         `json:"symbol"`
			Status     string         `json:"status"`
			BaseAsset  string         `json:"baseAsset"`
			QuoteAsset string         `json:"quoteAsset"`
			Filters    []symbolFilter `json:"filters"`
		} `json:"symbols"`
	}
	query := url.Values{"symbolStatus": {"TRADING"}, "showPermissionSets": {"false"}}
	if err := c.get(ctx, "/api/v3/exchangeInfo", query, &raw, maxSymbolResponseBytes); err != nil {
		return nil, err
	}
	symbols := make([]SymbolInfo, 0, len(raw.Symbols))
	for _, item := range raw.Symbols {
		if item.Status != "TRADING" || !ValidSymbolFormat(item.Symbol) {
			continue
		}
		symbols = append(symbols, SymbolInfo{
			Symbol: item.Symbol, Base: item.BaseAsset, Quote: item.QuoteAsset, PricePrecision: pricePrecision(item.Filters), AssetClass: AssetClassCrypto,
		})
	}
	return symbols, nil
}

// symbolFilter is one trading rule of a symbol; the price filter holds the price tick.
type symbolFilter struct {
	FilterType string `json:"filterType"`
	TickSize   string `json:"tickSize"`
}

// pricePrecision returns the decimals of a symbol's price tick, 2 when it has none.
func pricePrecision(filters []symbolFilter) int {
	precision := 2
	for _, filter := range filters {
		if filter.FilterType == "PRICE_FILTER" {
			precision = decimalsOf(filter.TickSize)
		}
	}
	return precision
}

// get performs one GET request through the circuit breaker and decodes the JSON body into dst.
// dst is `any` because each endpoint decodes its own response shape.
func (c *binanceClient) get(ctx context.Context, path string, query url.Values, dst any, maxBytes int64) error {
	if !c.breaker.allow() {
		return ErrUnavailable
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path+"?"+query.Encode(), nil)
	if err != nil {
		return fmt.Errorf("build provider request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	return c.do(ctx, request, dst, maxBytes)
}

// do sends a request and decodes the JSON answer of at most maxBytes into dst; failures feed the
// circuit breaker.
func (c *binanceClient) do(ctx context.Context, request *http.Request, dst any, maxBytes int64) error {
	response, err := c.http.Do(request)
	if err != nil {
		c.breaker.failed(ctx)
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer func() { _ = response.Body.Close() }()

	if err := c.checkStatus(response); err != nil {
		return err
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
	if err != nil {
		c.breaker.failed(ctx)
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

// errProviderNotFound is the answer 404: an invalid response for the fixed paths of most providers,
// "no such product" where the product is part of the path (coinbase.go).
var errProviderNotFound = fmt.Errorf("%w: status 404", ErrInvalidResponse)

// checkStatus maps provider status codes to errors and feeds the circuit breaker.
func (c *binanceClient) checkStatus(response *http.Response) error {
	switch {
	case response.StatusCode == http.StatusOK:
		return nil
	case response.StatusCode == http.StatusTooManyRequests || response.StatusCode == http.StatusTeapot:
		// 429 asks to slow down; 418 means the IP is temporarily banned for ignoring 429.
		c.breaker.openFor(retryAfter(response.Header.Get("Retry-After")))
		return fmt.Errorf("%w: rate limited with status %d", ErrUnavailable, response.StatusCode)
	case response.StatusCode >= http.StatusInternalServerError:
		c.breaker.failure()
		return fmt.Errorf("%w: status %d", ErrUnavailable, response.StatusCode)
	case response.StatusCode == http.StatusBadRequest:
		return ErrUnknownSymbol
	case response.StatusCode == http.StatusNotFound:
		return errProviderNotFound
	default:
		return fmt.Errorf("%w: status %d", ErrInvalidResponse, response.StatusCode)
	}
}

func retryAfter(header string) time.Duration {
	seconds, err := strconv.Atoi(header)
	if err != nil || seconds <= 0 {
		return defaultRateLimitWait
	}
	return time.Duration(seconds) * time.Second
}

// parseKlineRow reads [openTime, open, high, low, close, volume, closeTime, quoteVolume, trades,
// takerBuyVolume, ...] from the provider.
func parseKlineRow(row []json.RawMessage) (Candle, error) {
	if len(row) < 10 {
		return Candle{}, fmt.Errorf("%w: kline has %d fields", ErrInvalidResponse, len(row))
	}
	var openTimeMillis int64
	if err := json.Unmarshal(row[0], &openTimeMillis); err != nil {
		return Candle{}, fmt.Errorf("%w: kline open time: %v", ErrInvalidResponse, err)
	}
	texts := make([]string, 6)
	for i, field := range []int{1, 2, 3, 4, 5, 9} {
		if err := json.Unmarshal(row[field], &texts[i]); err != nil {
			return Candle{}, fmt.Errorf("%w: kline field %d: %v", ErrInvalidResponse, field, err)
		}
	}
	values, err := parseFloats(texts...)
	if err != nil {
		return Candle{}, err
	}
	return Candle{Time: openTimeMillis / 1000, Open: values[0], High: values[1], Low: values[2], Close: values[3], Volume: values[4], BuyVolume: &values[5]}, nil
}

// parseFloats converts decimal strings and rejects NaN or infinite values.
func parseFloats(texts ...string) ([]float64, error) {
	values := make([]float64, len(texts))
	for i, text := range texts {
		value, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, fmt.Errorf("%w: invalid number %q", ErrInvalidResponse, text)
		}
		values[i] = value
	}
	return values, nil
}

// decimalsOf returns the number of significant decimals of a tick size such as "0.01000000".
func decimalsOf(tickSize string) int {
	_, fraction, found := strings.Cut(strings.TrimRight(tickSize, "0"), ".")
	if !found {
		return 0
	}
	return len(fraction)
}
