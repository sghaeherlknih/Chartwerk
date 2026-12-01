// Package respond writes JSON HTTP responses in one consistent way.
package respond

import (
	"encoding/json"
	"fmt"
	"net/http"
)

const (
	headerContentType   = "Content-Type"
	headerNoSniff       = "X-Content-Type-Options"
	contentTypeJSON     = "application/json; charset=utf-8"
	contentTypeNoSniff  = "nosniff"
	headerCacheControl  = "Cache-Control"
	cacheControlNoStore = "no-store"
)

// JSON encodes payload and writes it with the given status code.
//
// The payload is encoded before any header is sent, so an encoding failure never produces a
// half-written response; in that case nothing is written and the error is returned.
// payload is `any` because every handler returns its own response type.
func JSON(w http.ResponseWriter, status int, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode response body: %w", err)
	}
	header := w.Header()
	header.Set(headerContentType, contentTypeJSON)
	// Stops browsers from interpreting an API response as HTML or script (content sniffing).
	header.Set(headerNoSniff, contentTypeNoSniff)
	// API responses carry per-user data and must not be stored by shared caches.
	header.Set(headerCacheControl, cacheControlNoStore)
	w.WriteHeader(status)
	if _, err := w.Write(body); err != nil {
		return fmt.Errorf("write response body: %w", err)
	}
	return nil
}
