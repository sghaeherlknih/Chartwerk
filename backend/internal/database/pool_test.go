package database_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/config"
	"backend/internal/database"
	"backend/internal/testsupport"
)

// wrongPassword is a synthetic value used to prove that connection errors never echo the password.
const wrongPassword = "synthetic-wrong-password-for-tests"

func TestConnectAppliesTheStatementTimeout(t *testing.T) {
	cfg := testsupport.DatabaseConfig(t)
	cfg.StatementTimeout = 1500 * time.Millisecond

	pool, err := database.Connect(context.Background(), cfg)
	require.NoError(t, err)
	defer pool.Close()

	var statementTimeout string
	require.NoError(t, pool.QueryRow(context.Background(), "SHOW statement_timeout").Scan(&statementTimeout))
	assert.Equal(t, "1500ms", statementTimeout)
}

func TestConnectAbortsStatementsThatRunTooLong(t *testing.T) {
	cfg := testsupport.DatabaseConfig(t)
	cfg.StatementTimeout = 100 * time.Millisecond

	pool, err := database.Connect(context.Background(), cfg)
	require.NoError(t, err)
	defer pool.Close()

	_, err = pool.Exec(context.Background(), "SELECT pg_sleep(2)")

	require.Error(t, err)
	assert.ErrorContains(t, err, "statement timeout")
}

func TestConnectRejectsWrongCredentialsWithoutLeakingThePassword(t *testing.T) {
	cfg := testsupport.DatabaseConfig(t)
	cfg.Password = wrongPassword

	pool, err := database.Connect(context.Background(), cfg)

	require.Error(t, err)
	assert.Nil(t, pool)
	assert.NotContains(t, err.Error(), wrongPassword)
}

func TestConnectFailsFastWhenTheDatabaseIsUnreachable(t *testing.T) {
	cfg := config.DatabaseConfig{
		Host:             "127.0.0.1",
		Port:             1, // nothing listens on this port
		Name:             "unreachable",
		User:             "nobody",
		Password:         wrongPassword,
		SSLMode:          config.SSLModeDisable,
		MaxConns:         1,
		ConnectTimeout:   time.Second,
		StatementTimeout: time.Second,
	}
	startedAt := time.Now()

	pool, err := database.Connect(context.Background(), cfg)

	require.Error(t, err)
	assert.Nil(t, pool)
	assert.Less(t, time.Since(startedAt), 10*time.Second, "an unreachable database must not block start-up")
}
