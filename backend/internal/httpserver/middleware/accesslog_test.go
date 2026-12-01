package middleware_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/httpserver/middleware"
	"backend/internal/logging"
)

// loggedEvents decodes every JSON line the logger wrote.
func loggedEvents(t *testing.T, buffer *bytes.Buffer) []map[string]any {
	t.Helper()
	var events []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buffer.String()), "\n") {
		if line == "" {
			continue
		}
		var event map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &event))
		events = append(events, event)
	}
	return events
}

// newLoggedRouter builds a router with RequestID and AccessLog in front of two sample routes.
func newLoggedRouter(buffer *bytes.Buffer, level slog.Level) chi.Router {
	router := chi.NewRouter()
	router.Use(middleware.RequestID)
	router.Use(middleware.AccessLog(logging.New(buffer, level), "/healthz"))
	router.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	router.Get("/items/{id}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})
	return router
}

func TestAccessLogRecordsRoutePatternStatusAndRequestID(t *testing.T) {
	var buffer bytes.Buffer
	router := newLoggedRouter(&buffer, slog.LevelInfo)

	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/items/42", nil))

	events := loggedEvents(t, &buffer)
	require.Len(t, events, 1)
	assert.Equal(t, "http.request", events[0]["event"])
	assert.Equal(t, "GET", events[0]["method"])
	assert.Equal(t, "/items/{id}", events[0]["route"])
	assert.EqualValues(t, http.StatusTeapot, events[0]["status"])
	assert.NotEmpty(t, events[0]["request_id"])
}

func TestAccessLogNeverLogsQueryStringOrPathParameters(t *testing.T) {
	var buffer bytes.Buffer
	router := newLoggedRouter(&buffer, slog.LevelDebug)
	request := httptest.NewRequest(http.MethodGet, "/items/private-value?token=synthetic-secret", nil)

	router.ServeHTTP(httptest.NewRecorder(), request)

	assert.NotContains(t, buffer.String(), "synthetic-secret")
	assert.NotContains(t, buffer.String(), "private-value")
}

func TestAccessLogNeverLogsClientAddress(t *testing.T) {
	var buffer bytes.Buffer
	router := newLoggedRouter(&buffer, slog.LevelDebug)
	request := httptest.NewRequest(http.MethodGet, "/items/1", nil)
	request.RemoteAddr = "203.0.113.77:51234"

	router.ServeHTTP(httptest.NewRecorder(), request)

	assert.NotContains(t, buffer.String(), "203.0.113.77")
}

func TestAccessLogKeepsSuccessfulProbesOutOfInfoLogs(t *testing.T) {
	var buffer bytes.Buffer
	router := newLoggedRouter(&buffer, slog.LevelInfo)

	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz", nil))

	assert.Empty(t, loggedEvents(t, &buffer))
}

func TestAccessLogMarksUnknownRoutesAsUnmatched(t *testing.T) {
	var buffer bytes.Buffer
	router := newLoggedRouter(&buffer, slog.LevelInfo)

	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/nowhere", nil))

	events := loggedEvents(t, &buffer)
	require.Len(t, events, 1)
	assert.Equal(t, "unmatched", events[0]["route"])
	assert.EqualValues(t, http.StatusNotFound, events[0]["status"])
}
