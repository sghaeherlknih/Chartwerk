// Package app is the single wiring place of the backend: it migrates the database, opens the
// shared resources and assembles the HTTP handler from the individual components.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"backend/internal/config"
	"backend/internal/database"
	"backend/internal/health"
	"backend/internal/httpserver"
	"backend/internal/logging"
	"backend/migrations"
)

const eventMigrated = "database.migrated"

// App owns the long-lived resources of the backend. Create it with New and release it with Close.
type App struct {
	pool    *pgxpool.Pool
	handler http.Handler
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

	router := httpserver.NewRouter(httpserver.RouterConfig{
		Logger:       logger,
		MaxBodyBytes: cfg.HTTP.MaxBodyBytes,
		Liveness:     health.Liveness(),
		Readiness:    health.Readiness(pool, cfg.Database.ConnectTimeout, logger),
	})
	return &App{pool: pool, handler: router}, nil
}

// Handler returns the HTTP handler that serves every backend route.
func (a *App) Handler() http.Handler {
	return a.handler
}

// Close releases the database connections. Call it once, after the HTTP server has stopped.
func (a *App) Close() {
	a.pool.Close()
}
