package handlers

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"backend/internal/logging"
)

func TestInternalErrorsOfRequestsTheClientCanceledAreNoErrors(t *testing.T) {
	var logs bytes.Buffer
	logger := logging.New(&logs, slog.LevelDebug)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	canceled := httptest.NewRequest(http.MethodGet, "/api/v1/market/candles", nil).WithContext(ctx)
	failed := httptest.NewRequest(http.MethodGet, "/api/v1/market/candles", nil)

	logInternalError(logger, canceled, "load candles", errors.New("provider: context canceled"))
	assert.Contains(t, logs.String(), `"event":"request.client_canceled"`)
	assert.NotContains(t, logs.String(), `"severity":"ERROR"`)

	logInternalError(logger, failed, "load candles", errors.New("provider: status 502"))
	assert.Contains(t, logs.String(), `"event":"request.internal_error"`)
	assert.Contains(t, logs.String(), `"severity":"ERROR"`)
}
