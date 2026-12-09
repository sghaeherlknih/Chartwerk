// Package market provides market data: symbol catalog, historical candles, tickers and live
// updates. Crypto pairs come from Binance public market data (Service, Hub), US stocks from the
// Alpaca market data API when its keys are configured (Stocks, StockHub). No user input ever
// becomes part of a URL host or path - symbols and intervals are validated first.
//
// Data classification: everything in this package is Public market data.
package market

import (
	"errors"
	"regexp"
	"time"
)

// Errors returned to callers; handlers map them to API error codes.
var (
	ErrUnavailable     = errors.New("market data provider is unavailable")
	ErrUnknownSymbol   = errors.New("unknown symbol")
	ErrInvalidResponse = errors.New("market data provider returned an invalid response")
	ErrTooManyStreams  = errors.New("too many live streams")
)

// Candle is one OHLCV bar. Time is the bar's open time in Unix seconds.
type Candle struct {
	Time   int64   `json:"time"`
	Open   float64 `json:"open"`
	High   float64 `json:"high"`
	Low    float64 `json:"low"`
	Close  float64 `json:"close"`
	Volume float64 `json:"volume"`
	// BuyVolume is the part of Volume bought by takers (market buys); the rest was sold by them.
	// The volume delta and CVD come from it. Crypto pairs only: nil for stocks, whose provider
	// does not split the volume. Never changed in place, so copies of a bar may share it.
	BuyVolume *float64 `json:"buyVolume,omitempty"`
}

// Ticker holds the rolling 24-hour statistics of a symbol.
type Ticker struct {
	Symbol        string  `json:"symbol"`
	LastPrice     float64 `json:"lastPrice"`
	OpenPrice     float64 `json:"openPrice"`
	HighPrice     float64 `json:"highPrice"`
	LowPrice      float64 `json:"lowPrice"`
	Volume        float64 `json:"volume"`
	QuoteVolume   float64 `json:"quoteVolume"`
	ChangePercent float64 `json:"changePercent"`
}

// SymbolInfo describes a tradable instrument. PricePrecision is the number of decimals of the
// exchange's price tick, used by the chart to format prices. AssetClass is AssetClassCrypto or
// AssetClassStock; Name is the full name of a stock.
type SymbolInfo struct {
	Symbol         string `json:"symbol"`
	Base           string `json:"base"`
	Quote          string `json:"quote"`
	PricePrecision int    `json:"pricePrecision"`
	AssetClass     string `json:"assetClass"`
	Name           string `json:"name,omitempty"`
}

// intervals lists the provider's native candle intervals with their nominal length. Second candles
// are offered because the exchange provides them; many charting services charge for them. Other
// intervals are built from these (interval.go).
var intervals = map[string]time.Duration{
	"1s":  time.Second,
	"1m":  time.Minute,
	"3m":  3 * time.Minute,
	"5m":  5 * time.Minute,
	"15m": 15 * time.Minute,
	"30m": 30 * time.Minute,
	"1h":  time.Hour,
	"2h":  2 * time.Hour,
	"4h":  4 * time.Hour,
	"6h":  6 * time.Hour,
	"8h":  8 * time.Hour,
	"12h": 12 * time.Hour,
	"1d":  24 * time.Hour,
	"3d":  3 * 24 * time.Hour,
	"1w":  7 * 24 * time.Hour,
	"1M":  30 * 24 * time.Hour,
}

// symbolPattern is the shape of exchange symbols: crypto pairs such as BTCUSDT and US stocks
// such as F (Ford) or BRK.B (a share class after the dot); at most 20 characters. It is checked
// before the catalog lookup so malformed input never reaches the provider. The database checks
// the same shape (migration widen_symbol_format).
var symbolPattern = regexp.MustCompile(`^(?:[A-Z0-9]{1,20}|[A-Z0-9]{1,15}\.[A-Z0-9]{1,4})$`)

// Limits for candle requests (the provider returns at most 1000 bars per call).
const (
	MaxCandles     = 1000
	DefaultCandles = 500
)

// ValidInterval reports whether interval is a native or buildable candle interval.
func ValidInterval(interval string) bool {
	_, ok := ParseInterval(interval)
	return ok
}

// ValidSymbolFormat reports whether symbol has the shape of an exchange symbol.
func ValidSymbolFormat(symbol string) bool {
	return symbolPattern.MatchString(symbol)
}
