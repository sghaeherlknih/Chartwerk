package middleware

import "net/http"

// BodyLimit caps every request body at maxBytes. Reading past the limit fails with
// *http.MaxBytesError, which protects the server from memory exhaustion by oversized uploads.
func BodyLimit(maxBytes int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			next.ServeHTTP(w, r)
		})
	}
}
