// Package handlers holds the HTTP handlers of the versioned API. Handlers decode and validate
// input, call the business layer and map its results to responses; they hold no business rules.
package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"

	"backend/internal/apierror"
	"backend/internal/logging"
	"backend/internal/respond"
)

const (
	contentTypeJSON       = "application/json"
	eventRequestRejected  = "request.rejected"
	eventValidationFailed = "request.validation_failed"
	eventResponseFailed   = "response.write_failed"
)

// decodeJSON reads exactly one JSON object from the request body into dst.
//
// It requires Content-Type application/json - a cross-site HTML form cannot send that, which adds
// a layer of CSRF protection - rejects unknown fields (no mass assignment), oversized bodies and
// trailing data. On failure it writes the error response, logs the rejection and returns false.
// dst is `any` because every route decodes its own input struct.
func decodeJSON(w http.ResponseWriter, r *http.Request, logger *logging.Logger, dst any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != contentTypeJSON {
		reject(w, r, logger, http.StatusUnsupportedMediaType, apierror.CodeUnsupportedMedia, "The request body must be JSON.")
		return false
	}

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		writeDecodeError(w, r, logger, err)
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		reject(w, r, logger, http.StatusBadRequest, apierror.CodeInvalidBody, "The request body must contain a single JSON object.")
		return false
	}
	return true
}

func writeDecodeError(w http.ResponseWriter, r *http.Request, logger *logging.Logger, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		reject(w, r, logger, http.StatusRequestEntityTooLarge, apierror.CodeBodyTooLarge, "The request body is too large.")
		return
	}
	reject(w, r, logger, http.StatusBadRequest, apierror.CodeInvalidBody, "The request body is not valid JSON for this route.")
}

// reject logs an input-validation failure (always logged, coding.md) and writes the error.
func reject(w http.ResponseWriter, r *http.Request, logger *logging.Logger, status int, code, message string) {
	logger.Info(r.Context(), eventRequestRejected, "request input rejected", slog.String("code", code))
	apierror.Write(w, r, status, code, message)
}

// rejectFields logs and answers a validation failure with per-field issues.
func rejectFields(w http.ResponseWriter, r *http.Request, logger *logging.Logger, issues []apierror.FieldIssue) {
	fields := make([]string, 0, len(issues))
	for _, issue := range issues {
		fields = append(fields, issue.Field+":"+issue.Code)
	}
	logger.Info(r.Context(), eventValidationFailed, "request fields rejected", slog.Any("fields", fields))
	apierror.WriteValidation(w, r, issues)
}

// writeJSON sends a success response and logs if writing fails (the client went away).
func writeJSON(w http.ResponseWriter, r *http.Request, logger *logging.Logger, status int, payload any) {
	if err := respond.JSON(w, status, payload); err != nil {
		logger.Warn(r.Context(), eventResponseFailed, "response could not be written", slog.String("error", err.Error()))
	}
}
