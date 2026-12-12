// Package app is the single wiring place of the backend: it migrates the database, opens the
// shared resources and assembles the HTTP handler from the individual components.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"backend/internal/accounts"
	"backend/internal/alerts"
	"backend/internal/config"
	"backend/internal/database"
	"backend/internal/handlers"
	"backend/internal/health"
	"backend/internal/httpserver"
	"backend/internal/logging"
	"backend/internal/market"
	"backend/internal/paper"
	"backend/internal/portfolio"
	"backend/internal/security"
	"backend/internal/store"
	"backend/migrations"
)

const (
	eventMigrated         = "database.migrated"
	eventSetupUnavailable = "auth.setup_unavailable"
	eventSetupStillOpen   = "auth.setup_code_unused"

	sessionCleanupInterval = time.Hour
)

// App owns the long-lived resources of the backend. Create it with New and release it with Close.
type App struct {
	pool           *pgxpool.Pool
	handler        http.Handler
	stopBackground context.CancelFunc
	background     *sync.WaitGroup
}

// New brings the schema up to date, connects to the database and builds the HTTP handler.
// It returns an error instead of a partially working App when any step fails, so the process
// never serves traffic against a missing or half-migrated database.
func New(ctx context.Context, cfg config.Config, logger *logging.Logger) (*App, error) {
	version, err := database.Migrate(ctx, cfg.Database, migrations.Files)
	if err != nil {
		return nil, fmt.Errorf("migrate database: %w", err)
	}
	logger.Info(ctx, eventMigrated, "database schema is up to date", slog.Uint64("version", uint64(version)))

	pool, err := database.Connect(ctx, cfg.Database)
	if err != nil {
		return nil, fmt.Errorf("connect to database: %w", err)
	}

	st := store.New(pool)
	service, err := accounts.NewService(st, security.NewPasswordHasher(), cfg.Auth.SetupCode, cfg.Auth.Passkeys, logger)
	if err != nil {
		pool.Close()
		return nil, err
	}
	if err := reportSetupState(ctx, service, logger); err != nil {
		pool.Close()
		return nil, err
	}
	clientIP := security.NewClientIPResolver(cfg.Auth.ClientIPHeader, logger)
	marketService := market.NewService(cfg.Market.RESTURL, cfg.Market.RequestTimeout, logger)
	hub := market.NewHub(cfg.Market.StreamURL, logger)
	commodities := market.NewCommodities(cfg.Market.FuturesURL, cfg.Market.RequestTimeout, logger)
	commodityHub := market.NewHub(cfg.Market.CommodityStreamURL, logger)
	markets, stocks, stockHub := newMarkets(cfg.Market, marketService, commodities, logger)
	futures := market.NewFutures(cfg.Market.FuturesURL, cfg.Market.RequestTimeout)
	openInterest := futures.NewOpenInterestRecorder(st.Queries(), cfg.Market.FuturesSymbols, logger)
	orderBooks := marketService.NewOrderBookRecorder(st.Queries(), cfg.Market.OrderBookSymbols, logger)
	liquidations := market.NewLiquidationRecorder(cfg.Market.LiquidationStreamURL, st.Queries(), cfg.Market.FuturesSymbols, logger)
	venues := market.NewVenues(market.VenueURLs{
		Binance: cfg.Market.FuturesURL, Bybit: cfg.Market.BybitURL, OKX: cfg.Market.OKXURL,
		Hyperliquid: cfg.Market.HyperliquidURL, Deribit: cfg.Market.DeribitURL,
	}, cfg.Market.RequestTimeout)
	derivatives := market.NewDerivativesRecorder(venues, st.Queries(), cfg.Market.DerivativesAssets, logger)
	broker := alerts.NewBroker()
	alertEngine := alerts.NewEngine(st, hub, broker, logger, alerts.DefaultReloadInterval)
	if stocks != nil {
		alertEngine.WatchStocks(markets, stocks)
	}
	alertEngine.WatchCommodities(markets, commodityHub)
	alertEngine.WatchDerivatives(markets, derivatives)
	paperBroker := paper.NewBroker()
	paperService := paper.NewService(st, marketService, paperBroker, logger)
	paperEngine := paper.NewEngine(paperService, st, hub, logger, paper.DefaultReloadInterval)
	pushService, err := newPushService(ctx, cfg.Push, st, logger)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("start push notifications: %w", err)
	}
	if pushService != nil {
		alertEngine.NotifyDevices(pushService)
		paperService.NotifyDevices(pushService)
	}
	router := httpserver.NewRouter(httpserver.RouterConfig{
		Logger:       logger,
		MaxBodyBytes: cfg.HTTP.MaxBodyBytes,
		Liveness:     health.Liveness(),
		Readiness:    health.Readiness(pool, cfg.Database.ConnectTimeout, logger),
		Sessions:     service,
		Auth:         handlers.NewAuthHandler(service, clientIP, logger),
		Users:        handlers.NewUsersHandler(service, logger),
		Market: handlers.NewMarketHandler(markets, marketService, hub, stockHub, logger).WithCommodities(commodities, commodityHub).
			WithLiquidity(futures, orderBooks, st.Queries()).WithLiquidations(liquidations, st.Queries()).WithDerivatives(derivatives, st.Queries()).
			WithCoinbase(market.NewCoinbasePremium(marketService, cfg.Market.CoinbaseURL, cfg.Market.RequestTimeout)),
		Drawings:   handlers.NewDrawingsHandler(st, logger),
		Alerts:     handlers.NewAlertsHandler(st, markets, alertEngine, broker, logger).WithDerivatives(derivatives),
		Watchlists: handlers.NewWatchlistsHandler(st, markets, logger),
		Settings:   handlers.NewSettingsHandler(st, logger),
		Paper:      handlers.NewPaperHandler(paperService, paperBroker, logger),
		Scripts:    handlers.NewScriptsHandler(st, logger),
		Push:       handlers.NewPushHandler(st, pushService, logger),
		Portfolio:  newPortfolioHandler(cfg.Portfolio, logger),
	})

	// Background jobs outlive the start-up context and stop only through Close.
	backgroundCtx, stopBackground := context.WithCancel(context.WithoutCancel(ctx))
	var background sync.WaitGroup
	background.Go(func() { service.RunSessionCleanup(backgroundCtx, sessionCleanupInterval) })
	background.Go(func() { hub.Run(backgroundCtx) })
	background.Go(func() { commodityHub.Run(backgroundCtx) })
	background.Go(func() { orderBooks.Run(backgroundCtx) })
	background.Go(func() { openInterest.Run(backgroundCtx) })
	background.Go(func() { liquidations.Run(backgroundCtx) })
	background.Go(func() { derivatives.Run(backgroundCtx) })
	if stockHub != nil {
		background.Go(func() { stockHub.Run(backgroundCtx) })
	}
	background.Go(func() { alertEngine.Run(backgroundCtx) })
	background.Go(func() { paperEngine.Run(backgroundCtx) })
	background.Go(func() { pushService.Run(backgroundCtx) })

	return &App{pool: pool, handler: router, stopBackground: stopBackground, background: &background}, nil
}

