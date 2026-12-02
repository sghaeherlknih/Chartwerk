package handlers

import (
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"backend/internal/accounts"
	"backend/internal/apierror"
	"backend/internal/logging"
	"backend/internal/security"
)

// Brute-force limits for the sign-in routes (security.md). Attempts count whether they succeed
// or not; a successful sign-in resets the account's counter.
const (
	authWindow              = 15 * time.Minute
	loginAttemptsPerIP      = 30
	loginAttemptsPerAccount = 10
	setupAttemptsPerIP      = 10
	passwordChangesPerUser  = 10
	rateLimiterMaxKeys      = 10_000

	eventRateLimited = "auth.rate_limited"
	headerRetryAfter = "Retry-After"
)

// AuthHandler serves the /auth/v1 routes (setup, sign-in, the passkey step, session, sign-out,
// password change) and the signed-in user's security overview under /api/v1/account.
type AuthHandler struct {
	accounts        *accounts.Service
	clientIP        *security.ClientIPResolver
	logger          *logging.Logger
	loginByIP       *security.RateLimiter
	loginByAccount  *security.RateLimiter
	setupByIP       *security.RateLimiter
	passwordsByUser *security.RateLimiter
	// secondStepByUser and secondStepByIP limit passkey and recovery-code attempts.
	secondStepByUser *security.RateLimiter
	secondStepByIP   *security.RateLimiter
}

// NewAuthHandler returns the handler with fresh rate limiters.
func NewAuthHandler(service *accounts.Service, clientIP *security.ClientIPResolver, logger *logging.Logger) *AuthHandler {
	return &AuthHandler{
		accounts:        service,
		clientIP:        clientIP,
		logger:          logger,
		loginByIP:       security.NewRateLimiter(loginAttemptsPerIP, authWindow, rateLimiterMaxKeys),
		loginByAccount:  security.NewRateLimiter(loginAttemptsPerAccount, authWindow, rateLimiterMaxKeys),
		setupByIP:       security.NewRateLimiter(setupAttemptsPerIP, authWindow, rateLimiterMaxKeys),
		passwordsByUser: security.NewRateLimiter(passwordChangesPerUser, authWindow, rateLimiterMaxKeys),

		secondStepByUser: security.NewRateLimiter(secondStepAttemptsPerUser, authWindow, rateLimiterMaxKeys),
		secondStepByIP:   security.NewRateLimiter(secondStepAttemptsPerIP, authWindow, rateLimiterMaxKeys),
	}
}

type setupStatusResponse struct {
	SetupRequired bool `json:"setupRequired"`
	SetupEnabled  bool `json:"setupEnabled"`
}

