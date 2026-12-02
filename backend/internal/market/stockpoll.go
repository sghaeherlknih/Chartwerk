package market

import (
	"context"
	"time"
)

// Polling stands in for the stream when the provider's live symbol limit (30 on the free plan) is
// reached: the stock's bar and ticker are read over REST every StockPollInterval during regular
// trading hours. Reads share the provider caches, so many viewers of one stock cost little.
const (
	StockPollInterval = 20 * time.Second

	// StatusLimited is the stream status of a polled chart while the market is open.
	StatusLimited = "limited"

	pollBufferSize = 8
)

// StockPoll is a live feed made of REST reads. It ends with its context.
type StockPoll struct {
	events chan Event
	status func() Event
}

// Events returns the channel on which the poll delivers updates.
func (p *StockPoll) Events() <-chan Event {
	return p.events
}

// Status returns the stream status to start with: "limited" while the market is open, else
// "closed" with the next open.
func (p *StockPoll) Status() Event {
	return p.status()
}

// PollChart reads the newest bar of symbol at interval and its ticker every StockPollInterval
// until ctx ends. A failed read reports "reconnecting" until a read succeeds again.
func (s *Stocks) PollChart(ctx context.Context, symbol string, interval Interval) *StockPoll {
	poll := s.newPoll(true)
	go poll.run(ctx, s.now, s.pollEvery, func(ctx context.Context) ([]Event, bool) {
		page, err := s.Candles(ctx, symbol, interval.Code, 1, time.Time{})
		if err != nil {
			return nil, false
		}
		var events []Event
		if n := len(page.Candles); n > 0 {
			events = append(events, Event{Kind: EventCandle, Candle: CandleUpdate{Symbol: symbol, Interval: interval.Code, Candle: page.Candles[n-1]}})
		}
		tickers, err := s.Tickers(ctx, []string{symbol})
		if err != nil {
			return events, false
		}
		for _, ticker := range tickers {
			events = append(events, Event{Kind: EventTicker, Ticker: ticker})
		}
		return events, true
	})
	return poll
}

// PollTickers reads the tickers of symbols every StockPollInterval until ctx ends. It sends no
// status; failed reads are retried with the next one.
func (s *Stocks) PollTickers(ctx context.Context, symbols []string) *StockPoll {
	poll := s.newPoll(false)
	go poll.run(ctx, s.now, s.pollEvery, func(ctx context.Context) ([]Event, bool) {
		tickers, err := s.Tickers(ctx, symbols)
		if err != nil {
			return nil, true
		}
		events := make([]Event, 0, len(tickers))
		for _, ticker := range tickers {
			events = append(events, Event{Kind: EventTicker, Ticker: ticker})
		}
		return events, true
	})
	return poll
}

// newPoll returns a poll; withStatus polls report the market state like the stock hub does.
func (s *Stocks) newPoll(withStatus bool) *StockPoll {
	status := func() Event { return Event{} }
	if withStatus {
		status = func() Event {
			now := s.now()
			if !MarketOpen(now) {
				return Event{Kind: EventStatus, Status: StatusClosed, NextOpen: NextMarketOpen(now).Unix()}
			}
			return Event{Kind: EventStatus, Status: StatusLimited}
		}
	}
	return &StockPoll{events: make(chan Event, pollBufferSize), status: status}
}

// run reads while the market is open, sends what it read and status changes, and waits every
// between reads.
func (p *StockPoll) run(ctx context.Context, now func() time.Time, every time.Duration, read func(context.Context) ([]Event, bool)) {
	send := func(event Event) bool {
		select {
		case p.events <- event:
			return true
		case <-ctx.Done():
			return false
		}
	}
	last := p.status()
	wait := time.NewTicker(every)
	defer wait.Stop()
	for {
		status := p.status()
		if MarketOpen(now()) {
			events, ok := read(ctx)
			if !ok && status.Kind == EventStatus {
				status = Event{Kind: EventStatus, Status: StatusReconnecting}
			}
			for _, event := range events {
				if !send(event) {
					return
				}
			}
		}
		if status.Kind == EventStatus && status != last {
			if !send(status) {
				return
			}
			last = status
		}
		select {
		case <-ctx.Done():
			return
		case <-wait.C:
		}
	}
}
