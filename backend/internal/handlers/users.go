package handlers

import (
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"backend/internal/accounts"
	"backend/internal/apierror"
	"backend/internal/logging"
	"backend/internal/security"
	"backend/internal/store"
)

// Pagination bounds for the user list (performance.md: never an unbounded result set).
const (
	defaultPageLimit = 50
	maxPageLimit     = 100
	maxPageOffset    = 100_000

	fieldLimit    = "limit"
	fieldOffset   = "offset"
	fieldDisabled = "disabled"

	// URLParamUserID is the chi route parameter holding the target user's id.
	URLParamUserID = "userID"
)

// uuidPattern accepts the canonical lowercase UUID form PostgreSQL returns. Validating ids before
// they reach SQL turns malformed input into a 404 instead of a database cast error.
var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// UsersHandler serves the administrator's user management under /api/v1/admin/users.
// Every route behind it requires an administrator session (enforced by the router).
type UsersHandler struct {
	accounts *accounts.Service
	logger   *logging.Logger
}

// NewUsersHandler returns the user management handler.
func NewUsersHandler(service *accounts.Service, logger *logging.Logger) *UsersHandler {
	return &UsersHandler{accounts: service, logger: logger}
}

type userResponse struct {
	ID                 string     `json:"id"`
	Username           string     `json:"username"`
	Role               string     `json:"role"`
	Disabled           bool       `json:"disabled"`
	MustChangePassword bool       `json:"mustChangePassword"`
	CreatedAt          time.Time  `json:"createdAt"`
	LastLoginAt        *time.Time `json:"lastLoginAt"`
	Passkeys           int        `json:"passkeys"`
}

type userPageResponse struct {
	Items  []userResponse `json:"items"`
	Total  int            `json:"total"`
	Limit  int            `json:"limit"`
	Offset int            `json:"offset"`
}

type createUserRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

type updateUserRequest struct {
	Role     *string `json:"role"`
	Disabled *bool   `json:"disabled"`
}

type resetPasswordRequest struct {
	Password string `json:"password"`
}

// List returns one page of accounts.
func (h *UsersHandler) List(w http.ResponseWriter, r *http.Request) {
	limit, limitIssues := queryInt(r, fieldLimit, defaultPageLimit, 1, maxPageLimit)
	offset, offsetIssues := queryInt(r, fieldOffset, 0, 0, maxPageOffset)
	if issues := append(limitIssues, offsetIssues...); len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	users, total, err := h.accounts.ListUsers(r.Context(), limit, offset)
	if err != nil {
		h.internalError(w, r, "list users", err)
		return
	}
	ids := make([]string, 0, len(users))
	for _, user := range users {
		ids = append(ids, user.ID)
	}
	passkeys, err := h.accounts.PasskeyCounts(r.Context(), ids)
	if err != nil {
		h.internalError(w, r, "count passkeys", err)
		return
	}
	items := make([]userResponse, 0, len(users))
	for _, user := range users {
		item := toUserResponse(user)
		item.Passkeys = passkeys[user.ID]
		items = append(items, item)
	}
	writeJSON(w, r, h.logger, http.StatusOK, userPageResponse{Items: items, Total: total, Limit: limit, Offset: offset})
}

// ResetPasskeys removes every passkey and recovery code of another account and ends its sessions.
func (h *UsersHandler) ResetPasskeys(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	id, ok := h.targetID(w, r)
	if !ok {
		return
	}
	if err := h.accounts.ResetPasskeys(r.Context(), actor, id); err != nil {
		h.writeError(w, r, "reset passkeys", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Create adds an account with a start password.
func (h *UsersHandler) Create(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	var input createUserRequest
	if !decodeJSON(w, r, h.logger, &input) {
		return
	}
	username := security.NormalizeUsername(input.Username)
	issues := append(security.ValidateUsername(username), security.ValidateNewPassword(security.FieldPassword, input.Password)...)
	issues = append(issues, validateRole(input.Role)...)
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	user, err := h.accounts.CreateUser(r.Context(), actor, username, input.Password, input.Role)
	if err != nil {
		h.writeError(w, r, "create user", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusCreated, toUserResponse(user))
}

// Update changes role and/or disabled state of an account.
func (h *UsersHandler) Update(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	id, ok := h.targetID(w, r)
	if !ok {
		return
	}
	var input updateUserRequest
	if !decodeJSON(w, r, h.logger, &input) {
		return
	}
	var issues []apierror.FieldIssue
	if input.Role == nil && input.Disabled == nil {
		issues = append(issues, apierror.FieldIssue{Field: fieldDisabled, Code: security.IssueRequired})
	}
	if input.Role != nil {
		issues = append(issues, validateRole(*input.Role)...)
	}
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	user, err := h.accounts.UpdateUser(r.Context(), actor, id, accounts.UserPatch{Role: input.Role, Disabled: input.Disabled})
	if err != nil {
		h.writeError(w, r, "update user", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, toUserResponse(user))
}

// ResetPassword sets a new start password for an account.
func (h *UsersHandler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	id, ok := h.targetID(w, r)
	if !ok {
		return
	}
	var input resetPasswordRequest
	if !decodeJSON(w, r, h.logger, &input) {
		return
	}
	if issues := security.ValidateNewPassword(security.FieldPassword, input.Password); len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	if err := h.accounts.ResetPassword(r.Context(), actor, id, input.Password); err != nil {
		h.writeError(w, r, "reset password", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Delete removes an account.
func (h *UsersHandler) Delete(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(w, r)
	if !ok {
		return
	}
	id, ok := h.targetID(w, r)
	if !ok {
		return
	}
	if err := h.accounts.DeleteUser(r.Context(), actor, id); err != nil {
		h.writeError(w, r, "delete user", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *UsersHandler) actor(w http.ResponseWriter, r *http.Request) (security.Principal, bool) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
	}
	return principal, ok
}

func (h *UsersHandler) targetID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := chi.URLParam(r, URLParamUserID)
	if !uuidPattern.MatchString(id) {
		reject(w, r, h.logger, http.StatusNotFound, apierror.CodeUserNotFound, "The user does not exist.")
		return "", false
	}
	return id, true
}

func (h *UsersHandler) writeError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	if writeKnownAccountError(w, r, err) {
		return
	}
	h.internalError(w, r, operation, err)
}

func (h *UsersHandler) internalError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	logInternalError(h.logger, r, operation, err)
	apierror.Internal(w, r)
}

func validateRole(role string) []apierror.FieldIssue {
	if role == security.RoleAdmin || role == security.RoleUser {
		return nil
	}
	return []apierror.FieldIssue{{Field: security.FieldRole, Code: security.IssueInvalidValue}}
}

// queryInt reads an optional integer query parameter within [minValue, maxValue].
func queryInt(r *http.Request, name string, fallback, minValue, maxValue int) (int, []apierror.FieldIssue) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < minValue || value > maxValue {
		return fallback, []apierror.FieldIssue{{Field: name, Code: security.IssueInvalidValue}}
	}
	return value, nil
}

func toUserResponse(user store.User) userResponse {
	return userResponse{
		ID:                 user.ID,
		Username:           user.Username,
		Role:               user.Role,
		Disabled:           user.DisabledAt != nil,
		MustChangePassword: user.MustChangePassword,
		CreatedAt:          user.CreatedAt,
		LastLoginAt:        user.LastLoginAt,
	}
}
