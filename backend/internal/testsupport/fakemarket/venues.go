package fakemarket

import (
	"net/http"
	"strings"
)

// The other venues of the derivatives indicators (Bybit, OKX, Hyperliquid, Deribit) and Binance's
// USDC contract, with synthetic BTC figures that are easy to add up. One side of the open interest
// in BTC: Binance 100 (BTCUSDT) + 20 (BTCUSDC), Bybit 30 (BTCUSDT) + 10 (BTCUSD, 1000 dollars at
// 100), OKX 25 + 5, Hyperliquid 20 (it reports 40 for both sides), Deribit 15 (1500 dollars at 100):
// 225 in all. Funding per eight hours: Binance 0.000075 and 0.0002 (0.0001 every four hours), Bybit
// 0.0001 and 0.0004 (0.0002 every four hours), OKX 0.0001 and 0.0002 (0.0001 every four hours),
// Hyperliquid 0.00008 (0.00001 an hour), Deribit 0.0003. Other assets are not listed.

// VenueNames are the paths' venues, for FailVenue.
const (
	VenueBinance     = "binance"
	VenueBybit       = "bybit"
	VenueOKX         = "okx"
	VenueHyperliquid = "hyperliquid"
	VenueDeribit     = "deribit"
)

const binanceUSDCInterest = `{"symbol":"BTCUSDC","openInterest":"20","time":1700000000000}`

const binanceUSDCEstimate = `{"symbol":"BTCUSDC","markPrice":"100","indexPrice":"100","lastFundingRate":"0.0001",
 "interestRate":"0.0001","nextFundingTime":1700014400000,"time":1700000000000}`

// binanceFundingInfo names only the contracts that do not settle every eight hours.
const binanceFundingInfo = `[{"symbol":"BTCUSDC","adjustedFundingRateCap":"0.02","adjustedFundingRateFloor":"-0.02","fundingIntervalHours":4}]`

const bybitLinear = `{"retCode":0,"retMsg":"OK","result":{"category":"linear","list":[{"symbol":"BTCUSDT",
 "markPrice":"100","openInterest":"60","singleOpenInterest":"30","fundingRate":"0.0001","fundingIntervalHour":"8"}]}}`

const bybitInverse = `{"retCode":0,"retMsg":"OK","result":{"category":"inverse","list":[{"symbol":"BTCUSD",
 "markPrice":"100","openInterest":"2000","singleOpenInterest":"1000","fundingRate":"0.0002","fundingIntervalHour":"4"}]}}`

const bybitInvalid = `{"retCode":10001,"retMsg":"params error: symbol invalid","result":{},"retExtInfo":{}}`

// bybitHistory is BTCUSDT's open interest in two pages, newest first.
const bybitHistoryFirst = `{"retCode":0,"retMsg":"OK","result":{"symbol":"BTCUSDT","category":"linear","list":[
 {"openInterest":"62","singleOpenInterest":"31","timestamp":"1700000600000"},
 {"openInterest":"60","singleOpenInterest":"30","timestamp":"1700000300000"}],"nextPageCursor":"page2"}}`

const bybitHistorySecond = `{"retCode":0,"retMsg":"OK","result":{"symbol":"BTCUSDT","category":"linear","list":[
 {"openInterest":"58","singleOpenInterest":"29","timestamp":"1700000000000"}],"nextPageCursor":""}}`

const okxUnknown = `{"code":"51001","data":[],"msg":"Instrument ID doesn't exist."}`

// okxHistory is an hour of each swap's open interest: [time, contracts, base asset, dollars].
const okxHistory = `{"code":"0","msg":"","data":[["1700002800000","2400","24","2400"],["1699999200000","2300","23","2300"]]}`

const hyperliquidMarkets = `[{"universe":[{"name":"BTC","szDecimals":5},{"name":"SOL","szDecimals":2}]},
 [{"openInterest":"40","funding":"0.00001","markPx":"100","oraclePx":"100"},
  {"openInterest":"9000","funding":"0.0001","markPx":"10","oraclePx":"10"}]]`

const deribitPerpetual = `{"jsonrpc":"2.0","result":[{"instrument_name":"BTC-PERPETUAL","open_interest":1500,
 "mark_price":100,"funding_8h":0.0003}]}`

const deribitUnknown = `{"jsonrpc":"2.0","error":{"code":-32602,"message":"Invalid params"}}`

