package market

import (
	"slices"
	"time"
)

// runningBar is the forming bar of one stock chart interval, kept in memory only. It combines
// the completed minutes loaded over REST (the seed), the provider's minute bars and the trades
// of minutes whose minute bar has not arrived yet. A minute is counted once: a minute bar
// replaces the trades of its minute, and nothing up to the seed's last minute is added again.
type runningBar struct {
	bucket int64
	seed   *formingBar
	bars   map[int64]Candle // minute bars from the stream, by minute
	trades map[int64]Candle // minutes built from trades, until their minute bar arrives
	// reliable is false while earlier minutes of the bar are unknown (no seed yet); such a bar is
	// not reported, so the chart keeps the complete bar it loaded.
	reliable bool
}

func newRunningBar() *runningBar {
	return &runningBar{bars: make(map[int64]Candle), trades: make(map[int64]Candle)}
}

// roll moves to bucket when it is newer; false means the update belongs to an older bar.
func (b *runningBar) roll(bucket int64) bool {
	switch {
	case bucket < b.bucket:
		return false
	case bucket == b.bucket:
		return true
	}
	if b.bucket != 0 {
		// The stream has been followed since the previous bar, so this bar is seen from its start.
		b.reliable = true
	}
	b.bucket = bucket
	b.seed = nil
	clear(b.bars)
	clear(b.trades)
	return true
}

// covered returns the open time of the last minute the seed holds.
func (b *runningBar) covered() int64 {
	if b.seed != nil {
		return b.seed.through
	}
	return b.bucket - 60
}

// trade adds one trade at minute (the minute's open time) of the bar opening at bucket.
func (b *runningBar) trade(bucket, minute int64, price, size float64) bool {
	if !b.roll(bucket) || minute <= b.covered() {
		return false
	}
	if _, final := b.bars[minute]; final {
		return false
	}
	current, ok := b.trades[minute]
	if !ok {
		b.trades[minute] = Candle{Time: minute, Open: price, High: price, Low: price, Close: price, Volume: size}
		return true
	}
	current.High = max(current.High, price)
	current.Low = min(current.Low, price)
	current.Close = price
	current.Volume += size
	b.trades[minute] = current
	return true
}

// minuteBar records the provider's final bar of one minute.
func (b *runningBar) minuteBar(bucket int64, bar Candle) bool {
	if !b.roll(bucket) || bar.Time <= b.covered() {
		return false
	}
	b.bars[bar.Time] = bar
	delete(b.trades, bar.Time)
	return true
}

// seedWith sets the completed part of the bar. false means the bar moved on while the seed was
// loading; a later bar is then complete on its own.
func (b *runningBar) seedWith(seed formingBar) bool {
	if seed.bucket < b.bucket {
		return false
	}
	b.roll(seed.bucket)
	b.seed = &seed
	for minute := range b.bars {
		if minute <= seed.through {
			delete(b.bars, minute)
		}
	}
	for minute := range b.trades {
		if minute <= seed.through {
			delete(b.trades, minute)
		}
	}
	b.reliable = true
	return true
}

// current returns the bar as known now; ok is false while it is incomplete or empty.
func (b *runningBar) current() (Candle, bool) {
	if !b.reliable {
		return Candle{}, false
	}
	var bar Candle
	has := false
	add := func(part Candle) {
		if !has {
			bar, has = part, true
			return
		}
		bar = mergeBar(bar, part)
	}
	if b.seed != nil && b.seed.has {
		add(b.seed.bar)
	}
	minutes := make([]int64, 0, len(b.bars)+len(b.trades))
	for minute := range b.bars {
		minutes = append(minutes, minute)
	}
	for minute := range b.trades {
		minutes = append(minutes, minute)
	}
	slices.Sort(minutes)
	for _, minute := range minutes {
		if part, ok := b.bars[minute]; ok {
			add(part)
		} else {
			add(b.trades[minute])
		}
	}
	if !has {
		return Candle{}, false
	}
	bar.Time = b.bucket
	return bar, true
}

// runningTicker keeps a stock's day statistics current from its trades.
type runningTicker struct {
	ticker Ticker
	// day is the trading day (midnight UTC of the New York date) the statistics belong to, close
	// the last regular-hours price of that day.
	day    int64
	close  float64
	seeded bool
}

func (t *runningTicker) seedWith(seed stockTicker) {
	t.ticker, t.day, t.close, t.seeded = seed.ticker, seed.day, seed.close, true
}

// trade applies one regular-hours trade. The first trade of a new day starts new statistics,
// with the previous day's close as reference.
func (t *runningTicker) trade(at time.Time, price, size float64) bool {
	if !t.seeded {
		return false
	}
	if day := newYorkDate(at).Unix(); day > t.day {
		t.ticker.OpenPrice = t.close
		t.ticker.HighPrice, t.ticker.LowPrice = price, price
		t.ticker.Volume, t.ticker.QuoteVolume = 0, 0
		t.day = day
	}
	t.close = price
	t.ticker.LastPrice = price
	t.ticker.HighPrice = max(t.ticker.HighPrice, price)
	t.ticker.LowPrice = min(t.ticker.LowPrice, price)
	t.ticker.Volume += size
	t.ticker.QuoteVolume += size * price
	if t.ticker.OpenPrice > 0 {
		t.ticker.ChangePercent = (price - t.ticker.OpenPrice) / t.ticker.OpenPrice * 100
	}
	return true
}
