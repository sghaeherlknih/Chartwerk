package alerts

import (
	"bytes"
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/logging"
	"backend/internal/market"
	"backend/internal/store"
	"backend/internal/testsupport"
)

// stockCatalog knows every symbol as a stock.
type stockCatalog struct{}

func (stockCatalog) Symbol(_ context.Context, symbol string) (market.SymbolInfo, error) {
	return market.SymbolInfo{Symbol: symbol, AssetClass: market.AssetClassStock}, nil
}

// scriptedDayBars answers each read with the next bar of a script (the last one stays) and
// counts the reads.
type scriptedDayBars struct {
	mu     sync.Mutex
	script []market.Candle
	reads  int
}

func (s *scriptedDayBars) DayBars(_ context.Context, symbols []string) (map[string]market.Candle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	bar := s.script[min(s.reads, len(s.script)-1)]
	s.reads++
	bars := make(map[string]market.Candle, len(symbols))
	for _, symbol := range symbols {
		bars[symbol] = bar
	}
	return bars, nil
}

func (s *scriptedDayBars) Reads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads
}

// stockEngine returns an engine that watches stocks at the fixed time now, with one user and an
// AAPL alert crossing up through 200, and the user's notifications.
func stockEngine(t *testing.T, now time.Time, prices StockPrices) (*Engine, <-chan Notification) {
	t.Helper()
	pool, _ := testsupport.NewMigratedPool(t)
	st := store.New(pool)
	ctx := context.Background()
	user, err := st.Queries().CreateUser(ctx, store.NewUser{Username: "stock-alerts", PasswordHash: "x", Role: "user"})
	require.NoError(t, err)
	_, err = st.Queries().CreateAlert(ctx, user.ID, store.NewAlert{Symbol: "AAPL", Condition: ConditionCrossingUp, Price: 200, Frequency: "once"})
	require.NoError(t, err)

	logger := logging.New(&bytes.Buffer{}, slog.LevelDebug)
	broker := NewBroker()
	notifications, unsubscribe := broker.Subscribe(user.ID)
	t.Cleanup(unsubscribe)
	engine := NewEngine(st, market.NewHub("ws://127.0.0.1:1/unused", logger), broker, logger, time.Hour)
	engine.WatchStocks(stockCatalog{}, prices)
	engine.now = func() time.Time { return now }
	engine.stockPollInterval = 5 * time.Millisecond
	return engine, notifications
}

func runEngine(t *testing.T, engine *Engine) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		engine.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

func TestStockAlertsFireOnADayHighReachedBetweenTwoReads(t *testing.T) {
	day := time.Date(2026, time.November, 30, 0, 0, 0, 0, time.UTC).Unix()
	prices := &scriptedDayBars{script: []market.Candle{
		{Time: day, High: 199, Low: 195, Close: 199},
		// The price touched 201 between the reads and fell back: only the day high shows it.
		{Time: day, High: 201, Low: 195, Close: 199.5},
	}}
	open := time.Date(2026, time.November, 30, 16, 0, 0, 0, time.UTC) // Monday, 11:00 in New York
	engine, notifications := stockEngine(t, open, prices)

	runEngine(t, engine)

	select {
	case notification := <-notifications:
		assert.Equal(t, "AAPL", notification.Event.Symbol)
		assert.Equal(t, ConditionCrossingUp, notification.Event.Condition)
		assert.Equal(t, 200.0, notification.Event.Level)
		assert.Equal(t, 199.5, notification.Event.Price)
		assert.Equal(t, StatusTriggered, notification.Alert.Status, "a once alert is done after firing")
	case <-time.After(10 * time.Second):
		t.Fatal("the stock alert did not fire")
	}
}

func TestStockPricesAreNotReadWhileTheMarketIsClosed(t *testing.T) {
	prices := &scriptedDayBars{script: []market.Candle{{Time: 1, High: 250, Low: 150, Close: 250}}}
	saturday := time.Date(2026, time.November, 28, 16, 0, 0, 0, time.UTC)
	engine, notifications := stockEngine(t, saturday, prices)

	runEngine(t, engine)

	select {
	case notification := <-notifications:
		t.Fatalf("an alert fired while the market was closed: %+v", notification.Event)
	case <-time.After(300 * time.Millisecond):
	}
	assert.Zero(t, prices.Reads())
}
