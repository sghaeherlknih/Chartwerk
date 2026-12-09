package market

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// The perpetual futures of one base asset (BTC) on the largest venues: their open interest and
// funding, for the derivatives indicators that sum all venues. Public market data of each venue,
// no key. Open interest is counted on one side (what longs hold, which equals what shorts hold) in
// units of the base asset: Bybit and Hyperliquid report both sides, so their figures are halved
// (Bybit names the single side itself); contracts counted in dollars (inverse contracts, Deribit)
// are converted at their mark price. Funding is the share of the position value longs pay shorts,
// per eight hours.

// Venue names as stored and answered, in the order the indicators show them.
const (
	VenueBinance     = "binance"
	VenueBybit       = "bybit"
	VenueOKX         = "okx"
	VenueHyperliquid = "hyperliquid"
	VenueDeribit     = "deribit"
)

// AllVenues lists every venue.
var AllVenues = []string{VenueBinance, VenueBybit, VenueOKX, VenueHyperliquid, VenueDeribit}

const (
	// Current data of one contract is a few KiB, Binance's funding intervals and Hyperliquid's
	// list of all markets about 100 KiB, a page of history about 30 KiB.
	maxVenueResponseBytes = 1 << 20
	fundingHours          = 8
	// Binance names only the contracts whose funding interval is not eight hours.
	binanceFundingInfoTTL = time.Hour
	// History reaches back this far: Binance and Bybit keep five-minute readings for a month,
	// OKX hourly ones.
	VenueHistory       = 30 * 24 * time.Hour
	venueHistoryPeriod = 5 * time.Minute
	bybitPageSize      = 200
	okxPageSize        = 100
	// The venues' "unknown instrument" answers, which come with status 200.
	bybitInvalidParams   = 10001
	okxUnknownInstrument = "51001"
)

// errVenueRefused is an error answer of a venue that is not about an unknown contract.
var errVenueRefused = errors.New("venue refused the request")

// VenueReading is the open interest and funding of one contract at one time.
type VenueReading struct {
	Venue    string
	Contract string
	Time     time.Time
	// OpenInterest held on one side, in units of the base asset.
	OpenInterest float64
	// Funding per eight hours; nil for readings from a venue's history, which has none.
	Funding *float64
}

// VenueURLs are the base addresses of the venues' public APIs.
type VenueURLs struct {
	Binance, Bybit, OKX, Hyperliquid, Deribit string
}

// Venues reads the venues. Each has its own circuit breaker, so an outage of one leaves the others
// alone.
type Venues struct {
	binance, bybit, okx, hyperliquid, deribit *binanceClient
	// binanceFunding holds the funding interval in hours of the contracts that do not settle every
	// eight hours.
	binanceFunding *ttlCache[map[string]int]
}

// NewVenues returns a reader of the venues at urls.
func NewVenues(urls VenueURLs, timeout time.Duration) *Venues {
	return &Venues{
		binance:        newBinanceClient(urls.Binance, timeout),
		bybit:          newBinanceClient(urls.Bybit, timeout),
		okx:            newBinanceClient(urls.OKX, timeout),
		hyperliquid:    newBinanceClient(urls.Hyperliquid, timeout),
		deribit:        newBinanceClient(urls.Deribit, timeout),
		binanceFunding: newTTLCache[map[string]int](binanceFundingInfoTTL, 1),
	}
}

type venueReader func(ctx context.Context, asset string) ([]VenueReading, error)

// Readings returns the current readings of asset's perpetuals on every venue, stamped with at.
// Venues that fail are named in failed, the others still answer; contracts a venue does not list
// are left out.
func (v *Venues) Readings(ctx context.Context, asset string, at time.Time) ([]VenueReading, map[string]error) {
	return v.collect(ctx, asset, map[string]venueReader{
		VenueBinance: v.binanceReadings, VenueBybit: v.bybitReadings, VenueOKX: v.okxReadings,
		VenueHyperliquid: v.hyperliquidReadings, VenueDeribit: v.deribitReadings,
	}, func(reading *VenueReading) { reading.Time = at })
}

