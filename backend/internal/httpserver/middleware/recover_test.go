package middleware_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/httpserver/middleware"
	"backend/internal/logging"
)

func TestRecoverReturnsGenericErrorAndLogsThePanic(t *testing.T) {
	var buffer bytes.Buffer
	handler := middleware.Recover(logging.New(&buffer, slog.LevelInfo))(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic("synthetic internal detail")
		}),
	)
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))

	assert.Equal(t, http.StatusInternalServerError, recorder.Code)
	assert.JSONEq(t,
		`{"error":{"code":"internal.error","message":"An internal error occurred."}}`,
		recorder.Body.String(),
	)
	assert.NotContains(t, recorder.Body.String(), "synthetic internal detail",
		"panic details must stay out of the response")

	events := loggedEvents(t, &buffer)
	require.Len(t, events, 1)
	assert.Equal(t, "http.panic", events[0]["event"])
	assert.Equal(t, "ERROR", events[0]["severity"])
	assert.Equal(t, "synthetic internal detail", events[0]["panic"])
	assert.NotEmpty(t, events[0]["stack"])
}

func TestRecoverPassesThroughWhenNothingPanics(t *testing.T) {
	var buffer bytes.Buffer
	handler := middleware.Recover(logging.New(&buffer, slog.LevelInfo))(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}),
	)
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))

	assert.Equal(t, http.StatusNoContent, recorder.Code)
	assert.Empty(t, buffer.String())
}

func TestRecoverLetsAbortHandlerThrough(t *testing.T) {
	var buffer bytes.Buffer
	handler := middleware.Recover(logging.New(&buffer, slog.LevelInfo))(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic(http.ErrAbortHandler)
		}),
	)

	assert.PanicsWithValue(t, http.ErrAbortHandler, func() {
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	})
	assert.Empty(t, buffer.String())
}
