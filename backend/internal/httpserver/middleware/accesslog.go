package middleware

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"backend/internal/logging"
)

const (
	eventHTTPRequest = "http.request"
	unmatchedRoute   = "unmatched"
)

// statusRecorder remembers the status code a handler wrote so it can be logged afterwards.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (r *statusRecorder) WriteHeader(status int) {
	if !r.wroteHeader {
		r.status = status
		r.wroteHeader = true
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(body []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	return r.ResponseWriter.Write(body)
}

// Unwrap lets http.ResponseController reach the underlying writer (flushing, write deadlines).
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// headerWritten reports whether a response has already been started on w.
func headerWritten(w http.ResponseWriter) bool {
	recorder, ok := w.(*statusRecorder)
	return ok && recorder.wroteHeader
}

// AccessLog logs one event per request: method, matched route pattern, status and duration.
//
// It logs the route pattern instead of the raw URL, so query strings, path parameters and
// client addresses never reach the logs (security.md). Successful requests to the probe routes
// are logged at debug level because the platform calls them every few seconds.
func AccessLog(logger *logging.Logger, probeRoutes ...string) func(http.Handler) http.Handler {
	probes := make(map[string]bool, len(probeRoutes))
	for _, route := range probeRoutes {
		probes[route] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			startedAt := time.Now()
			recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

			next.ServeHTTP(recorder, r)

			route := routePattern(r)
			attrs := []slog.Attr{
				slog.String("method", r.Method),
				slog.String("route", route),
				slog.Int("status", recorder.status),
				slog.Int64("duration_ms", time.Since(startedAt).Milliseconds()),
			}
			if probes[route] && recorder.status < http.StatusBadRequest {
				logger.Debug(r.Context(), eventHTTPRequest, "probe handled", attrs...)
				return
			}
			logger.Info(r.Context(), eventHTTPRequest, "request handled", attrs...)
		})
	}
}

// routePattern returns the chi pattern that matched the request, e.g. "/api/v1/alerts/{id}".
func routePattern(r *http.Request) string {
	routeContext := chi.RouteContext(r.Context())
	if routeContext == nil {
		return unmatchedRoute
	}
	if pattern := routeContext.RoutePattern(); pattern != "" {
		return pattern
	}
	return unmatchedRoute
}
