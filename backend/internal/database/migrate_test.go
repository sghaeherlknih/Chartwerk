package database_test

import (
	"context"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/database"
	"backend/internal/testsupport"
	"backend/migrations"
)

func TestMigrateCreatesTheSchemaAndIsRepeatable(t *testing.T) {
	cfg := testsupport.NewDatabase(t)
	ctx := context.Background()

	firstVersion, err := database.Migrate(ctx, cfg, migrations.Files)
	require.NoError(t, err)
	secondVersion, err := database.Migrate(ctx, cfg, migrations.Files)
	require.NoError(t, err, "running the migrations again must be a no-op")

	assert.Equal(t, firstVersion, secondVersion)
	assert.NotZero(t, firstVersion)

	pool, err := database.Connect(ctx, cfg)
	require.NoError(t, err)
	defer pool.Close()
	for _, table := range []string{"public.users", "public.sessions"} {
		var exists bool
		require.NoError(t, pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists))
		assert.True(t, exists, table)
	}
}

func TestMigrateRefusesADatabaseVersionWithoutMatchingFile(t *testing.T) {
	cfg := testsupport.NewDatabase(t)
	ctx := context.Background()
	_, err := database.Migrate(ctx, cfg, migrations.Files)
	require.NoError(t, err)

	// A source that lacks the file for the version already applied simulates a rollback that
	// deleted a migration: the backend must refuse to start (deployment.md, Rollback).
	unrelatedSource := fstest.MapFS{
		"19990101000000_unrelated.up.sql": &fstest.MapFile{Data: []byte("SELECT 1;")},
	}

	_, err = database.Migrate(ctx, cfg, unrelatedSource)

	require.Error(t, err)
}

func TestMigrateFailsOnAnEmptySource(t *testing.T) {
	cfg := testsupport.NewDatabase(t)

	_, err := database.Migrate(context.Background(), cfg, fstest.MapFS{})

	require.Error(t, err)
}
