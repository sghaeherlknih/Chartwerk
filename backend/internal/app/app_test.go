package app_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/app"
	"backend/internal/config"
	"backend/internal/logging"
	"backend/internal/testsupport"
)

// loadTestConfig returns a full configuration pointing at a fresh, empty test database.
func loadTestConfig(t *testing.T) config.Config {
	t.Helper()
	database := testsupport.NewDatabase(t)
	cfg, err := config.Load(os.Getenv)
	require.NoError(t, err)
	cfg.Database = database
	return cfg
}

func get(t *testing.T, handler http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	return recorder
}

func TestNewServesProbesAgainstARealDatabase(t *testing.T) {
	var logs bytes.Buffer
	application, err := app.New(context.Background(), loadTestConfig(t), logging.New(&logs, slog.LevelInfo))
	require.NoError(t, err)
	defer application.Close()

	assert.Equal(t, http.StatusOK, get(t, application.Handler(), "/healthz").Code)
	assert.Equal(t, http.StatusOK, get(t, application.Handler(), "/readyz").Code)
	assert.Contains(t, logs.String(), "database.migrated")
}

func TestNewWarnsWhenNobodyCanSignIn(t *testing.T) {
	var logs bytes.Buffer
	cfg := loadTestConfig(t)
	cfg.Auth.SetupCode = ""

	application, err := app.New(context.Background(), cfg, logging.New(&logs, slog.LevelInfo))
	require.NoError(t, err)
	defer application.Close()

	assert.Contains(t, logs.String(), "auth.setup_unavailable")
}

func TestReadinessFailsOnceTheDatabaseIsGoneWhileLivenessStaysUp(t *testing.T) {
	var logs bytes.Buffer
	application, err := app.New(context.Background(), loadTestConfig(t), logging.New(&logs, slog.LevelInfo))
	require.NoError(t, err)

	application.Close() // simulates losing the database after start-up

	assert.Equal(t, http.StatusServiceUnavailable, get(t, application.Handler(), "/readyz").Code)
	assert.Equal(t, http.StatusOK, get(t, application.Handler(), "/healthz").Code,
		"liveness must not depend on the database")
}

func TestNewFailsInsteadOfServingWithoutADatabase(t *testing.T) {
	cfg := loadTestConfig(t)
	cfg.Database.Port = 1 // nothing listens on this port

	application, err := app.New(context.Background(), cfg, logging.New(&bytes.Buffer{}, slog.LevelInfo))

	require.Error(t, err)
	assert.Nil(t, application)
}
