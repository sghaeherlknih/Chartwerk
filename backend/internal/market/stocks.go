package market

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Stock limits. A page holds at most MaxStockCandles bars; older pages reach back to 2016.
const (
	MaxStockCandles = 1000

	stockLatestTTL    = 2 * time.Second
	stockHistoryTTL   = 10 * time.Minute
	stockTickerTTL    = 3 * time.Second
	stockCacheEntries = 256
	maxStockPages     = 5
	// The stock provider's history starts in 2016.
	stockHistoryStart = 1451606400 // 2016-01-01
	stockPricePlaces  = 2
	stockQuote        = "USD"
	// Regular trading minutes of a full session.
	sessionMinutes = sessionCloseMinute - sessionOpenMinute
	// The free plan serves full-market bars up to 15 minutes before now; the margin covers a clock
	// that runs ahead. The newer minutes come from IEX.
	sipDelay = 20 * time.Minute
	// After the provider refused the full-market feed, every bar comes from IEX for this long.
	sipRetry = 10 * time.Minute
)

// ErrUnsupportedInterval means the interval cannot be built for this symbol (stocks have no
// second bars).
var ErrUnsupportedInterval = errors.New("interval not offered for this symbol")

// stockListing is one stock of the catalog. Aliases are extra search words.
type stockListing struct {
	symbol  string
	name    string
	aliases []string
}

// stockListings is the stock catalog: the requested US stocks and ETFs plus the most traded large
// caps. "NASDAQ" finds the Nasdaq-100 ETF QQQ. The list stays below the provider's free-plan
// limit of 30 live symbols. None of the symbols is a crypto pair, so no listing hides one.
var stockListings = []stockListing{
	{symbol: "QQQ", name: "Invesco QQQ Trust (Nasdaq-100)", aliases: []string{"NASDAQ", "NASDAQ100", "NDX"}},
	{symbol: "SPY", name: "SPDR S&P 500 ETF", aliases: []string{"SP500", "SPX"}},
	{symbol: "AAPL", name: "Apple"},
	{symbol: "MSFT", name: "Microsoft"},
	{symbol: "NVDA", name: "NVIDIA"},
	{symbol: "AMZN", name: "Amazon"},
	{symbol: "GOOGL", name: "Alphabet (Class A)"},
	{symbol: "META", name: "Meta Platforms"},
	{symbol: "TSLA", name: "Tesla"},
	{symbol: "AMD", name: "Advanced Micro Devices"},
}

// Stocks serves US stocks from the stock provider (Alpaca) with caching in front. Bars come from
// all US exchanges, except the last minutes and the live data, which the free plan offers from
// IEX only. Intraday bars cover regular trading hours only and start at the session open (an hour
// bar runs from 09:30 to 10:30); day, week and month bars come from the provider's own bars.
type Stocks struct {
	client   *alpacaClient
	now      func() time.Time
	bySymbol map[string]SymbolInfo
	candles  *ttlCache[CandlePage]
	history  *ttlCache[CandlePage]
	tickers  *ttlCache[stockTicker]
	// sipRefusedUntil is the Unix time until which the full-market feed is not asked again.
	sipRefusedUntil atomic.Int64
}

// NewStocks returns the stock provider reading from restURL with the given credentials.
func NewStocks(restURL string, credentials Credentials, timeout time.Duration) *Stocks {
	bySymbol := make(map[string]SymbolInfo, len(stockListings))
	for _, listing := range stockListings {
		bySymbol[listing.symbol] = stockInfo(listing)
	}
	return &Stocks{
		client:   newAlpacaClient(restURL, credentials, timeout),
		now:      time.Now,
		bySymbol: bySymbol,
		candles:  newTTLCache[CandlePage](stockLatestTTL, stockCacheEntries),
		history:  newTTLCache[CandlePage](stockHistoryTTL, stockCacheEntries),
		tickers:  newTTLCache[stockTicker](stockTickerTTL, stockCacheEntries),
	}
}