type setupRequest struct {
	Code     string `json:"code"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type changePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

type sessionResponse struct {
	User      sessionUser `json:"user"`
	CSRFToken string      `json:"csrfToken"`
	// SecondFactor tells the frontend what the sign-in still needs: "enroll" (set up the first
	// passkey), "verify" (confirm with a passkey or a recovery code) or "complete".
	SecondFactor string `json:"secondFactor"`
}

// Values of sessionResponse.SecondFactor.
const (
	secondFactorEnroll   = "enroll"
	secondFactorVerify   = "verify"
	secondFactorComplete = "complete"
)

type sessionUser struct {
	ID                 string `json:"id"`
	Username           string `json:"username"`
	Role               string `json:"role"`
	MustChangePassword bool   `json:"mustChangePassword"`
}

// SetupStatus answers whether the one-time administrator setup is needed. Public.
func (h *AuthHandler) SetupStatus(w http.ResponseWriter, r *http.Request) {
	status, err := h.accounts.SetupStatus(r.Context())
	if err != nil {
		h.internalError(w, r, "setup status", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, setupStatusResponse{SetupRequired: status.Required, SetupEnabled: status.Enabled})
}

// Setup creates the first administrator and signs them in. Public, rate-limited per client IP.
func (h *AuthHandler) Setup(w http.ResponseWriter, r *http.Request) {
	var input setupRequest
	if !decodeJSON(w, r, h.logger, &input) {
		return
	}
	username := security.NormalizeUsername(input.Username)
	issues := append(security.ValidateUsername(username), security.ValidateNewPassword(security.FieldPassword, input.Password)...)
	if input.Code == "" || len(input.Code) > security.SetupCodeMaxBytes {
		issues = append(issues, apierror.FieldIssue{Field: security.FieldSetupCode, Code: security.IssueInvalidValue})
	}
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	if !h.allow(w, r, h.setupByIP, "ip", h.clientIP.ClientIP(r)) {
		return
	}

	issued, err := h.accounts.Setup(r.Context(), input.Code, username, input.Password, accounts.DescribeDevice(r.UserAgent()))
	if err != nil {
		h.writeAccountError(w, r, "setup", err)
		return
	}
	h.startSession(w, r, http.StatusCreated, issued)
}

// Login signs a user in. Public, rate-limited per client IP and per account.
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var input loginRequest
	if !decodeJSON(w, r, h.logger, &input) {
		return
	}
	username := security.NormalizeUsername(input.Username)
	issues := security.ValidatePasswordInput(security.FieldPassword, input.Password)
	if username == "" || len(username) > security.UsernameMaxLength {
		issues = append(issues, apierror.FieldIssue{Field: security.FieldUsername, Code: security.IssueInvalidValue})
	}
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	if !h.allow(w, r, h.loginByIP, "ip", h.clientIP.ClientIP(r)) ||
		!h.allow(w, r, h.loginByAccount, "account", username) {
		return
	}

	issued, err := h.accounts.Login(r.Context(), username, input.Password, accounts.DescribeDevice(r.UserAgent()))
	if err != nil {
		h.writeAccountError(w, r, "login", err)
		return
	}
	h.loginByAccount.Reset(username)
	// Signing in replaces any session the browser still holds (session rotation).
	if previous, ok := security.SessionTokenFromRequest(r); ok {
		if err := h.accounts.RevokeToken(r.Context(), previous); err != nil {
			h.logger.Warn(r.Context(), "auth.session_rotation_failed", "previous session could not be revoked",
				slog.String("error", err.Error()))
		}
	}
	h.startSession(w, r, http.StatusOK, issued)
}

// Session returns the signed-in user and the CSRF token for state-changing requests.
func (h *AuthHandler) Session(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, sessionBody(principal))
}

// Logout ends the current session and deletes the cookie.
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
		return
	}
	if err := h.accounts.Logout(r.Context(), principal); err != nil {
		h.internalError(w, r, "logout", err)
		return
	}
	security.ClearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// ChangePassword replaces the signed-in user's password and rotates the session.
func (h *AuthHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
		return
	}
	var input changePasswordRequest
	if !decodeJSON(w, r, h.logger, &input) {
		return
	}
	issues := append(security.ValidatePasswordInput(security.FieldCurrentPassword, input.CurrentPassword),
		security.ValidateNewPassword(security.FieldNewPassword, input.NewPassword)...)
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	if !h.allow(w, r, h.passwordsByUser, "account", principal.UserID) {
		return
	}

	issued, err := h.accounts.ChangePassword(r.Context(), principal, input.CurrentPassword, input.NewPassword,
		accounts.DescribeDevice(r.UserAgent()))
	if err != nil {
		h.writeAccountError(w, r, "change password", err)
		return
	}
	h.startSession(w, r, http.StatusOK, issued)
}

// startSession sets the cookie and answers with the session body.
func (h *AuthHandler) startSession(w http.ResponseWriter, r *http.Request, status int, issued accounts.IssuedSession) {
	security.SetSessionCookie(w, issued.Token, issued.ExpiresAt)
	writeJSON(w, r, h.logger, status, sessionBody(issued.Principal))
}

// allow applies limiter to key and writes a 429 response when the limit is exceeded.
// scope ("ip", "account") is logged; the key itself is not, because it is an address or a name.
func (h *AuthHandler) allow(w http.ResponseWriter, r *http.Request, limiter *security.RateLimiter, scope, key string) bool {
	allowed, retryAfter := limiter.Allow(key)
	if allowed {
		return true
	}
	h.logger.Warn(r.Context(), eventRateLimited, "sign-in attempts limited", slog.String("scope", scope))
	w.Header().Set(headerRetryAfter, strconv.Itoa(int(math.Ceil(retryAfter.Seconds()))))
	apierror.Write(w, r, http.StatusTooManyRequests, apierror.CodeRateLimited, "Too many attempts. Try again later.")
	return false
}

func (h *AuthHandler) writeAccountError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	if writeKnownAccountError(w, r, err) {
		return
	}
	h.internalError(w, r, operation, err)
}

func (h *AuthHandler) internalError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	logInternalError(h.logger, r, operation, err)
	apierror.Internal(w, r)
}

func sessionBody(principal security.Principal) sessionResponse {
	return sessionResponse{
		User: sessionUser{
			ID:                 principal.UserID,
			Username:           principal.Username,
			Role:               principal.Role,
			MustChangePassword: principal.MustChangePassword,
		},
		CSRFToken:    principal.CSRFToken,
		SecondFactor: secondFactorOf(principal),
	}
}

func secondFactorOf(principal security.Principal) string {
	switch {
	case principal.Verified:
		return secondFactorComplete
	case principal.HasPasskey:
		return secondFactorVerify
	default:
		return secondFactorEnroll
	}
}
