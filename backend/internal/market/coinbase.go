package market

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

// The Coinbase premium: the price of a base asset in US dollars on Coinbase next to its USDT price
// on Binance, bar by bar. Coinbase is where US institutions buy spot, so a premium there shows
// their demand. Coinbase's public market data needs no key; its candles come in six fixed sizes
// and at most 300 a request, so bars of other lengths take the close of their last smaller candle.
//
// Candles are read in pages of 300 that start at multiples of the page's span, so charts of
// different lengths, history pages and reloads share them. A page whose candles have all closed
// never changes and is kept for hours; only the newest page is read again every minute.
const (
	// maxCoinbaseCandles bounds the candles read for one answer (eleven pages); bars that need
	// more smaller candles than that get a premium for the newest of them only.
	maxCoinbaseCandles = 3000
	// A request spans at most 300 candles; one less leaves room for an inclusive end.
	coinbasePageCandles   = 299
	coinbaseTTL           = time.Minute
	coinbaseCacheEntries  = 256
	coinbaseClosedTTL     = 6 * time.Hour
	coinbasePageEntries   = 512
	maxCoinbaseResponse   = 1 << 20
	coinbaseQuote         = "USD"
	coinbaseBinanceQuote  = "USDT"
	coinbaseCandleColumns = 6
	// A candle may reach the public data a little after it closed; a page counts as closed only
	// this long after its last candle.
	coinbaseSettleSeconds = 120
)

// coinbaseAssetPattern is the shape of a base asset; it becomes part of the product name in the
// request path.
var coinbaseAssetPattern = regexp.MustCompile(`^[A-Z0-9]{1,20}$`)

// coinbaseGranularities are the candle sizes Coinbase offers, in seconds, the longest first.
var coinbaseGranularities = []int64{86400, 21600, 3600, 900, 300, 60}

// SpotPremiumPoint holds both closing prices of one bar.
type SpotPremiumPoint struct {
	// Time is the bar's open time in Unix seconds.
	Time int64 `json:"time"`
	// Coinbase is the close in US dollars on Coinbase, Binance the close in USDT on Binance.
	Coinbase float64 `json:"coinbase"`
	Binance  float64 `json:"binance"`
}

// SpotPremium names the two markets and their closing prices per bar. Product is empty when one of
// the markets does not exist.
type SpotPremium struct {
	Product string
	Binance string
	Points  []SpotPremiumPoint
}

// CoinbasePremium reads both markets. Coinbase has its own circuit breaker.
type CoinbasePremium struct {
	spot   *Service
	client *binanceClient
	cache  *ttlCache[SpotPremium]
	// closedPages holds pages whose candles have all closed, openPages the newest ones.
	closedPages *ttlCache[[]coinbaseCandle]
	openPages   *ttlCache[[]coinbaseCandle]
	now         func() time.Time
}

// coinbaseCandle is a candle's open time in Unix seconds and its close in US dollars.
type coinbaseCandle struct {
	time  int64
	close float64
}

// NewCoinbasePremium returns a reader of Coinbase's market data at baseURL next to the spot data of
// spot.
func NewCoinbasePremium(spot *Service, baseURL string, timeout time.Duration) *CoinbasePremium {
	return &CoinbasePremium{
		spot: spot, client: newBinanceClient(baseURL, timeout), cache: newTTLCache[SpotPremium](coinbaseTTL, coinbaseCacheEntries),
		closedPages: newTTLCache[[]coinbaseCandle](coinbaseClosedTTL, coinbasePageEntries),
		openPages:   newTTLCache[[]coinbaseCandle](coinbaseTTL, coinbaseCacheEntries),
		now:         time.Now,
	}
}

// coinbaseGranularity returns the largest candle size bars of interval can be built from; false
// for bars shorter than a minute.
func coinbaseGranularity(interval Interval) (int64, bool) {
	if interval.unit == 'w' || interval.unit == 'M' {
		return coinbaseGranularities[0], true
	}
	bar := int64(interval.Duration() / time.Second)
	for _, granularity := range coinbaseGranularities {
		if granularity <= bar && bar%granularity == 0 {
			return granularity, true
		}
	}
	return 0, false
}