// newPortfolioHandler serves the purchases from BTCTracker when the bridge is configured; without
// it the route answers 404 like an unknown one.
func newPortfolioHandler(cfg config.PortfolioConfig, logger *logging.Logger) *handlers.PortfolioHandler {
	if !cfg.Enabled() {
		return handlers.NewPortfolioHandler(nil, "", logger)
	}
	return handlers.NewPortfolioHandler(portfolio.New(cfg.URL, cfg.Token, cfg.RequestTimeout), cfg.Username, logger)
}

// newMarkets combines the market data providers: crypto pairs first, then the commodity
// contracts, then US stocks when their keys are set. A stock named like a crypto pair (a handful,
// e.g. ETHU) thereby stays hidden and saved crypto charts keep their meaning. Requests and live
// symbols are spread over all stock keys. Alerts watch all three; paper trading keeps using the
// crypto service only.
func newMarkets(cfg config.MarketConfig, crypto, commodities *market.Service, logger *logging.Logger) (*market.Markets, *market.Stocks, *market.StockHub) {
	if !cfg.Stocks.Enabled() {
		return market.NewMarkets(crypto, commodities), nil, nil
	}
	keys := make([]market.Credentials, 0, len(cfg.Stocks.Keys))
	for _, key := range cfg.Stocks.Keys {
		keys = append(keys, market.Credentials{KeyID: key.KeyID, SecretKey: key.SecretKey})
	}
	stocks := market.NewStocks(cfg.Stocks.RESTURL, cfg.Stocks.TradingURLs, keys, cfg.RequestTimeout, logger)
	return market.NewMarkets(crypto, commodities, stocks), stocks, market.NewStockHub(cfg.Stocks.StreamURL, keys, stocks, logger)
}

// Handler returns the HTTP handler that serves every backend route.
func (a *App) Handler() http.Handler {
	return a.handler
}

// Close stops the background jobs and releases the database connections. Call it once, after
// the HTTP server has stopped.
func (a *App) Close() {
	a.stopBackground()
	a.background.Wait()
	a.pool.Close()
}

// reportSetupState tells the operator when nobody can sign in yet, or when the setup code is
// still configured although it is no longer needed.
func reportSetupState(ctx context.Context, service *accounts.Service, logger *logging.Logger) error {
	status, err := service.SetupStatus(ctx)
	if err != nil {
		return fmt.Errorf("read setup state: %w", err)
	}
	switch {
	case status.Required && !status.Enabled:
		logger.Warn(ctx, eventSetupUnavailable,
			"no account exists and SETUP_CODE is not set; set it to create the first administrator")
	case !status.Required && status.Enabled:
		logger.Info(ctx, eventSetupStillOpen,
			"setup is complete; SETUP_CODE is no longer needed and can be removed")
	}
	return nil
}
