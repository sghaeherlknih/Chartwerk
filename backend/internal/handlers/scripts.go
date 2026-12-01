package handlers

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"backend/internal/apierror"
	"backend/internal/logging"
	"backend/internal/security"
	"backend/internal/store"
)

// URLParamScriptID is the chi route parameter holding a script id.
const URLParamScriptID = "scriptID"

// Script limits; the frontend checks the language itself, the backend only stores the text.
const (
	MaxScriptsPerUser   = 50
	maxScriptNameLength = 60
	maxScriptSource     = 20_000
)

// ScriptsHandler stores the signed-in user's ChartScripts under /api/v1/scripts. The backend
// never executes them. Every query is scoped to the user from the session.
type ScriptsHandler struct {
	store  *store.Store
	logger *logging.Logger
}

// NewScriptsHandler returns the scripts handler.
func NewScriptsHandler(st *store.Store, logger *logging.Logger) *ScriptsHandler {
	return &ScriptsHandler{store: st, logger: logger}
}

type scriptJSON struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Source    string    `json:"source"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type scriptBody struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

func toScriptJSON(row store.ScriptRow) scriptJSON {
	return scriptJSON{ID: row.ID, Name: row.Name, Source: row.Source, UpdatedAt: row.UpdatedAt}
}

// List returns the user's scripts.
func (h *ScriptsHandler) List(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	rows, err := h.store.Queries().ListScripts(r.Context(), principal.UserID)
	if err != nil {
		h.internalError(w, r, "list scripts", err)
		return
	}
	items := make([]scriptJSON, 0, len(rows))
	for _, row := range rows {
		items = append(items, toScriptJSON(row))
	}
	writeJSON(w, r, h.logger, http.StatusOK, map[string]any{"items": items})
}

// Create stores a new script.
func (h *ScriptsHandler) Create(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	body, ok := h.body(w, r)
	if !ok {
		return
	}
	count, err := h.store.Queries().CountScripts(r.Context(), principal.UserID)
	if err != nil {
		h.internalError(w, r, "count scripts", err)
		return
	}
	if count >= MaxScriptsPerUser {
		reject(w, r, h.logger, http.StatusConflict, apierror.CodeScriptLimit, "The maximum number of scripts is reached.")
		return
	}
	row, err := h.store.Queries().CreateScript(r.Context(), principal.UserID, body.Name, body.Source)
	if err != nil {
		h.internalError(w, r, "create script", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusCreated, toScriptJSON(row))
}

// Update replaces name and source of a script.
func (h *ScriptsHandler) Update(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	id := strings.ToLower(chi.URLParam(r, URLParamScriptID))
	if !uuidPattern.MatchString(id) {
		h.notFound(w, r)
		return
	}
	body, ok := h.body(w, r)
	if !ok {
		return
	}
	row, err := h.store.Queries().UpdateScript(r.Context(), principal.UserID, id, body.Name, body.Source)
	if errors.Is(err, store.ErrNotFound) {
		h.notFound(w, r)
		return
	}
	if err != nil {
		h.internalError(w, r, "update script", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, toScriptJSON(row))
}

// Delete removes a script.
func (h *ScriptsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	id := strings.ToLower(chi.URLParam(r, URLParamScriptID))
	if !uuidPattern.MatchString(id) {
		h.notFound(w, r)
		return
	}
	err := h.store.Queries().DeleteScript(r.Context(), principal.UserID, id)
	if errors.Is(err, store.ErrNotFound) {
		h.notFound(w, r)
		return
	}
	if err != nil {
		h.internalError(w, r, "delete script", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// body reads and checks name and source: a trimmed name of 1 to 60 characters without control
// characters, and source text of at most 20,000 characters (line breaks and tabs allowed).
func (h *ScriptsHandler) body(w http.ResponseWriter, r *http.Request) (scriptBody, bool) {
	var body scriptBody
	if !decodeJSON(w, r, h.logger, &body) {
		return scriptBody{}, false
	}
	body.Name = strings.TrimSpace(body.Name)
	var issues []apierror.FieldIssue
	switch {
	case body.Name == "":
		issues = append(issues, apierror.FieldIssue{Field: "name", Code: security.IssueRequired})
	case strings.ContainsFunc(body.Name, unicode.IsControl):
		issues = append(issues, apierror.FieldIssue{Field: "name", Code: security.IssueInvalidValue})
	case utf8.RuneCountInString(body.Name) > maxScriptNameLength:
		issues = append(issues, apierror.FieldIssue{Field: "name", Code: security.IssueTooLong})
	}
	invalidSource := strings.ContainsFunc(body.Source, func(char rune) bool { return unicode.IsControl(char) && char != '\n' && char != '\r' && char != '\t' })
	switch {
	case !utf8.ValidString(body.Source) || invalidSource:
		issues = append(issues, apierror.FieldIssue{Field: "source", Code: security.IssueInvalidValue})
	case utf8.RuneCountInString(body.Source) > maxScriptSource:
		issues = append(issues, apierror.FieldIssue{Field: "source", Code: security.IssueTooLong})
	}
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return scriptBody{}, false
	}
	return body, true
}

func (h *ScriptsHandler) principal(w http.ResponseWriter, r *http.Request) (security.Principal, bool) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
	}
	return principal, ok
}

func (h *ScriptsHandler) notFound(w http.ResponseWriter, r *http.Request) {
	reject(w, r, h.logger, http.StatusNotFound, apierror.CodeScriptNotFound, "The script does not exist.")
}

func (h *ScriptsHandler) internalError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	logInternalError(h.logger, r, operation, err)
	apierror.Internal(w, r)
}