// History returns the open interest of asset's perpetuals from since on (at most VenueHistory
// back) on the venues that keep a history: Binance and Bybit every five minutes, OKX every hour.
// Hyperliquid, Deribit and Bybit's inverse contracts (counted in dollars, with no price in the
// history) have none.
func (v *Venues) History(ctx context.Context, asset string, since, now time.Time) ([]VenueReading, map[string]error) {
	if earliest := now.Add(-VenueHistory); since.Before(earliest) {
		since = earliest
	}
	return v.collect(ctx, asset, map[string]venueReader{
		VenueBinance: func(ctx context.Context, asset string) ([]VenueReading, error) {
			return v.binanceHistory(ctx, asset, since, now)
		},
		VenueBybit: func(ctx context.Context, asset string) ([]VenueReading, error) {
			return v.bybitHistory(ctx, asset, since)
		},
		VenueOKX: func(ctx context.Context, asset string) ([]VenueReading, error) {
			return v.okxHistory(ctx, asset, since)
		},
	}, func(*VenueReading) {})
}

// collect runs the readers at once and gathers their readings and errors.
func (v *Venues) collect(ctx context.Context, asset string, readers map[string]venueReader, finish func(*VenueReading)) ([]VenueReading, map[string]error) {
	var mu sync.Mutex
	var wait sync.WaitGroup
	var readings []VenueReading
	failed := map[string]error{}
	for venue, read := range readers {
		wait.Go(func() {
			found, err := read(ctx, asset)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failed[venue] = err
				return
			}
			for i := range found {
				finish(&found[i])
			}
			readings = append(readings, found...)
		})
	}
	wait.Wait()
	return readings, failed
}

// newReading checks a reading's figures: open interest at least zero, funding at most ±100 %.
func newReading(venue, contract string, openInterest, funding float64) (VenueReading, error) {
	if !(openInterest >= 0) || math.IsInf(openInterest, 0) || !(math.Abs(funding) <= maxFundingRate) {
		return VenueReading{}, fmt.Errorf("%w: %s %s figures", ErrInvalidResponse, venue, contract)
	}
	return VenueReading{Venue: venue, Contract: contract, OpenInterest: openInterest, Funding: &funding}, nil
}

// --- Binance (USDⓈ-M: USDT and USDC contracts) ---

func (v *Venues) binanceReadings(ctx context.Context, asset string) ([]VenueReading, error) {
	intervals, err := v.binanceFundingIntervals(ctx)
	if err != nil {
		return nil, err
	}
	var readings []VenueReading
	for _, contract := range []string{asset + "USDT", asset + "USDC"} {
		var interest struct {
			OpenInterest string `json:"openInterest"`
		}
		err := v.binance.get(ctx, "/fapi/v1/openInterest", url.Values{"symbol": {contract}}, &interest, maxVenueResponseBytes)
		if errors.Is(err, ErrUnknownSymbol) {
			continue
		}
		if err != nil {
			return nil, err
		}
		estimate, err := v.binance.fundingEstimate(ctx, contract)
		if err != nil {
			return nil, err
		}
		values, err := parseFloats(interest.OpenInterest)
		if err != nil {
			return nil, err
		}
		hours := cmp.Or(intervals[contract], fundingHours)
		reading, err := newReading(VenueBinance, contract, values[0], estimate.Rate*fundingHours/float64(hours))
		if err != nil {
			return nil, err
		}
		readings = append(readings, reading)
	}
	return readings, nil
}

// binanceFundingIntervals returns the funding interval in hours of the contracts that do not
// settle every eight hours.
func (v *Venues) binanceFundingIntervals(ctx context.Context) (map[string]int, error) {
	if cached, ok := v.binanceFunding.get(""); ok {
		return cached, nil
	}
	var rows []struct {
		Symbol               string `json:"symbol"`
		FundingIntervalHours int    `json:"fundingIntervalHours"`
	}
	if err := v.binance.get(ctx, "/fapi/v1/fundingInfo", url.Values{}, &rows, maxVenueResponseBytes); err != nil {
		return nil, err
	}
	intervals := make(map[string]int, len(rows))
	for _, row := range rows {
		if row.FundingIntervalHours > 0 {
			intervals[row.Symbol] = row.FundingIntervalHours
		}
	}
	v.binanceFunding.set("", intervals)
	return intervals, nil
}

