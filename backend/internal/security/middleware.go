package security

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"backend/internal/apierror"
	"backend/internal/logging"
)

// Roles a user can have. They match the database constraint users_role_valid.
const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

// Security event types, always logged (coding.md: security errors are always logged).
const (
	eventUnauthenticated = "auth.unauthenticated"
	eventCSRFRejected    = "auth.csrf_rejected"
	eventForbidden       = "auth.forbidden"
	eventPasswordPending = "auth.password_change_pending"
	eventSecondStep      = "auth.second_factor_pending"
	eventSessionLookup   = "auth.session_lookup_failed"
)

// eventClientCanceled marks a request the client gave up on (a closed tab, a reload).
const eventClientCanceled = "request.client_canceled"

// ErrSessionNotFound is returned by a SessionAuthenticator for unknown or expired sessions.
var ErrSessionNotFound = errors.New("session not found or expired")

// Principal is the authenticated user behind a request.
// Data classification: Username is PII and must not be logged; use UserID instead.
type Principal struct {
	UserID             string
	Username           string
	Role               string
	MustChangePassword bool
	// Verified reports whether the session passed the second sign-in step (passkey or recovery
	// code). A session with only the password proven reaches nothing but that step.
	Verified bool
	// HasPasskey reports whether the account has a passkey enrolled: the second step is then
	// "confirm with the passkey", otherwise "enroll the first passkey".
	HasPasskey bool
	SessionID  string
	CSRFToken  string
}

// IsAdmin reports whether the principal has the administrator role.
func (p Principal) IsAdmin() bool {
	return p.Role == RoleAdmin
}

// SessionAuthenticator resolves a session token to its principal. The accounts service implements
// it; the interface keeps this package free of database code.
type SessionAuthenticator interface {
	Authenticate(ctx context.Context, sessionToken string) (Principal, error)
}

type principalKey struct{}

// PrincipalFromContext returns the authenticated principal stored by RequireSession.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	principal, ok := ctx.Value(principalKey{}).(Principal)
	return principal, ok
}

// ContextWithPrincipal returns a copy of ctx carrying principal. Only RequireSession and tests
// should call it.
func ContextWithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, principal)
}

// RequireSession rejects requests without a valid session with 401 and stores the principal in
// the request context otherwise. It is the auth boundary for every non-public route.
func RequireSession(sessions SessionAuthenticator, logger *logging.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, ok := SessionTokenFromRequest(r)
			if !ok {
				rejectUnauthenticated(w, r, logger, "missing_or_malformed_cookie")
				return
			}
			principal, err := sessions.Authenticate(r.Context(), token)
			if errors.Is(err, ErrSessionNotFound) {
				ClearSessionCookie(w)
				rejectUnauthenticated(w, r, logger, "unknown_or_expired_session")
				return
			}
			if err != nil {
				// Still rejected. A lookup that failed because the client went away is no outage,
				// so it is logged at debug level like every other canceled request.
				if errors.Is(r.Context().Err(), context.Canceled) {
					logger.Debug(r.Context(), eventClientCanceled, "request canceled by the client",
						slog.String("operation", "session lookup"), slog.String("error", err.Error()))
				} else {
					logger.Error(r.Context(), eventSessionLookup, "session lookup failed", slog.String("error", err.Error()))
				}
				apierror.Internal(w, r)
				return
			}
			next.ServeHTTP(w, r.WithContext(ContextWithPrincipal(r.Context(), principal)))
		})
	}
}

// RequireCSRF rejects state-changing requests whose X-CSRF-Token header does not match the
// session's token. Safe methods pass through. It must run after RequireSession.
func RequireCSRF(logger *logging.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isSafeMethod(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			principal, ok := PrincipalFromContext(r.Context())
			if !ok || principal.CSRFToken == "" || !ConstantTimeEqual(r.Header.Get(HeaderCSRFToken), principal.CSRFToken) {
				logger.Warn(r.Context(), eventCSRFRejected, "state-changing request without a valid CSRF token",
					slog.String("method", r.Method))
				apierror.Write(w, r, http.StatusForbidden, apierror.CodeCSRFInvalid, "The CSRF token is missing or invalid.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireSecondFactor blocks sessions that have proven only the password. They reach the routes
// of the second sign-in step (enrolling or confirming a passkey, a recovery code), the session
// itself and sign-out; everything else waits until the step is passed. It must run after
// RequireSession.
func RequireSecondFactor(logger *logging.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := PrincipalFromContext(r.Context())
			if !ok || !principal.Verified {
				logger.Info(r.Context(), eventSecondStep, "request blocked until the second sign-in step is passed",
					slog.String("user_id", principal.UserID))
				apierror.Write(w, r, http.StatusForbidden, apierror.CodeSecondFactorRequired,
					"Confirm the sign-in with a passkey before continuing.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireCurrentPassword blocks principals who still have to replace their start password.
// Only the routes needed to change it stay reachable for them.
func RequireCurrentPassword(logger *logging.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := PrincipalFromContext(r.Context())
			if ok && principal.MustChangePassword {
				logger.Info(r.Context(), eventPasswordPending, "request blocked until the password is changed",
					slog.String("user_id", principal.UserID))
				apierror.Write(w, r, http.StatusForbidden, apierror.CodePasswordChangeRequired,
					"The password must be changed before continuing.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireAdmin rejects principals without the administrator role with 403.
func RequireAdmin(logger *logging.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := PrincipalFromContext(r.Context())
			if !ok || !principal.IsAdmin() {
				logger.Warn(r.Context(), eventForbidden, "administrator route requested without the role",
					slog.String("user_id", principal.UserID))
				apierror.Write(w, r, http.StatusForbidden, apierror.CodeForbidden, "This action requires administrator rights.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func rejectUnauthenticated(w http.ResponseWriter, r *http.Request, logger *logging.Logger, reason string) {
	logger.Info(r.Context(), eventUnauthenticated, "request without a valid session", slog.String("reason", reason))
	apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
}

func isSafeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}