func stockInfo(listing stockListing) SymbolInfo {
	return SymbolInfo{
		Symbol: listing.symbol, Base: listing.symbol, Quote: stockQuote, PricePrecision: stockPricePlaces,
		AssetClass: AssetClassStock, Name: listing.name,
	}
}

// SearchSymbols matches the symbol, the aliases and the name; an empty query lists all stocks.
func (s *Stocks) SearchSymbols(_ context.Context, query string, limit int) ([]SymbolInfo, error) {
	needle := strings.ToUpper(strings.TrimSpace(query))
	type ranked struct {
		info  SymbolInfo
		score int
		order int
	}
	var matches []ranked
	for order, listing := range stockListings {
		if score, ok := stockMatchScore(listing, needle); ok {
			matches = append(matches, ranked{info: s.bySymbol[listing.symbol], score: score, order: order})
		}
	}
	slices.SortStableFunc(matches, func(a, b ranked) int {
		if a.score != b.score {
			return a.score - b.score
		}
		return a.order - b.order
	})
	results := make([]SymbolInfo, 0, min(limit, len(matches)))
	for _, match := range matches[:min(limit, len(matches))] {
		results = append(results, match.info)
	}
	return results, nil
}

// stockMatchScore ranks a listing for needle; lower is better.
func stockMatchScore(listing stockListing, needle string) (int, bool) {
	name := strings.Map(func(r rune) rune {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, strings.ToUpper(listing.name))
	switch {
	case needle == "":
		return 0, true
	case listing.symbol == needle:
		return 0, true
	case slices.Contains(listing.aliases, needle):
		return 1, true
	case strings.HasPrefix(listing.symbol, needle):
		return 2, true
	case strings.HasPrefix(name, needle):
		return 3, true
	case slices.ContainsFunc(listing.aliases, func(alias string) bool { return strings.HasPrefix(alias, needle) }):
		return 4, true
	case strings.Contains(name, needle):
		return 5, true
	}
	return 0, false
}

// Symbol returns the catalog entry of symbol, or ErrUnknownSymbol.
func (s *Stocks) Symbol(_ context.Context, symbol string) (SymbolInfo, error) {
	info, ok := s.bySymbol[symbol]
	if !ok {
		return SymbolInfo{}, ErrUnknownSymbol
	}
	return info, nil
}

// stockPlan says how bars of an interval are built from the provider's bars.
type stockPlan struct {
	interval Interval
	// timeframe is the provider timeframe of the base bars, e.g. "30Min" or "1Day".
	timeframe string
	// factor is the most base bars one bar can hold.
	factor int
	// intraday bars start at the session open and step by seconds; longer bars are calendar
	// days, weeks or months.
	intraday bool
	seconds  int64
}

// stockBaseMinutes are the intraday base bars, largest first. Each divides 30 minutes, so its bars
// line up with the 09:30 open.
var stockBaseMinutes = []int{30, 15, 5, 1}

// stockPlanFor returns the plan of interval; ok is false for intervals stocks do not offer.
func stockPlanFor(interval Interval) (stockPlan, bool) {
	switch interval.unit {
	case 'm', 'h':
		minutes := interval.count
		if interval.unit == 'h' {
			minutes *= 60
		}
		for _, base := range stockBaseMinutes {
			if minutes%base != 0 {
				continue
			}
			// Bars longer than a session are cut at the close: one bar per day.
			factor := min(minutes, sessionMinutes) / base
			return stockPlan{
				interval: interval, timeframe: strconv.Itoa(base) + "Min", factor: max(factor, 1),
				intraday: true, seconds: int64(minutes) * 60,
			}, true
		}
	case 'd':
		return stockPlan{interval: interval, timeframe: "1Day", factor: interval.count}, true
	case 'w':
		return stockPlan{interval: interval, timeframe: "1Week", factor: interval.count}, true
	case 'M':
		return stockPlan{interval: interval, timeframe: "1Month", factor: interval.count}, true
	}
	return stockPlan{}, false
}

// StockIntervalSupported reports whether stock bars can be built for interval.
func StockIntervalSupported(interval Interval) bool {
	_, ok := stockPlanFor(interval)
	return ok
}

// bucket returns the open time of the bar that contains t; ok is false outside regular hours.
func (p stockPlan) bucket(t time.Time) (int64, bool) {
	session, ok := sessionAt(t)
	if !ok {
		return 0, false
	}
	if p.intraday {
		elapsed := int64(t.Sub(session.Open) / time.Second)
		return session.Open.Unix() + elapsed/p.seconds*p.seconds, true
	}
	return p.interval.BucketStart(newYorkDate(t).Unix()), true
}

// Candles returns up to limit (at most MaxStockCandles) bars ending at endTime (zero: now).
// HasMore is false once a page reaches the start of the provider's history (2016).
func (s *Stocks) Candles(ctx context.Context, symbol, code string, limit int, endTime time.Time) (CandlePage, error) {
	if _, err := s.Symbol(ctx, symbol); err != nil {
		return CandlePage{}, err
	}
	interval, ok := ParseInterval(code)
	if !ok {
		return CandlePage{}, fmt.Errorf("candles: unsupported interval %q", code)
	}
	plan, ok := stockPlanFor(interval)
	if !ok {
		return CandlePage{}, ErrUnsupportedInterval
	}
	limit = min(max(limit, 1), MaxStockCandles)
	cache := s.candles
	end := s.now()
	if !endTime.IsZero() {
		cache, end = s.history, endTime
	}
	key := symbol + "|" + code + "|" + strconv.Itoa(limit) + "|" + strconv.FormatInt(endTime.Unix(), 10)
	if cached, ok := cache.get(key); ok {
		return cached, nil
	}
	var page CandlePage
	var err error
	if plan.intraday {
		page, err = s.intradayBars(ctx, symbol, plan, limit, end)
	} else {
		page, err = s.calendarBars(ctx, symbol, plan, limit, end)
	}
	if err != nil {
		return CandlePage{}, err
	}
	cache.set(key, page)
	return page, nil
}

// pageOf returns bars read from start as a page; older bars may exist when the read stopped
// early or began after the start of the provider's history.
func pageOf(bars []Candle, start time.Time, complete bool) CandlePage {
	more := !complete || start.After(time.Unix(stockHistoryStart, 0))
	return CandlePage{Candles: bars, HasMore: len(bars) > 0 && more}
}

// intradayBars reads the newest regular-hours base bars and groups them into session-aligned
// bars. The oldest bar is dropped when its base bars may have been cut off by the limit.
func (s *Stocks) intradayBars(ctx context.Context, symbol string, plan stockPlan, limit int, end time.Time) (CandlePage, error) {
	want := (limit + 1) * plan.factor
	baseMinutes := plan.seconds / 60 / int64(plan.factor)
	// Calendar span holding want base bars: trading days times 7/5, doubled for holidays and
	// minutes without trades on the feed.
	tradingDays := int64(want)*max(baseMinutes, 1)/sessionMinutes + 1
	start := end.Add(-time.Duration(tradingDays*3+7) * 24 * time.Hour)
	base, complete, err := s.readBars(ctx, symbol, plan.timeframe, start, end, want, func(bar Candle) bool {
		return MarketOpen(time.Unix(bar.Time, 0))
	})
	if err != nil {
		return CandlePage{}, err
	}
	bars := groupBars(base, func(t int64) int64 {
		bucket, _ := plan.bucket(time.Unix(t, 0))
		return bucket
	})
	if !complete && len(bars) > limit {
		bars = bars[1:]
	}
	if len(bars) > limit {
		bars = bars[len(bars)-limit:]
	}
	return pageOf(bars, start, complete), nil
}

// calendarBars reads day, week or month bars and groups them for multiples such as 2D.
func (s *Stocks) calendarBars(ctx context.Context, symbol string, plan stockPlan, limit int, end time.Time) (CandlePage, error) {
	want := (limit + 1) * plan.factor
	var span time.Duration
	switch plan.interval.unit {
	case 'd':
		span = time.Duration(want*3/2+10) * 24 * time.Hour
	case 'w':
		span = time.Duration(want+2) * 7 * 24 * time.Hour
	default:
		span = time.Duration(want+2) * 31 * 24 * time.Hour
	}
	start := end.Add(-span)
	base, complete, err := s.readBars(ctx, symbol, plan.timeframe, start, end, want, nil)
	if err != nil {
		return CandlePage{}, err
	}
	// The provider stamps day bars with midnight New York time; the app uses midnight UTC of the
	// trading day (as for crypto day bars), weeks starting on Monday and calendar months.
	baseInterval, _ := ParseInterval("1" + string(plan.interval.unit))
	for i := range base {
		base[i].Time = baseInterval.BucketStart(newYorkDate(time.Unix(base[i].Time, 0)).Unix())
	}
	bars := groupBars(base, plan.interval.BucketStart)
	if !complete && plan.factor > 1 && len(bars) > limit {
		bars = bars[1:]
	}
	if len(bars) > limit {
		bars = bars[len(bars)-limit:]
	}
	return pageOf(bars, start, complete), nil
}

// readBars reads up to want bars of timeframe between start and end that pass keep (nil keeps
// all), newest pages first, and returns them oldest first. complete is true when no older bars
// exist in the range. Bars up to the history cutoff come from all US exchanges. The minutes after
// it, which the free plan holds back on that feed, come from IEX as minute bars that follow the
// others; the callers' grouping folds them into their bars (today's day bar, for instance).
func (s *Stocks) readBars(ctx context.Context, symbol, timeframe string, start, end time.Time, want int, keep func(Candle) bool) ([]Candle, bool, error) {
	if minimum := time.Unix(stockHistoryStart, 0); start.Before(minimum) {
		start = minimum
	}
	cutoff, ok := s.historyCutoff()
	if !ok {
		return s.pagedBars(ctx, alpacaLiveFeed, symbol, timeframe, start, end, want, keep)
	}
	var recent []Candle
	historyEnd := end
	if !end.Before(cutoff) {
		from := cutoff
		if start.After(cutoff) {
			from = start
		}
		// At most sipDelay of minutes: one page.
		minutes, err := s.client.bars(ctx, barsRequest{symbol: symbol, timeframe: "1Min", start: from, end: end, limit: alpacaMaxPageSize})
		if err != nil {
			return nil, false, err
		}
		for _, bar := range minutes.bars {
			if keep == nil || keep(bar) {
				recent = append(recent, bar)
			}
		}
		// The provider's end is inclusive; the cutoff minute belongs to the IEX part.
		historyEnd = cutoff.Add(-time.Second)
	}
	if !start.Before(cutoff) {
		return recent, true, nil
	}
	history, complete, err := s.pagedBars(ctx, alpacaHistoryFeed, symbol, timeframe, start, historyEnd, want, keep)
	if errors.Is(err, errFeedNotPermitted) {
		s.sipRefusedUntil.Store(s.now().Add(sipRetry).Unix())
		return s.pagedBars(ctx, alpacaLiveFeed, symbol, timeframe, start, end, want, keep)
	}
	if err != nil {
		return nil, false, err
	}
	return append(history, recent...), complete, nil
}

// historyCutoff is the time up to which bars come from all US exchanges (a full minute); ok is
// false while the provider refuses that feed, and every bar comes from IEX.
func (s *Stocks) historyCutoff() (time.Time, bool) {
	now := s.now()
	if now.Unix() < s.sipRefusedUntil.Load() {
		return time.Time{}, false
	}
	return now.Add(-sipDelay).Truncate(time.Minute), true
}

// pagedBars reads bars of one feed as readBars describes.
func (s *Stocks) pagedBars(ctx context.Context, feed, symbol, timeframe string, start, end time.Time, want int, keep func(Candle) bool) ([]Candle, bool, error) {
	var newestFirst []Candle
	token := ""
	for page := 0; page < maxStockPages; page++ {
		// Extended-hours bars are filtered out, so a page asks for more than still needed.
		size := min(alpacaMaxPageSize, max(1000, (want-len(newestFirst))*3))
		result, err := s.client.bars(ctx, barsRequest{
			symbol: symbol, feed: feed, timeframe: timeframe, start: start, end: end, limit: size, desc: true, pageToken: token,
		})
		if err != nil {
			return nil, false, err
		}
		for _, bar := range result.bars {
			if keep == nil || keep(bar) {
				newestFirst = append(newestFirst, bar)
			}
		}
		if len(newestFirst) >= want {
			newestFirst = newestFirst[:want]
			break
		}
		if result.nextPage == "" {
			slices.Reverse(newestFirst)
			return newestFirst, true, nil
		}
		token = result.nextPage
	}
	slices.Reverse(newestFirst)
	return newestFirst, false, nil
}

// groupBars merges ascending bars that share a bucket into one bar opening at the bucket.
func groupBars(bars []Candle, bucketOf func(int64) int64) []Candle {
	var result []Candle
	for _, bar := range bars {
		start := bucketOf(bar.Time)
		if n := len(result); n > 0 && result[n-1].Time == start {
			result[n-1] = mergeBar(result[n-1], bar)
			continue
		}
		bar.Time = start
		result = append(result, bar)
	}
	return result
}

// mergeBar extends bar a with the later bar b.
func mergeBar(a, b Candle) Candle {
	a.High = max(a.High, b.High)
	a.Low = min(a.Low, b.Low)
	a.Close = b.Close
	a.Volume += b.Volume
	return a
}

// Tickers returns the day statistics of the given stocks: last trade, the day's open, high, low
// and volume, and the change against the previous close (OpenPrice holds that close, so
// change = last / open - 1 as for crypto tickers).
func (s *Stocks) Tickers(ctx context.Context, symbols []string) ([]Ticker, error) {
	found, err := s.loadTickers(ctx, symbols)
	if err != nil {
		return nil, err
	}
	result := make([]Ticker, 0, len(symbols))
	for _, symbol := range symbols {
		if entry, ok := found[symbol]; ok {
			result = append(result, entry.ticker)
		}
	}
	return result, nil
}

// stockTicker is a ticker with the trading day it describes and that day's last price.
type stockTicker struct {
	ticker Ticker
	day    int64
	close  float64
}

// dayTicker returns the statistics a live ticker starts from.
func (s *Stocks) dayTicker(ctx context.Context, symbol string) (stockTicker, error) {
	found, err := s.loadTickers(ctx, []string{symbol})
	if err != nil {
		return stockTicker{}, err
	}
	entry, ok := found[symbol]
	if !ok {
		return stockTicker{}, fmt.Errorf("%w: no snapshot for %s", ErrUnavailable, symbol)
	}
	return entry, nil
}

func (s *Stocks) loadTickers(ctx context.Context, symbols []string) (map[string]stockTicker, error) {
	var missing []string
	found := make(map[string]stockTicker, len(symbols))
	for _, symbol := range symbols {
		if _, err := s.Symbol(ctx, symbol); err != nil {
			return nil, err
		}
		if entry, ok := s.tickers.get(symbol); ok {
			found[symbol] = entry
			continue
		}
		missing = append(missing, symbol)
	}
	if len(missing) == 0 {
		return found, nil
	}
	snapshots, err := s.client.snapshots(ctx, missing)
	if err != nil {
		return nil, err
	}
	for _, symbol := range missing {
		snapshot, ok := snapshots[symbol]
		if !ok {
			continue
		}
		entry, ok := snapshotTicker(symbol, snapshot)
		if !ok {
			continue
		}
		s.tickers.set(symbol, entry)
		found[symbol] = entry
	}
	return found, nil
}

func snapshotTicker(symbol string, snapshot alpacaSnapshot) (stockTicker, bool) {
	if snapshot.DailyBar == nil {
		return stockTicker{}, false
	}
	day := snapshot.DailyBar
	dayStart, err := time.Parse(time.RFC3339Nano, day.Time)
	if err != nil {
		return stockTicker{}, false
	}
	last := day.Close
	if snapshot.LatestTrade != nil && snapshot.LatestTrade.Price > 0 {
		last = snapshot.LatestTrade.Price
	}
	previous := day.Open
	if snapshot.PrevDailyBar != nil && snapshot.PrevDailyBar.Close > 0 {
		previous = snapshot.PrevDailyBar.Close
	}
	ticker := Ticker{
		Symbol: symbol, LastPrice: last, OpenPrice: previous, HighPrice: max(day.High, last), LowPrice: min(day.Low, last),
		Volume: day.Volume, QuoteVolume: day.Volume * day.Close,
	}
	if previous > 0 {
		ticker.ChangePercent = (last - previous) / previous * 100
	}
	return stockTicker{ticker: ticker, day: newYorkDate(dayStart).Unix(), close: day.Close}, true
}

// formingBar is the part of the forming bar that is already final: the minutes up to through
// (the open time of the last completed minute it covers).
type formingBar struct {
	bucket  int64
	bar     Candle
	has     bool
	through int64
}

// formingBar loads the completed regular-hours minutes of the bar of plan that is forming at now.
// Day and longer bars add the earlier trading days of the bar from day bars. The current minute
// is left out: its trades arrive over the stream, and its minute bar follows when it ends.
func (s *Stocks) formingBar(ctx context.Context, symbol string, plan stockPlan, now time.Time) (formingBar, error) {
	bucket, ok := plan.bucket(now)
	if !ok {
		return formingBar{}, errors.New("the market is closed")
	}
	session, _ := sessionAt(now)
	result := formingBar{bucket: bucket}
	minutesFrom := time.Unix(bucket, 0)
	if !plan.intraday {
		minutesFrom = session.Open
		first := time.Unix(bucket, 0).UTC()
		firstDay := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, newYork)
		today := time.Date(session.Open.Year(), session.Open.Month(), session.Open.Day(), 0, 0, 0, 0, newYork)
		if firstDay.Before(today) {
			days, _, err := s.readBars(ctx, symbol, "1Day", firstDay, today.Add(-time.Second), alpacaMaxPageSize, nil)
			if err != nil {
				return formingBar{}, err
			}
			for _, day := range days {
				if plan.interval.BucketStart(newYorkDate(time.Unix(day.Time, 0)).Unix()) == bucket {
					result.add(day)
				}
			}
		}
	}
	currentMinute := now.Truncate(time.Minute).Unix()
	minutes, _, err := s.readBars(ctx, symbol, "1Min", minutesFrom, now, alpacaMaxPageSize, nil)
	if err != nil {
		return formingBar{}, err
	}
	result.through = session.Open.Unix() - 60
	if plan.intraday {
		result.through = max(result.through, bucket-60)
	}
	for _, minute := range minutes {
		if minute.Time >= currentMinute || !MarketOpen(time.Unix(minute.Time, 0)) {
			continue
		}
		if minuteBucket, _ := plan.bucket(time.Unix(minute.Time, 0)); minuteBucket != bucket {
			continue
		}
		result.add(minute)
		result.through = max(result.through, minute.Time)
	}
	return result, nil
}

func (f *formingBar) add(bar Candle) {
	if !f.has {
		f.bar, f.has = bar, true
		f.bar.Time = f.bucket
		return
	}
	f.bar = mergeBar(f.bar, bar)
}