func (v *Venues) binanceHistory(ctx context.Context, asset string, since, now time.Time) ([]VenueReading, error) {
	limit := int(now.Sub(since)/venueHistoryPeriod) + 1
	var readings []VenueReading
	for _, contract := range []string{asset + "USDT", asset + "USDC"} {
		points := []OpenInterestPoint{}
		var endTime int64
		for len(points) < limit {
			want := min(openInterestPageSize, limit-len(points))
			page, err := v.binance.openInterest(ctx, contract, "5m", want, endTime)
			if err != nil {
				return nil, err
			}
			points = append(page, points...)
			if len(page) < want {
				break
			}
			endTime = page[0].Time*1000 - 1
		}
		for _, point := range points {
			readings = append(readings, VenueReading{Venue: VenueBinance, Contract: contract, Time: time.Unix(point.Time, 0), OpenInterest: point.OpenInterest})
		}
	}
	return readings, nil
}

// --- Bybit (linear USDT and inverse contracts; both sides reported, the single side used) ---

type bybitTicker struct {
	SingleOpenInterest  string `json:"singleOpenInterest"`
	MarkPrice           string `json:"markPrice"`
	FundingRate         string `json:"fundingRate"`
	FundingIntervalHour string `json:"fundingIntervalHour"`
}

type bybitAnswer[T any] struct {
	RetCode int    `json:"retCode"`
	RetMsg  string `json:"retMsg"`
	Result  struct {
		List           []T    `json:"list"`
		NextPageCursor string `json:"nextPageCursor"`
	} `json:"result"`
}

// bybitGet reads one answer; known is false for a contract Bybit does not list.
func bybitGet[T any](ctx context.Context, client *binanceClient, path string, query url.Values) (answer bybitAnswer[T], known bool, err error) {
	if err := client.get(ctx, path, query, &answer, maxVenueResponseBytes); err != nil {
		return answer, false, err
	}
	switch answer.RetCode {
	case 0:
		return answer, true, nil
	case bybitInvalidParams:
		return answer, false, nil
	default:
		return answer, false, fmt.Errorf("%w: bybit %d %s", errVenueRefused, answer.RetCode, answer.RetMsg)
	}
}

func (v *Venues) bybitReadings(ctx context.Context, asset string) ([]VenueReading, error) {
	var readings []VenueReading
	for _, contract := range []struct{ category, symbol string }{{"linear", asset + "USDT"}, {"inverse", asset + "USD"}} {
		answer, known, err := bybitGet[bybitTicker](ctx, v.bybit, "/v5/market/tickers", url.Values{"category": {contract.category}, "symbol": {contract.symbol}})
		if err != nil {
			return nil, err
		}
		if !known || len(answer.Result.List) == 0 {
			continue
		}
		ticker := answer.Result.List[0]
		values, err := parseFloats(ticker.SingleOpenInterest, ticker.MarkPrice, ticker.FundingRate)
		if err != nil {
			return nil, err
		}
		interest := values[0]
		if contract.category == "inverse" {
			// Inverse contracts are counted in dollars.
			if values[1] <= 0 {
				return nil, fmt.Errorf("%w: bybit mark price", ErrInvalidResponse)
			}
			interest /= values[1]
		}
		hours := fundingHours
		if parsed, err := strconv.Atoi(ticker.FundingIntervalHour); err == nil && parsed > 0 {
			hours = parsed
		}
		reading, err := newReading(VenueBybit, contract.symbol, interest, values[2]*fundingHours/float64(hours))
		if err != nil {
			return nil, err
		}
		readings = append(readings, reading)
	}
	return readings, nil
}

type bybitInterest struct {
	SingleOpenInterest string `json:"singleOpenInterest"`
	Timestamp          string `json:"timestamp"`
}