// FailVenue makes every path of the named venue answer 502 from now on.
func (p *Provider) FailVenue(venue string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failedVenues[venue] = true
}

// RecoverVenue makes the named venue answer again.
func (p *Provider) RecoverVenue(venue string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.failedVenues, venue)
}

// BybitHistoryRequests counts the pages of Bybit's open interest history asked for.
func (p *Provider) BybitHistoryRequests() int {
	return int(p.bybitHistory.Load())
}

// serveVenue answers the paths of the other venues; false when the path is none of theirs.
func (p *Provider) serveVenue(w http.ResponseWriter, r *http.Request) bool {
	venue := venueOf(r.URL.Path)
	if venue == "" {
		return false
	}
	p.mu.Lock()
	failed := p.failedVenues[venue]
	p.mu.Unlock()
	if failed {
		w.WriteHeader(http.StatusBadGateway)
		return true
	}
	query := r.URL.Query()
	switch r.URL.Path {
	case "/fapi/v1/fundingInfo":
		write(w, binanceFundingInfo)
	case "/v5/market/tickers":
		switch query.Get("category") + "/" + query.Get("symbol") {
		case "linear/BTCUSDT":
			write(w, bybitLinear)
		case "inverse/BTCUSD":
			write(w, bybitInverse)
		default:
			write(w, bybitInvalid)
		}
	case "/v5/market/open-interest":
		p.bybitHistory.Add(1)
		switch {
		case query.Get("symbol") != "BTCUSDT":
			write(w, bybitInvalid)
		case query.Get("cursor") == "page2":
			write(w, bybitHistorySecond)
		default:
			write(w, bybitHistoryFirst)
		}
	case "/api/v5/public/open-interest":
		switch query.Get("instId") {
		case "BTC-USDT-SWAP":
			write(w, `{"code":"0","msg":"","data":[{"instId":"BTC-USDT-SWAP","oi":"2500","oiCcy":"25","oiUsd":"2500"}]}`)
		case "BTC-USD-SWAP":
			write(w, `{"code":"0","msg":"","data":[{"instId":"BTC-USD-SWAP","oi":"50","oiCcy":"5","oiUsd":"500"}]}`)
		default:
			write(w, okxUnknown)
		}
	case "/api/v5/public/funding-rate":
		switch query.Get("instId") {
		case "BTC-USDT-SWAP":
			write(w, `{"code":"0","msg":"","data":[{"fundingRate":"0.0001","fundingTime":"1700006400000","nextFundingTime":"1700035200000"}]}`)
		case "BTC-USD-SWAP":
			write(w, `{"code":"0","msg":"","data":[{"fundingRate":"0.0001","fundingTime":"1700006400000","nextFundingTime":"1700020800000"}]}`)
		default:
			write(w, okxUnknown)
		}
	case "/api/v5/rubik/stat/contracts/open-interest-history":
		if strings.HasPrefix(query.Get("instId"), "BTC-") {
			write(w, okxHistory)
		} else {
			write(w, okxUnknown)
		}
	case "/info":
		write(w, hyperliquidMarkets)
	case "/api/v2/public/get_book_summary_by_instrument":
		if query.Get("instrument_name") != "BTC-PERPETUAL" {
			w.WriteHeader(http.StatusBadRequest)
			write(w, deribitUnknown)
			return true
		}
		write(w, deribitPerpetual)
	}
	return true
}

// serveBinanceUSDC answers the open interest and funding estimate of BTCUSDC; false for other
// contracts.
func serveBinanceUSDC(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Query().Get("symbol") != "BTCUSDC" {
		return false
	}
	switch r.URL.Path {
	case "/fapi/v1/openInterest":
		write(w, binanceUSDCInterest)
	case "/fapi/v1/premiumIndex":
		write(w, binanceUSDCEstimate)
	default:
		return false
	}
	return true
}

func venueOf(path string) string {
	switch {
	case path == "/fapi/v1/fundingInfo":
		return VenueBinance
	case strings.HasPrefix(path, "/v5/"):
		return VenueBybit
	case strings.HasPrefix(path, "/api/v5/"):
		return VenueOKX
	case path == "/info":
		return VenueHyperliquid
	case strings.HasPrefix(path, "/api/v2/public/"):
		return VenueDeribit
	default:
		return ""
	}
}

func write(w http.ResponseWriter, body string) {
	_, _ = w.Write([]byte(body))
}
