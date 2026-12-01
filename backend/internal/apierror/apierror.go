// Package apierror defines the single error envelope every backend route returns.
//
// The backend is not localised (i18n.md): it sends a stable machine-readable code plus an English
// developer message, and the frontend maps the code to a translated text. Messages must never
// contain internal details such as stack traces, SQL or upstream error texts (security.md).
package apierror

import (
	"net/http"

	"backend/internal/logging"
	"backend/internal/respond"
)

// Stable error codes. A published code is part of the API contract and is never renamed.
const (
	CodeInternal           = "internal.error"
	CodeServiceUnavailable = "service.unavailable"
	CodeNotFound           = "request.not_found"
	CodeMethodNotAllowed   = "request.method_not_allowed"
	CodeBodyTooLarge       = "request.body_too_large"
	CodeInvalidBody        = "request.invalid_body"
	CodeValidationFailed   = "request.validation_failed"
)

// Envelope is the JSON body of every error response.
type Envelope struct {
	Error Detail `json:"error"`
}

// Detail describes one error. RequestID lets a user quote the failing request to an operator.
type Detail struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"requestId,omitempty"`
}

// Write sends an error response with the given status, code and developer message.
// The request's correlation ID is added automatically.
func Write(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	envelope := Envelope{Error: Detail{
		Code:      code,
		Message:   message,
		RequestID: logging.RequestIDFromContext(r.Context()),
	}}
	// Envelope holds only strings, so encoding cannot fail; a write error means the client is
	// gone and there is nobody left to tell.
	_ = respond.JSON(w, status, envelope)
}

// Internal sends the generic 500 response. Callers log the real cause themselves; it is never
// part of the response.
func Internal(w http.ResponseWriter, r *http.Request) {
	Write(w, r, http.StatusInternalServerError, CodeInternal, "An internal error occurred.")
}