func (v *Venues) bybitHistory(ctx context.Context, asset string, since time.Time) ([]VenueReading, error) {
	contract := asset + "USDT"
	query := url.Values{
		"category": {"linear"}, "symbol": {contract}, "intervalTime": {"5min"},
		"limit": {strconv.Itoa(bybitPageSize)}, "startTime": {strconv.FormatInt(since.UnixMilli(), 10)},
	}
	var readings []VenueReading
	// Newest first, page by page towards since; a month is 44 pages.
	for range int(VenueHistory/venueHistoryPeriod)/bybitPageSize + 2 {
		answer, known, err := bybitGet[bybitInterest](ctx, v.bybit, "/v5/market/open-interest", query)
		if err != nil || !known {
			return readings, err
		}
		for _, row := range answer.Result.List {
			millis, err := strconv.ParseInt(row.Timestamp, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("%w: bybit timestamp", ErrInvalidResponse)
			}
			values, err := parseFloats(row.SingleOpenInterest)
			if err != nil || values[0] < 0 {
				return nil, fmt.Errorf("%w: bybit open interest", ErrInvalidResponse)
			}
			readings = append(readings, VenueReading{Venue: VenueBybit, Contract: contract, Time: time.UnixMilli(millis), OpenInterest: values[0]})
		}
		// The cursor shows whether older rows follow; a last page may still carry one, then the
		// next page is empty.
		if answer.Result.NextPageCursor == "" || len(answer.Result.List) == 0 {
			break
		}
		query.Set("cursor", answer.Result.NextPageCursor)
	}
	return readings, nil
}

// --- OKX (USDT and inverse swaps; open interest also given in the base asset) ---

type okxAnswer[T any] struct {
	Code string `json:"code"`
	Msg  string `json:"msg"`
	Data []T    `json:"data"`
}

// okxGet reads one answer; known is false for an instrument OKX does not list.
func okxGet[T any](ctx context.Context, client *binanceClient, path string, query url.Values) (data []T, known bool, err error) {
	var answer okxAnswer[T]
	if err := client.get(ctx, path, query, &answer, maxVenueResponseBytes); err != nil {
		return nil, false, err
	}
	switch answer.Code {
	case "0":
		return answer.Data, true, nil
	case okxUnknownInstrument:
		return nil, false, nil
	default:
		return nil, false, fmt.Errorf("%w: okx %s %s", errVenueRefused, answer.Code, answer.Msg)
	}
}

func okxSwaps(asset string) []string {
	return []string{asset + "-USDT-SWAP", asset + "-USD-SWAP"}
}

func (v *Venues) okxReadings(ctx context.Context, asset string) ([]VenueReading, error) {
	var readings []VenueReading
	for _, contract := range okxSwaps(asset) {
		interest, known, err := okxGet[struct {
			OICcy string `json:"oiCcy"`
		}](ctx, v.okx, "/api/v5/public/open-interest", url.Values{"instType": {"SWAP"}, "instId": {contract}})
		if err != nil {
			return nil, err
		}
		if !known || len(interest) == 0 {
			continue
		}
		funding, known, err := okxGet[struct {
			FundingRate     string `json:"fundingRate"`
			FundingTime     string `json:"fundingTime"`
			NextFundingTime string `json:"nextFundingTime"`
		}](ctx, v.okx, "/api/v5/public/funding-rate", url.Values{"instId": {contract}})
		if err != nil {
			return nil, err
		}
		if !known || len(funding) == 0 {
			continue
		}
		values, err := parseFloats(interest[0].OICcy, funding[0].FundingRate, funding[0].FundingTime, funding[0].NextFundingTime)
		if err != nil {
			return nil, err
		}
		// The rate applies at the coming settlement; the next one after it shows the interval.
		hours := fundingHours
		if spacing := int(math.Round((values[3] - values[2]) / float64(time.Hour/time.Millisecond))); spacing > 0 {
			hours = spacing
		}
		reading, err := newReading(VenueOKX, contract, values[0], values[1]*fundingHours/float64(hours))
		if err != nil {
			return nil, err
		}
		readings = append(readings, reading)
	}
	return readings, nil
}