// Points returns the closes of base on both markets for the bars of interval from from on (zero:
// as many as allowed) up to to (zero: now), oldest first, at most MaxCandles bars.
func (c *CoinbasePremium) Points(ctx context.Context, base string, interval Interval, from, to time.Time) (SpotPremium, error) {
	granularity, ok := coinbaseGranularity(interval)
	if !ok {
		return SpotPremium{}, ErrUnsupportedInterval
	}
	if !coinbaseAssetPattern.MatchString(base) {
		return SpotPremium{}, fmt.Errorf("coinbase premium: invalid asset %q", base)
	}
	key := base + "|" + interval.Code + "|" + strconv.FormatInt(unixOrZero(from), 10) + "|" + strconv.FormatInt(unixOrZero(to), 10)
	if cached, ok := c.cache.get(key); ok {
		return cached, nil
	}
	end := to
	if end.IsZero() {
		end = c.now()
	}
	limit := MaxCandles
	if !from.IsZero() {
		limit = max(1, min(MaxCandles, int(end.Sub(from)/interval.Duration())+2))
	}
	binance := base + coinbaseBinanceQuote
	page, err := c.spot.Candles(ctx, binance, interval.Code, limit, to)
	if errors.Is(err, ErrUnknownSymbol) {
		return c.remember(key, SpotPremium{Points: []SpotPremiumPoint{}}), nil
	}
	if err != nil {
		return SpotPremium{}, err
	}
	bars := page.Candles
	for len(bars) > 0 && bars[0].Time < interval.BucketStart(unixOrZero(from)) {
		bars = bars[1:]
	}
	answer := SpotPremium{Product: base + "-" + coinbaseQuote, Binance: binance, Points: []SpotPremiumPoint{}}
	if len(bars) == 0 {
		return c.remember(key, answer), nil
	}
	closes, listed, err := c.closes(ctx, answer.Product, interval, granularity, bars[0].Time, end.Unix())
	if err != nil {
		return SpotPremium{}, err
	}
	if !listed {
		return c.remember(key, SpotPremium{Points: []SpotPremiumPoint{}}), nil
	}
	for _, bar := range bars {
		if price, ok := closes[interval.BucketStart(bar.Time)]; ok {
			answer.Points = append(answer.Points, SpotPremiumPoint{Time: bar.Time, Coinbase: price, Binance: bar.Close})
		}
	}
	return c.remember(key, answer), nil
}

func (c *CoinbasePremium) remember(key string, answer SpotPremium) SpotPremium {
	c.cache.set(key, answer)
	return answer
}

// closes returns Coinbase's closing price of each bar of interval between start and end (Unix
// seconds): the close of the bar's last candle of the granularity. listed is false when Coinbase
// has no such product.
func (c *CoinbasePremium) closes(ctx context.Context, product string, interval Interval, granularity, start, end int64) (closes map[int64]float64, listed bool, err error) {
	start = max(start, end-maxCoinbaseCandles*granularity)
	span := (coinbasePageCandles + 1) * granularity
	closes = map[int64]float64{}
	newest := map[int64]int64{}
	for page := floorDiv(start, span) * span; page <= end; page += span {
		candles, listed, err := c.page(ctx, product, granularity, page)
		if err != nil || !listed {
			return nil, listed, err
		}
		// Candles of a page beyond start or end only fill buckets no bar asks for, or complete one.
		for _, candle := range candles {
			bucket := interval.BucketStart(candle.time)
			if candle.time >= newest[bucket] {
				newest[bucket], closes[bucket] = candle.time, candle.close
			}
		}
	}
	return closes, true, nil
}

// page returns the candles of granularity in the page of 300 that starts at start (a multiple of
// the page's span), from the caches when they hold it. listed is false when Coinbase has no such
// product.
func (c *CoinbasePremium) page(ctx context.Context, product string, granularity, start int64) (candles []coinbaseCandle, listed bool, err error) {
	last := start + coinbasePageCandles*granularity
	now := c.now().Unix()
	cache := c.openPages
	if last+granularity+coinbaseSettleSeconds <= now {
		cache = c.closedPages
	}
	key := product + "|" + strconv.FormatInt(granularity, 10) + "|" + strconv.FormatInt(start, 10)
	if cached, ok := cache.get(key); ok {
		return cached, true, nil
	}
	query := url.Values{
		"granularity": {strconv.FormatInt(granularity, 10)},
		"start":       {strconv.FormatInt(start, 10)},
		"end":         {strconv.FormatInt(min(last, now), 10)},
	}
	// Rows of [time, low, high, open, close, volume], the newest first.
	var rows [][]float64
	err = c.client.get(ctx, "/products/"+url.PathEscape(product)+"/candles", query, &rows, maxCoinbaseResponse)
	if errors.Is(err, errProviderNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	candles = make([]coinbaseCandle, 0, len(rows))
	for _, row := range rows {
		if len(row) < coinbaseCandleColumns || !(row[4] > 0) {
			return nil, false, fmt.Errorf("%w: coinbase candle", ErrInvalidResponse)
		}
		candles = append(candles, coinbaseCandle{time: int64(row[0]), close: row[4]})
	}
	cache.set(key, candles)
	return candles, true, nil
}
