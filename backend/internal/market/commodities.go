package market

import (
	"context"
	"net/url"
	"time"

	"backend/internal/logging"
)

// Commodities: gold, silver and copper as the perpetual contracts the futures provider lists for
// them (Binance USDⓈ-M futures, underlying type COMMODITY). They trade around the clock, also
// while the metal markets are closed, and follow the spot price through the funding rate. The
// provider has no second bars, and the history starts with the contract's listing.

// commodityListing names one commodity contract and the words a search finds it by.
type commodityListing struct {
	name  string
	terms []string
}

// commodityListings are the contracts offered, keyed by the provider's symbol. The search terms
// are search keys (searchKey) of the English and German names.
var commodityListings = map[string]commodityListing{
	"XAUUSDT":    {name: "Gold", terms: []string{"GOLD"}},
	"XAGUSDT":    {name: "Silver", terms: []string{"SILVER", "SILBER"}},
	"COPPERUSDT": {name: "Copper", terms: []string{"COPPER", "KUPFER"}},
}

const (
	commodityUnderlying = "COMMODITY"
	secondInterval      = "1s"
)

// NewCommodities returns the market data service of the commodity contracts, read from the
// futures provider at restURL. It answers like the crypto service, without second bars; its
// catalog holds the contracts of commodityListings that are trading.
func NewCommodities(restURL string, timeout time.Duration, logger *logging.Logger) *Service {
	service := NewService(restURL, timeout, logger)
	service.source = commoditySource{client: service.client}
	service.secondBars = false
	service.searchTerms = make(map[string][]string, len(commodityListings))
	service.offered = make(map[string]bool, len(commodityListings))
	for symbol, listing := range commodityListings {
		service.searchTerms[symbol] = listing.terms
		service.offered[symbol] = true
	}
	return service
}

// CommodityIntervalSupported reports whether the commodity contracts have bars of interval: all
// but second bars.
func CommodityIntervalSupported(interval Interval) bool {
	return interval.Base != secondInterval
}

// commoditySource reads the commodity contracts from the futures provider. Bars come in the spot
// provider's format; the statistics are read one symbol at a time, since the provider takes no
// list of symbols there.
type commoditySource struct {
	client *binanceClient
}

func (c commoditySource) candles(ctx context.Context, symbol, interval string, limit int, endTime time.Time) ([]Candle, error) {
	return c.client.klines(ctx, "/fapi/v1/klines", symbol, interval, limit, endTime)
}

func (c commoditySource) tickers(ctx context.Context, symbols []string) ([]Ticker, error) {
	tickers := make([]Ticker, 0, len(symbols))
	for _, symbol := range symbols {
		var item rawTicker
		if err := c.client.get(ctx, "/fapi/v1/ticker/24hr", url.Values{"symbol": {symbol}}, &item, maxTickerResponseBytes); err != nil {
			return nil, err
		}
		ticker, err := item.ticker()
		if err != nil {
			return nil, err
		}
		tickers = append(tickers, ticker)
	}
	return tickers, nil
}

func (c commoditySource) symbols(ctx context.Context) ([]SymbolInfo, error) {
	var raw struct {
		Symbols []struct {
			Symbol         string         `json:"symbol"`
			Status         string         `json:"status"`
			BaseAsset      string         `json:"baseAsset"`
			QuoteAsset     string         `json:"quoteAsset"`
			UnderlyingType string         `json:"underlyingType"`
			Filters        []symbolFilter `json:"filters"`
		} `json:"symbols"`
	}
	if err := c.client.get(ctx, "/fapi/v1/exchangeInfo", url.Values{}, &raw, maxSymbolResponseBytes); err != nil {
		return nil, err
	}
	symbols := make([]SymbolInfo, 0, len(commodityListings))
	for _, item := range raw.Symbols {
		listing, offered := commodityListings[item.Symbol]
		if !offered || item.Status != "TRADING" || item.UnderlyingType != commodityUnderlying || !ValidSymbolFormat(item.Symbol) {
			continue
		}
		symbols = append(symbols, SymbolInfo{
			Symbol: item.Symbol, Base: item.BaseAsset, Quote: item.QuoteAsset, PricePrecision: pricePrecision(item.Filters),
			AssetClass: AssetClassCommodity, Name: listing.name,
		})
	}
	return symbols, nil
}
