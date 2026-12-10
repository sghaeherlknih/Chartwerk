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
const (
	// maxCoinbaseCandles bounds the candles read for one answer (eleven requests); bars that need
	// more smaller candles than that get a premium for the newest of them only.
	maxCoinbaseCandles = 3000
	// A request spans at most 300 candles; one less leaves room for an inclusive end.
	coinbasePageCandles   = 299
	coinbaseTTL           = time.Minute
	coinbaseCacheEntries  = 256
	maxCoinbaseResponse   = 1 << 20
	coinbaseQuote         = "USD"
	coinbaseBinanceQuote  = "USDT"
	coinbaseCandleColumns = 6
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
}

// NewCoinbasePremium returns a reader of Coinbase's market data at baseURL next to the spot data of
// spot.
func NewCoinbasePremium(spot *Service, baseURL string, timeout time.Duration) *CoinbasePremium {
	return &CoinbasePremium{spot: spot, client: newBinanceClient(baseURL, timeout), cache: newTTLCache[SpotPremium](coinbaseTTL, coinbaseCacheEntries)}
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
		end = time.Now()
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
	closes = map[int64]float64{}
	newest := map[int64]int64{}
	path := "/products/" + url.PathEscape(product) + "/candles"
	for from := start; from <= end; from += (coinbasePageCandles + 1) * granularity {
		query := url.Values{
			"granularity": {strconv.FormatInt(granularity, 10)},
			"start":       {strconv.FormatInt(from, 10)},
			"end":         {strconv.FormatInt(min(from+coinbasePageCandles*granularity, end), 10)},
		}
		// Rows of [time, low, high, open, close, volume], the newest first.
		var rows [][]float64
		err := c.client.get(ctx, path, query, &rows, maxCoinbaseResponse)
		if errors.Is(err, errProviderNotFound) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		for _, row := range rows {
			if len(row) < coinbaseCandleColumns || !(row[4] > 0) {
				return nil, false, fmt.Errorf("%w: coinbase candle", ErrInvalidResponse)
			}
			at := int64(row[0])
			bucket := interval.BucketStart(at)
			if at >= newest[bucket] {
				newest[bucket], closes[bucket] = at, row[4]
			}
		}
	}
	return closes, true, nil
}
