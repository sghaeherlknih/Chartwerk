package health_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"backend/internal/health"
	"backend/internal/logging"
)

// pingerFunc adapts a function to health.Pinger so each test can script the dependency.
type pingerFunc func(ctx context.Context) error

func (f pingerFunc) Ping(ctx context.Context) error { return f(ctx) }

func serve(handler http.Handler) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	return recorder
}

func TestLivenessAlwaysReportsOK(t *testing.T) {
	recorder := serve(health.Liveness())

	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.JSONEq(t, `{"status":"ok"}`, recorder.Body.String())
}

func TestReadinessReportsOKWhenDependencyAnswers(t *testing.T) {
	var buffer bytes.Buffer
	reachable := pingerFunc(func(context.Context) error { return nil })

	recorder := serve(health.Readiness(reachable, time.Second, logging.New(&buffer, slog.LevelInfo)))

	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.JSONEq(t, `{"status":"ok"}`, recorder.Body.String())
	assert.Empty(t, buffer.String())
}

func TestReadinessReports503WithoutLeakingTheCause(t *testing.T) {
	var buffer bytes.Buffer
	unreachable := pingerFunc(func(context.Context) error {
		return errors.New("dial tcp 10.0.0.5:5432: connection refused")
	})

	recorder := serve(health.Readiness(unreachable, time.Second, logging.New(&buffer, slog.LevelInfo)))

	assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
	assert.JSONEq(t,
		`{"error":{"code":"service.unavailable","message":"The service is not ready."}}`,
		recorder.Body.String(),
	)
	assert.NotContains(t, recorder.Body.String(), "10.0.0.5", "internal addresses must not leak")
	assert.Contains(t, buffer.String(), "health.readiness_failed", "the cause must be logged")
}

func TestReadinessGivesUpAfterTheTimeout(t *testing.T) {
	var buffer bytes.Buffer
	hanging := pingerFunc(func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	})
	startedAt := time.Now()

	recorder := serve(health.Readiness(hanging, 20*time.Millisecond, logging.New(&buffer, slog.LevelInfo)))

	assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
	assert.Less(t, time.Since(startedAt), 2*time.Second, "a hanging dependency must not block the probe")
}
