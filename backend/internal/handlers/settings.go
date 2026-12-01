package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"

	"backend/internal/apierror"
	"backend/internal/logging"
	"backend/internal/security"
	"backend/internal/store"
)

const (
	chartSettingsName = "chart"
	// maxSettingsBytes bounds a settings document; the chart settings of four panes with many
	// indicators stay below (the database allows 64 KiB).
	maxSettingsBytes = 60 * 1024
	fieldData        = "data"
)

// SettingsHandler stores per-user settings documents under /api/v1/settings. The document is
// opaque to the backend apart from being a bounded JSON object; the frontend checks its content
// on every read.
type SettingsHandler struct {
	store  *store.Store
	logger *logging.Logger
}

// NewSettingsHandler returns the settings handler.
func NewSettingsHandler(st *store.Store, logger *logging.Logger) *SettingsHandler {
	return &SettingsHandler{store: st, logger: logger}
}

type settingsBody struct {
	Data json.RawMessage `json:"data"`
}

// GetChart returns the saved chart settings ({"data": null} before the first save).
func (h *SettingsHandler) GetChart(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
		return
	}
	row, err := h.store.Queries().GetSettings(r.Context(), principal.UserID, chartSettingsName)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, r, h.logger, http.StatusOK, map[string]any{"data": nil, "updatedAt": nil})
		return
	}
	if err != nil {
		logInternalError(h.logger, r, "get chart settings", err)
		apierror.Internal(w, r)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, map[string]any{"data": row.Data, "updatedAt": row.UpdatedAt})
}

// PutChart saves the chart settings (the last save wins).
func (h *SettingsHandler) PutChart(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
		return
	}
	var body settingsBody
	if !decodeJSON(w, r, h.logger, &body) {
		return
	}
	data, ok := normalizeSettings(body.Data)
	if !ok {
		rejectFields(w, r, h.logger, []apierror.FieldIssue{{Field: fieldData, Code: security.IssueInvalidValue}})
		return
	}
	row, err := h.store.Queries().SaveSettings(r.Context(), principal.UserID, chartSettingsName, data)
	if err != nil {
		logInternalError(h.logger, r, "save chart settings", err)
		apierror.Internal(w, r)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, map[string]any{"data": row.Data, "updatedAt": row.UpdatedAt})
}

// normalizeSettings accepts a JSON object of bounded size and re-encodes it, so the stored
// document never contains duplicate keys or stray formatting from the client.
func normalizeSettings(raw json.RawMessage) (json.RawMessage, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' || len(trimmed) > maxSettingsBytes {
		return nil, false
	}
	var document map[string]any
	if err := json.Unmarshal(trimmed, &document); err != nil {
		return nil, false
	}
	encoded, err := json.Marshal(document)
	if err != nil || len(encoded) > maxSettingsBytes {
		return nil, false
	}
	return encoded, true
}
