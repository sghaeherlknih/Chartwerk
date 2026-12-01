// Package testsupport holds helpers shared by integration tests. It is imported by tests only.
package testsupport

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"backend/internal/config"
	"backend/internal/database"
	"backend/migrations"
)

// missingDatabaseHelp explains how to provide the disposable test database (testing.md).
const missingDatabaseHelp = `integration tests need the disposable PostgreSQL from docker-compose.test.yaml.
Start it and run the tests through the helper script, which passes the connection settings:
  scripts/test-backend.sh   (Windows: scripts/test-backend.ps1)
Configuration problem: %v`

const adminStatementTimeout = 30 * time.Second

// DatabaseConfig returns the connection settings of the disposable test server, read from the
// same environment variables the backend uses. It fails the test when they are missing: these
// tests must run against a real PostgreSQL and are never skipped silently.
func DatabaseConfig(t *testing.T) config.DatabaseConfig {
	t.Helper()
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		t.Fatalf(missingDatabaseHelp, err)
	}
	return cfg.Database
}

// NewDatabase creates an empty database used by this test only and drops it when the test ends.
// Each test gets its own database, so tests stay independent of each other and of the order in
// which packages run in parallel.
func NewDatabase(t *testing.T) config.DatabaseConfig {
	t.Helper()
	server := DatabaseConfig(t)
	name := "test_" + strings.ToLower(rand.Text())

	ctx, cancel := context.WithTimeout(context.Background(), adminStatementTimeout)
	defer cancel()
	admin, err := database.Connect(ctx, server)
	if err != nil {
		t.Fatalf("connect to test server: %v", err)
	}
	defer admin.Close()
	// The name is generated above; Sanitize quotes it anyway so it can never alter the statement.
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatalf("create test database: %v", err)
	}

	t.Cleanup(func() { dropDatabase(t, server, name) })
	isolated := server
	isolated.Name = name
	return isolated
}

// NewMigratedPool creates a fresh database, applies all migrations and returns a pool for it.
// The pool is closed before the database is dropped.
func NewMigratedPool(t *testing.T) (*pgxpool.Pool, config.DatabaseConfig) {
	t.Helper()
	cfg := NewDatabase(t)
	ctx := context.Background()
	if _, err := database.Migrate(ctx, cfg, migrations.Files); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	pool, err := database.Connect(ctx, cfg)
	if err != nil {
		t.Fatalf("connect to test database: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool, cfg
}

func dropDatabase(t *testing.T, server config.DatabaseConfig, name string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), adminStatementTimeout)
	defer cancel()
	admin, err := database.Connect(ctx, server)
	if err != nil {
		t.Errorf("connect to test server for cleanup: %v", err)
		return
	}
	defer admin.Close()
	if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)"); err != nil {
		t.Errorf("drop test database: %v", err)
	}
}
