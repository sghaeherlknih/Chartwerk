package middleware

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"

	"backend/internal/apierror"
	"backend/internal/logging"
)

const eventHTTPPanic = "http.panic"

// Recover turns a panic in a handler into a logged error and a generic 500 response, so one
// faulty request cannot take the whole process down.
//
// The panic value and stack trace go to the log only; the client receives the generic error
// envelope (security.md: no internal details in user-facing responses).
func Recover(logger *logging.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				recovered := recover()
				if recovered == nil {
					return
				}
				// http.ErrAbortHandler is the documented way to abort a response; net/http
				// must see it to close the connection without logging a stack trace.
				if recovered == http.ErrAbortHandler {
					panic(recovered)
				}
				logger.Error(r.Context(), eventHTTPPanic, "handler panicked",
					slog.String("panic", fmt.Sprint(recovered)),
					slog.String("stack", string(debug.Stack())),
				)
				if !headerWritten(w) {
					apierror.Internal(w, r)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}