func (v *Venues) okxHistory(ctx context.Context, asset string, since time.Time) ([]VenueReading, error) {
	var readings []VenueReading
	for _, contract := range okxSwaps(asset) {
		query := url.Values{"instId": {contract}, "period": {"1H"}, "limit": {strconv.Itoa(okxPageSize)}, "begin": {strconv.FormatInt(since.UnixMilli(), 10)}}
		// Rows of [time, contracts, base asset, dollars], newest first; a month is eight pages.
		for range int(VenueHistory/time.Hour)/okxPageSize + 2 {
			rows, known, err := okxGet[[]string](ctx, v.okx, "/api/v5/rubik/stat/contracts/open-interest-history", query)
			if err != nil {
				return nil, err
			}
			if !known {
				break
			}
			for _, row := range rows {
				if len(row) < 3 {
					return nil, fmt.Errorf("%w: okx history row", ErrInvalidResponse)
				}
				values, err := parseFloats(row[0], row[2])
				if err != nil || values[1] < 0 {
					return nil, fmt.Errorf("%w: okx open interest", ErrInvalidResponse)
				}
				readings = append(readings, VenueReading{Venue: VenueOKX, Contract: contract, Time: time.UnixMilli(int64(values[0])), OpenInterest: values[1]})
			}
			if len(rows) < okxPageSize {
				break
			}
			query.Set("end", rows[len(rows)-1][0])
		}
	}
	return readings, nil
}

// --- Hyperliquid (one list of all markets; both sides reported, halved) ---

func (v *Venues) hyperliquidReadings(ctx context.Context, asset string) ([]VenueReading, error) {
	var answer []json.RawMessage
	if err := v.hyperliquid.post(ctx, "/info", map[string]string{"type": "metaAndAssetCtxs"}, &answer, maxVenueResponseBytes); err != nil {
		return nil, err
	}
	if len(answer) < 2 {
		return nil, fmt.Errorf("%w: hyperliquid markets", ErrInvalidResponse)
	}
	var meta struct {
		Universe []struct {
			Name string `json:"name"`
		} `json:"universe"`
	}
	var contexts []struct {
		OpenInterest string `json:"openInterest"`
		Funding      string `json:"funding"`
	}
	if json.Unmarshal(answer[0], &meta) != nil || json.Unmarshal(answer[1], &contexts) != nil || len(contexts) != len(meta.Universe) {
		return nil, fmt.Errorf("%w: hyperliquid markets", ErrInvalidResponse)
	}
	for i, market := range meta.Universe {
		if market.Name != asset {
			continue
		}
		values, err := parseFloats(contexts[i].OpenInterest, contexts[i].Funding)
		if err != nil {
			return nil, err
		}
		// Hourly funding; the open interest adds up longs and shorts.
		reading, err := newReading(VenueHyperliquid, asset, values[0]/2, values[1]*fundingHours)
		if err != nil {
			return nil, err
		}
		return []VenueReading{reading}, nil
	}
	return nil, nil
}

// --- Deribit (inverse perpetual counted in dollars) ---

func (v *Venues) deribitReadings(ctx context.Context, asset string) ([]VenueReading, error) {
	contract := asset + "-PERPETUAL"
	var answer struct {
		Result []struct {
			OpenInterest float64 `json:"open_interest"`
			MarkPrice    float64 `json:"mark_price"`
			Funding8h    float64 `json:"funding_8h"`
		} `json:"result"`
	}
	err := v.deribit.get(ctx, "/api/v2/public/get_book_summary_by_instrument", url.Values{"instrument_name": {contract}}, &answer, maxVenueResponseBytes)
	if errors.Is(err, ErrUnknownSymbol) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(answer.Result) == 0 {
		return nil, nil
	}
	summary := answer.Result[0]
	if summary.MarkPrice <= 0 {
		return nil, fmt.Errorf("%w: deribit mark price", ErrInvalidResponse)
	}
	reading, err := newReading(VenueDeribit, contract, summary.OpenInterest/summary.MarkPrice, summary.Funding8h)
	if err != nil {
		return nil, err
	}
	return []VenueReading{reading}, nil
}

// post performs one POST request with a JSON body through the circuit breaker and decodes the
// JSON answer into dst, like get.
func (c *binanceClient) post(ctx context.Context, path string, body any, dst any, maxBytes int64) error {
	if !c.breaker.allow() {
		return ErrUnavailable
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encode provider request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("build provider request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	return c.do(ctx, request, dst, maxBytes)
}
