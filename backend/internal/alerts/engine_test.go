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

// cryptoCatalog knows crypto pairs by their base asset.
type cryptoCatalog map[string]string

func (c cryptoCatalog) Symbol(_ context.Context, symbol string) (market.SymbolInfo, error) {
	return market.SymbolInfo{Symbol: symbol, Base: c[symbol], Quote: "USDT", AssetClass: market.AssetClassCrypto}, nil
}

// recordedAssets lists the base assets whose derivatives are recorded.
type recordedAssets map[string]bool

func (r recordedAssets) Records(asset string) bool { return r[asset] }

func nextNotification(t *testing.T, notifications <-chan Notification) Notification {
	t.Helper()
	select {
	case notification := <-notifications:
		return notification
	case <-time.After(10 * time.Second):
		t.Fatal("no alert fired")
		return Notification{}
	}
}

func TestDerivativesAlertsFireWhenANewReadingIsRecorded(t *testing.T) {
	pool, _ := testsupport.NewMigratedPool(t)
	st := store.New(pool)
	ctx := context.Background()
	user, err := st.Queries().CreateUser(ctx, store.NewUser{Username: "derivatives-alerts", PasswordHash: "x", Role: "user"})
	require.NoError(t, err)
	for _, alert := range []store.NewAlert{
		{Symbol: "BTCUSDT", Metric: MetricOpenInterestChange1h, Condition: ConditionBelow, Price: -5, Frequency: FrequencyOnce},
		{Symbol: "BTCUSDT", Metric: MetricFunding, Condition: ConditionCrossingUp, Price: 0.01, Frequency: FrequencyOnce},
		// ETH is not recorded: the alert stays active and silent.
		{Symbol: "ETHUSDT", Metric: MetricFunding, Condition: ConditionAbove, Price: -100, Frequency: FrequencyOnce},
	} {
		_, err := st.Queries().CreateAlert(ctx, user.ID, alert)
		require.NoError(t, err)
	}
	now := time.Now().UTC().Truncate(market.DerivativesInterval)
	save := func(at time.Time, interest, funding float64) {
		t.Helper()
		readings := []market.VenueReading{{Venue: market.VenueBinance, Contract: "BTCUSDT", Time: at, OpenInterest: interest, Funding: &funding}}
		require.NoError(t, st.Queries().SaveDerivativesReadings(ctx, "BTC", readings))
	}
	// Positions closed within the hour; funding 0.005 % per eight hours.
	save(now.Add(-time.Hour), 100, 0.00005)
	save(now, 90, 0.00005)

	logger := logging.New(&bytes.Buffer{}, slog.LevelDebug)
	broker := NewBroker()
	notifications, unsubscribe := broker.Subscribe(user.ID)
	t.Cleanup(unsubscribe)
	engine := NewEngine(st, market.NewHub("ws://127.0.0.1:1/unused", logger), broker, logger, time.Hour)
	engine.WatchDerivatives(cryptoCatalog{"BTCUSDT": "BTC", "ETHUSDT": "ETH"}, recordedAssets{"BTC": true})
	engine.figuresPollInterval = 5 * time.Millisecond
	runEngine(t, engine)

	first := nextNotification(t, notifications)
	assert.Equal(t, MetricOpenInterestChange1h, first.Event.Metric)
	assert.Equal(t, -5.0, first.Event.Level)
	assert.InDelta(t, -10.0, first.Event.Price, 1e-9, "the value when it fired")
	assert.Equal(t, StatusTriggered, first.Alert.Status)

	// The first reading only sets where the funding starts; the next one crosses 0.01 %.
	save(now.Add(market.DerivativesInterval), 90, 0.00015)
	second := nextNotification(t, notifications)
	assert.Equal(t, MetricFunding, second.Event.Metric)
	assert.Equal(t, "BTCUSDT", second.Event.Symbol)
	assert.InDelta(t, 0.015, second.Event.Price, 1e-9)
	assert.Equal(t, MetricFunding, PushMessage(second.Event).Metric, "the phone is told what was watched")

	select {
	case notification := <-notifications:
		t.Fatalf("an alert on an asset that is not recorded fired: %+v", notification.Event)
	case <-time.After(300 * time.Millisecond):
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
