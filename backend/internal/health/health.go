// Package health serves the unauthenticated operational endpoints /healthz and /readyz.
//
// Both endpoints are public by design (deployment.md) and therefore return no sensitive data:
// only a fixed status word, never versions, hostnames or error texts.
package health

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"backend/internal/apierror"
	"backend/internal/logging"
	"backend/internal/respond"
)

const (
	eventReadinessFailed = "health.readiness_failed"
	statusOK             = "ok"
)

// Pinger is implemented by a dependency whose reachability decides readiness (the database pool).
type Pinger interface {
	Ping(ctx context.Context) error
}

// statusBody is the response of both endpoints when everything is fine.
type statusBody struct {
	Status string `json:"status"`
}

// Liveness reports that the process is up and able to serve HTTP. It checks no dependency, so a
// database outage does not make the platform restart a healthy container.
func Liveness() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		// The body is a fixed struct; a write error only means the prober hung up.
		_ = respond.JSON(w, http.StatusOK, statusBody{Status: statusOK})
	}
}

// Readiness reports whether the dependency behind pinger is reachable within timeout.
// On failure it logs the cause and answers 503 with the generic error envelope.
func Readiness(pinger Pinger, timeout time.Duration, logger *logging.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()

		if err := pinger.Ping(ctx); err != nil {
			logger.Warn(r.Context(), eventReadinessFailed, "dependency is not reachable",
				slog.String("error", err.Error()))
			apierror.Write(w, r, http.StatusServiceUnavailable,
				apierror.CodeServiceUnavailable, "The service is not ready.")
			return
		}
		_ = respond.JSON(w, http.StatusOK, statusBody{Status: statusOK})
	}
}
