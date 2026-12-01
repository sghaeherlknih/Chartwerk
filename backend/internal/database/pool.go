// Package database opens the PostgreSQL connection pool and applies schema migrations.
package database

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"

	"backend/internal/config"
)

// paramStatementTimeout is the PostgreSQL setting that aborts any statement running too long.
const paramStatementTimeout = "statement_timeout"

// Connect opens a connection pool and verifies the database answers within the connect timeout.
// Every statement on the pool is bounded by cfg.StatementTimeout (performance.md).
// The returned error never contains the database password.
func Connect(ctx context.Context, cfg config.DatabaseConfig) (*pgxpool.Pool, error) {
	poolConfig, err := newPoolConfig(cfg)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, cfg.ConnectTimeout)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("reach database: %w", err)
	}
	return pool, nil
}

// newPoolConfig translates the validated configuration into pgx settings.
func newPoolConfig(cfg config.DatabaseConfig) (*pgxpool.Config, error) {
	// Host, database and user are restricted to a safe alphabet by the config package, so they
	// cannot inject further connection keys. The password is assigned to the struct below
	// instead of being formatted into the string, which keeps it out of parse errors.
	connString := fmt.Sprintf("host=%s port=%d dbname=%s user=%s sslmode=%s connect_timeout=%d",
		cfg.Host, cfg.Port, cfg.Name, cfg.User, cfg.SSLMode, int(cfg.ConnectTimeout.Seconds()))
	poolConfig, err := pgxpool.ParseConfig(connString)
	if err != nil {
		return nil, fmt.Errorf("build database configuration: %w", err)
	}
	poolConfig.ConnConfig.Password = cfg.Password
	poolConfig.MaxConns = cfg.MaxConns
	poolConfig.ConnConfig.RuntimeParams[paramStatementTimeout] = milliseconds(cfg.StatementTimeout.Milliseconds())
	return poolConfig, nil
}

func milliseconds(value int64) string {
	return strconv.FormatInt(value, 10)
}
