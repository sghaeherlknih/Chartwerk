package security_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/logging"
	"backend/internal/security"
)

// fakeSessions maps tokens to principals; it stands in for the accounts service.
type fakeSessions struct {
	principals map[string]security.Principal
	err        error
}

func (f fakeSessions) Authenticate(_ context.Context, token string) (security.Principal, error) {
	if f.err != nil {
		return security.Principal{}, f.err
	}
	principal, ok := f.principals[token]
	if !ok {
		return security.Principal{}, security.ErrSessionNotFound
	}
	return principal, nil
}

// okHandler records whether it was reached and which principal it saw.
type okHandler struct {
	reached   bool
	principal security.Principal
}

func (h *okHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.reached = true
	h.principal, _ = security.PrincipalFromContext(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

func newRequest(method, token, csrf string) *http.Request {
	request := httptest.NewRequest(method, "/protected", nil)
	if token != "" {
		request.AddCookie(&http.Cookie{Name: security.SessionCookieName, Value: token})
	}
	if csrf != "" {
		request.Header.Set(security.HeaderCSRFToken, csrf)
	}
	return request
}

func TestRequireSessionRejectsMissingCookieAndLogsIt(t *testing.T) {
	var logs bytes.Buffer
	next := &okHandler{}
	handler := security.RequireSession(fakeSessions{}, logging.New(&logs, slog.LevelInfo))(next)
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, newRequest(http.MethodGet, "", ""))

	assert.Equal(t, http.StatusUnauthorized, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"code":"auth.unauthenticated"`)
	assert.False(t, next.reached)
	assert.Contains(t, logs.String(), "auth.unauthenticated")
}

func TestRequireSessionRejectsUnknownSessionAndClearsTheCookie(t *testing.T) {
	next := &okHandler{}
	handler := security.RequireSession(fakeSessions{}, logging.New(&bytes.Buffer{}, slog.LevelInfo))(next)
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, newRequest(http.MethodGet, security.NewSessionToken(), ""))

	assert.Equal(t, http.StatusUnauthorized, recorder.Code)
	assert.Contains(t, recorder.Header().Get("Set-Cookie"), "Max-Age=0")
	assert.False(t, next.reached)
}

func TestRequireSessionPassesThePrincipalOn(t *testing.T) {
	token := security.NewSessionToken()
	principal := security.Principal{UserID: "user-1", Role: security.RoleUser, CSRFToken: "csrf"}
	next := &okHandler{}
	handler := security.RequireSession(fakeSessions{principals: map[string]security.Principal{token: principal}},
		logging.New(&bytes.Buffer{}, slog.LevelInfo))(next)

	handler.ServeHTTP(httptest.NewRecorder(), newRequest(http.MethodGet, token, ""))

	require.True(t, next.reached)
	assert.Equal(t, principal, next.principal)
}

func TestRequireSessionHidesLookupFailures(t *testing.T) {
	var logs bytes.Buffer
	sessions := fakeSessions{err: errors.New("database at 10.0.0.9 unreachable")}
	handler := security.RequireSession(sessions, logging.New(&logs, slog.LevelInfo))(&okHandler{})
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, newRequest(http.MethodGet, security.NewSessionToken(), ""))

	assert.Equal(t, http.StatusInternalServerError, recorder.Code)
	assert.NotContains(t, recorder.Body.String(), "10.0.0.9")
	assert.Contains(t, logs.String(), "auth.session_lookup_failed")
}

func TestRequireSessionRejectsCanceledRequestsWithoutAnErrorLog(t *testing.T) {
	var logs bytes.Buffer
	sessions := fakeSessions{err: errors.New("get active session: context canceled")}
	next := &okHandler{}
	handler := security.RequireSession(sessions, logging.New(&logs, slog.LevelDebug))(next)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, newRequest(http.MethodGet, security.NewSessionToken(), "").WithContext(ctx))

	assert.False(t, next.reached)
	assert.Equal(t, http.StatusInternalServerError, recorder.Code)
	assert.Contains(t, logs.String(), `"event":"request.client_canceled"`)
	assert.NotContains(t, logs.String(), "auth.session_lookup_failed")
	assert.NotContains(t, logs.String(), `"severity":"ERROR"`)
}

func TestRequireSessionNeverLogsTheToken(t *testing.T) {
	var logs bytes.Buffer
	token := security.NewSessionToken()
	handler := security.RequireSession(fakeSessions{}, logging.New(&logs, slog.LevelDebug))(&okHandler{})

	handler.ServeHTTP(httptest.NewRecorder(), newRequest(http.MethodGet, token, ""))

	assert.NotContains(t, logs.String(), token)
}

// withPrincipal runs middleware with a principal already in the context, as RequireSession would.
func withPrincipal(middleware func(http.Handler) http.Handler, principal security.Principal, request *http.Request) (*httptest.ResponseRecorder, *okHandler) {
	next := &okHandler{}
	recorder := httptest.NewRecorder()
	request = request.WithContext(security.ContextWithPrincipal(request.Context(), principal))
	middleware(next).ServeHTTP(recorder, request)
	return recorder, next
}

func TestRequireCSRFLetsSafeMethodsThrough(t *testing.T) {
	middleware := security.RequireCSRF(logging.New(&bytes.Buffer{}, slog.LevelInfo))

	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
		_, next := withPrincipal(middleware, security.Principal{CSRFToken: "expected"}, newRequest(method, "", ""))
		assert.True(t, next.reached, method)
	}
}

func TestRequireCSRFRejectsUnsafeMethodsWithoutTheRightToken(t *testing.T) {
	var logs bytes.Buffer
	middleware := security.RequireCSRF(logging.New(&logs, slog.LevelInfo))
	principal := security.Principal{CSRFToken: "expected-token"}

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		for _, csrf := range []string{"", "wrong-token", "expected-tokenX"} {
			recorder, next := withPrincipal(middleware, principal, newRequest(method, "", csrf))

			assert.Equal(t, http.StatusForbidden, recorder.Code, "%s with %q", method, csrf)
			assert.Contains(t, recorder.Body.String(), `"code":"auth.csrf_invalid"`)
			assert.False(t, next.reached)
		}
	}
	assert.Contains(t, logs.String(), "auth.csrf_rejected")
	assert.NotContains(t, logs.String(), "expected-token", "CSRF tokens must not be logged")
}

func TestRequireCSRFAcceptsTheMatchingToken(t *testing.T) {
	middleware := security.RequireCSRF(logging.New(&bytes.Buffer{}, slog.LevelInfo))

	_, next := withPrincipal(middleware, security.Principal{CSRFToken: "expected"}, newRequest(http.MethodPost, "", "expected"))

	assert.True(t, next.reached)
}

func TestRequireCSRFRejectsWhenNoPrincipalIsPresent(t *testing.T) {
	middleware := security.RequireCSRF(logging.New(&bytes.Buffer{}, slog.LevelInfo))
	next := &okHandler{}
	recorder := httptest.NewRecorder()

	middleware(next).ServeHTTP(recorder, newRequest(http.MethodPost, "", ""))

	assert.Equal(t, http.StatusForbidden, recorder.Code, "an empty token must never match a missing principal")
	assert.False(t, next.reached)
}

func TestRequireAdmin(t *testing.T) {
	middleware := security.RequireAdmin(logging.New(&bytes.Buffer{}, slog.LevelInfo))

	recorder, next := withPrincipal(middleware, security.Principal{Role: security.RoleUser}, newRequest(http.MethodGet, "", ""))
	assert.Equal(t, http.StatusForbidden, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"code":"auth.forbidden"`)
	assert.False(t, next.reached)

	_, next = withPrincipal(middleware, security.Principal{Role: security.RoleAdmin}, newRequest(http.MethodGet, "", ""))
	assert.True(t, next.reached)
}

func TestRequireCurrentPassword(t *testing.T) {
	middleware := security.RequireCurrentPassword(logging.New(&bytes.Buffer{}, slog.LevelInfo))

	recorder, next := withPrincipal(middleware, security.Principal{MustChangePassword: true}, newRequest(http.MethodGet, "", ""))
	assert.Equal(t, http.StatusForbidden, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"code":"auth.password_change_required"`)
	assert.False(t, next.reached)

	_, next = withPrincipal(middleware, security.Principal{}, newRequest(http.MethodGet, "", ""))
	assert.True(t, next.reached)
}
