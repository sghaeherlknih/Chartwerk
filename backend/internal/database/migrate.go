package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"

	"github.com/golang-migrate/migrate/v4"
	migratepgx "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/stdlib"

	"backend/internal/config"
)

const (
	migrationSourceName   = "iofs"
	migrationDatabaseName = "pgx5"
	migrationRootDir      = "."
)

// Migrate applies every pending migration from source and returns the resulting schema version.
//
// It runs before the server listens (database-migrations.md). Any failure is returned, including
// a database whose version has no matching file in source, so the caller can exit instead of
// serving a half-migrated or unknown schema. Each statement is bounded by cfg.MigrationTimeout.
func Migrate(ctx context.Context, cfg config.DatabaseConfig, source fs.FS) (version uint, err error) {
	poolConfig, err := newPoolConfig(cfg)
	if err != nil {
		return 0, err
	}
	connConfig := poolConfig.ConnConfig.Copy()
	// Schema changes may legitimately take longer than a request, but still must not hang forever.
	connConfig.RuntimeParams[paramStatementTimeout] = milliseconds(cfg.MigrationTimeout.Milliseconds())
	db := stdlib.OpenDB(*connConfig)

	migrator, err := newMigrator(ctx, cfg, db, source)
	if err != nil {
		return 0, errors.Join(err, db.Close())
	}
	// Closing the migrator releases its dedicated connection and closes db as well.
	defer func() {
		sourceErr, databaseErr := migrator.Close()
		err = errors.Join(err, sourceErr, databaseErr)
	}()
	return applyPending(migrator)
}

// newMigrator checks that the database answers and binds the migration files to it.
func newMigrator(ctx context.Context, cfg config.DatabaseConfig, db *sql.DB, source fs.FS) (*migrate.Migrate, error) {
	pingCtx, cancel := context.WithTimeout(ctx, cfg.ConnectTimeout)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		return nil, fmt.Errorf("reach database for migration: %w", err)
	}

	sourceDriver, err := iofs.New(source, migrationRootDir)
	if err != nil {
		return nil, fmt.Errorf("read migration files: %w", err)
	}
	databaseDriver, err := migratepgx.WithInstance(db, &migratepgx.Config{})
	if err != nil {
		return nil, fmt.Errorf("prepare migration driver: %w", err)
	}
	migrator, err := migrate.NewWithInstance(migrationSourceName, sourceDriver, migrationDatabaseName, databaseDriver)
	if err != nil {
		return nil, fmt.Errorf("create migrator: %w", err)
	}
	return migrator, nil
}

// applyPending runs the outstanding migrations and reports the version the schema ends up at.
func applyPending(migrator *migrate.Migrate) (uint, error) {
	if err := migrator.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return 0, fmt.Errorf("apply migrations: %w", err)
	}
	version, dirty, err := migrator.Version()
	if err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	if dirty {
		return 0, fmt.Errorf("schema version %d is marked dirty and needs manual repair", version)
	}
	return version, nil
}
