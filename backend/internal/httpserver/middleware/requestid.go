// Package middleware holds the HTTP middleware shared by every backend route.
package middleware

import (
	"crypto/rand"
	"net/http"
	"regexp"

	"backend/internal/logging"
)

// HeaderRequestID carries the correlation ID across the Next.js to Go hop and back to the client.
const HeaderRequestID = "X-Request-ID"

// inboundRequestIDPattern accepts only short, plain identifiers. Anything else is replaced, so a
// caller cannot inject line breaks or oversized values into the logs (log injection).
var inboundRequestIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

// RequestID makes sure every request has a correlation ID: it keeps a well-formed inbound
// X-Request-ID, generates one otherwise, stores it in the request context and echoes it in the
// response header.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := r.Header.Get(HeaderRequestID)
		if !inboundRequestIDPattern.MatchString(requestID) {
			requestID = rand.Text()
		}
		w.Header().Set(HeaderRequestID, requestID)
		ctx := logging.ContextWithRequestID(r.Context(), requestID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
