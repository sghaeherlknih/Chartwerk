package handlers_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/testsupport/testserver"
)

type sessionBody struct {
	User struct {
		ID                 string `json:"id"`
		Username           string `json:"username"`
		Role               string `json:"role"`
		MustChangePassword bool   `json:"mustChangePassword"`
	} `json:"user"`
	CSRFToken    string `json:"csrfToken"`
	SecondFactor string `json:"secondFactor"`
}

type fieldError struct {
	Error struct {
		Code   string `json:"code"`
		Fields []struct {
			Field string `json:"field"`
			Code  string `json:"code"`
		} `json:"fields"`
	} `json:"error"`
}

func fieldIssues(t *testing.T, response testserver.Response) map[string]string {
	t.Helper()
	var body fieldError
	response.Decode(t, &body)
	issues := map[string]string{}
	for _, field := range body.Error.Fields {
		issues[field.Field] = field.Code
	}
	return issues
}

const colleaguePassword = "colleague start password"

// createColleague lets the administrator create a regular account.
func createColleague(t *testing.T, admin *testserver.Client, username, role string) string {
	t.Helper()
	response := admin.Do(http.MethodPost, "/api/v1/admin/users", map[string]string{
		"username": username, "password": colleaguePassword, "role": role,
	})
	require.Equal(t, http.StatusCreated, response.Status, string(response.Body))
	var created struct {
		ID string `json:"id"`
	}
	response.Decode(t, &created)
	return created.ID
}

// login signs in completely: password, then the passkey step. It returns the password response.
func login(client *testserver.Client, username, password string) testserver.Response {
	return client.SignIn(username, password)
}

// passwordStep signs in with the password only and leaves the passkey step open.
func passwordStep(client *testserver.Client, username, password string) testserver.Response {
	return client.Do(http.MethodPost, "/auth/v1/login", map[string]string{"username": username, "password": password})
}

func TestSetupStatusIsPublic(t *testing.T) {
	server := testserver.NewServer(t)

	response := server.NewClient().Do(http.MethodGet, "/auth/v1/setup", nil)

	assert.Equal(t, http.StatusOK, response.Status)
	assert.JSONEq(t, `{"setupRequired":true,"setupEnabled":true}`, string(response.Body))
}

func TestSetupSignsInTheFirstAdministratorWithAHardenedCookie(t *testing.T) {
	server := testserver.NewServer(t)
	client := server.NewClient()

	response := client.Do(http.MethodPost, "/auth/v1/setup", map[string]string{
		"code": testserver.SetupCode, "username": "  Admin ", "password": testserver.AdminPassword,
	})

	require.Equal(t, http.StatusCreated, response.Status, string(response.Body))
	var session sessionBody
	response.Decode(t, &session)
	assert.Equal(t, "admin", session.User.Username, "usernames are normalised")
	assert.Equal(t, "admin", session.User.Role)
	assert.NotEmpty(t, session.CSRFToken)

	cookie := response.SessionCookie()
	for _, attribute := range []string{"HttpOnly", "Secure", "SameSite=Lax", "Path=/"} {
		assert.Contains(t, cookie, attribute)
	}
	token := strings.TrimPrefix(strings.SplitN(cookie, ";", 2)[0], "__Host-session=")
	assert.NotContains(t, string(response.Body), token, "the session token must never be in a response body")
	assert.NotContains(t, server.Logs(), token, "the session token must never be logged")

	again := client.Do(http.MethodGet, "/auth/v1/session", nil)
	assert.Equal(t, http.StatusOK, again.Status)
}

func TestSetupValidatesInputAndRejectsAWrongCode(t *testing.T) {
	server := testserver.NewServer(t)
	client := server.NewClient()

	invalid := client.Do(http.MethodPost, "/auth/v1/setup", map[string]string{"code": "", "username": "a b", "password": "tiny-pw"})
	assert.Equal(t, http.StatusBadRequest, invalid.Status)
	assert.Equal(t, map[string]string{"code": "invalid_value", "username": "invalid_format", "password": "too_short"},
		fieldIssues(t, invalid))
	assert.NotContains(t, server.Logs(), "tiny-pw", "submitted values must not be logged")
	assert.NotContains(t, server.Logs(), "a b", "submitted usernames must not be logged")

	wrongCode := client.Do(http.MethodPost, "/auth/v1/setup", map[string]string{
		"code": "not-the-setup-code", "username": "admin", "password": testserver.AdminPassword,
	})
	assert.Equal(t, http.StatusForbidden, wrongCode.Status)
	assert.Equal(t, "auth.setup_code_invalid", wrongCode.ErrorCode())
	assert.Empty(t, wrongCode.SessionCookie())
}

func TestSetupWorksOnlyOnce(t *testing.T) {
	server := testserver.NewServer(t)
	server.AdminClient()

	response := server.NewClient().Do(http.MethodPost, "/auth/v1/setup", map[string]string{
		"code": testserver.SetupCode, "username": "intruder", "password": testserver.AdminPassword,
	})

	assert.Equal(t, http.StatusConflict, response.Status)
	assert.Equal(t, "auth.setup_completed", response.ErrorCode())
}

func TestRequestBodiesMustBeASingleKnownJSONObject(t *testing.T) {
	server := testserver.NewServer(t)
	client := server.NewClient()
	cases := map[string]struct {
		contentType string
		body        string
		status      int
		code        string
	}{
		"form post":         {"application/x-www-form-urlencoded", "username=a&password=b", http.StatusUnsupportedMediaType, "request.unsupported_media_type"},
		"plain text":        {"text/plain", `{"username":"a","password":"b"}`, http.StatusUnsupportedMediaType, "request.unsupported_media_type"},
		"malformed json":    {"application/json", `{"username":`, http.StatusBadRequest, "request.invalid_body"},
		"unknown field":     {"application/json", `{"username":"a","password":"b","role":"admin"}`, http.StatusBadRequest, "request.invalid_body"},
		"trailing object":   {"application/json", `{"username":"a","password":"b"}{"x":1}`, http.StatusBadRequest, "request.invalid_body"},
		"oversized body":    {"application/json", `{"username":"` + strings.Repeat("a", 2<<20) + `"}`, http.StatusRequestEntityTooLarge, "request.body_too_large"},
		"wrong field types": {"application/json", `{"username":1,"password":true}`, http.StatusBadRequest, "request.invalid_body"},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			response := client.DoRaw(http.MethodPost, "/auth/v1/login", testCase.contentType, []byte(testCase.body))

			assert.Equal(t, testCase.status, response.Status)
			assert.Equal(t, testCase.code, response.ErrorCode())
		})
	}
}

func TestLoginFailuresLookTheSame(t *testing.T) {
	server := testserver.NewServer(t)
	server.AdminClient()
	client := server.NewClient()

	unknown := login(client, "nobody", testserver.AdminPassword)
	wrong := login(client, testserver.AdminUsername, "wrong password value")

	assert.Equal(t, http.StatusUnauthorized, unknown.Status)
	assert.Equal(t, http.StatusUnauthorized, wrong.Status)
	assert.Equal(t, "auth.invalid_credentials", unknown.ErrorCode())
	assert.Equal(t, unknown.ErrorCode(), wrong.ErrorCode())
	assert.Empty(t, wrong.SessionCookie())
}

func TestLoginStartsASessionAndLogoutEndsIt(t *testing.T) {
	server := testserver.NewServer(t)
	server.AdminClient()
	client := server.NewClient()

	require.Equal(t, http.StatusOK, login(client, testserver.AdminUsername, testserver.AdminPassword).Status)
	assert.Equal(t, http.StatusOK, client.Do(http.MethodGet, "/auth/v1/session", nil).Status)

	logout := client.Do(http.MethodPost, "/auth/v1/logout", nil)
	assert.Equal(t, http.StatusNoContent, logout.Status)
	assert.Contains(t, logout.SessionCookie(), "Max-Age=0")
	assert.Equal(t, http.StatusUnauthorized, client.Do(http.MethodGet, "/auth/v1/session", nil).Status)
}

func TestLoginReplacesThePreviousSession(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	oldCSRF := admin.CSRF

	require.Equal(t, http.StatusOK, login(admin, testserver.AdminUsername, testserver.AdminPassword).Status)

	assert.NotEqual(t, oldCSRF, admin.CSRF, "a new sign-in issues a new session")
	assert.Equal(t, http.StatusOK, admin.Do(http.MethodGet, "/auth/v1/session", nil).Status)
}

func TestStateChangingRoutesRequireTheCSRFToken(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	validToken := admin.CSRF

	admin.CSRF = ""
	missing := admin.Do(http.MethodPost, "/auth/v1/logout", nil)
	admin.CSRF = "forged-token-from-another-site"
	forged := admin.Do(http.MethodPost, "/api/v1/admin/users", map[string]string{
		"username": "sneaky", "password": colleaguePassword, "role": "admin",
	})

	assert.Equal(t, http.StatusForbidden, missing.Status)
	assert.Equal(t, "auth.csrf_invalid", missing.ErrorCode())
	assert.Equal(t, http.StatusForbidden, forged.Status)
	assert.Equal(t, "auth.csrf_invalid", forged.ErrorCode())
	assert.Contains(t, server.Logs(), "auth.csrf_rejected")

	admin.CSRF = validToken
	assert.Equal(t, http.StatusOK, admin.Do(http.MethodGet, "/auth/v1/session", nil).Status, "the session survived")
	list := admin.Do(http.MethodGet, "/api/v1/admin/users", nil)
	assert.NotContains(t, string(list.Body), "sneaky", "the forged request must not have created anything")
}

func TestLoginIsRateLimitedPerAccountAcrossAddresses(t *testing.T) {
	server := testserver.NewServer(t)
	server.AdminClient()
	client := server.NewClient()

	for attempt := 1; attempt <= 10; attempt++ {
		client.SetHeader(testserver.ClientIPHeader, fmt.Sprintf("198.51.100.%d", attempt))
		require.Equal(t, http.StatusUnauthorized, login(client, testserver.AdminUsername, "wrong password value").Status)
	}
	client.SetHeader(testserver.ClientIPHeader, "198.51.100.200")
	limited := login(client, testserver.AdminUsername, testserver.AdminPassword)

	assert.Equal(t, http.StatusTooManyRequests, limited.Status, "changing the address must not reset the account limit")
	assert.Equal(t, "request.rate_limited", limited.ErrorCode())
	assert.NotEmpty(t, limited.Header.Get("Retry-After"))
	assert.Contains(t, server.Logs(), "auth.rate_limited")
	assert.NotContains(t, server.Logs(), "198.51.100.", "client addresses must never be logged")
}

func TestLoginIsRateLimitedPerAddress(t *testing.T) {
	server := testserver.NewServer(t)
	client := server.NewClient()
	client.SetHeader(testserver.ClientIPHeader, "203.0.113.50")

	for attempt := 1; attempt <= 30; attempt++ {
		require.Equal(t, http.StatusUnauthorized, login(client, fmt.Sprintf("user%02d", attempt), "wrong password value").Status)
	}
	limited := login(client, "another", "wrong password value")

	assert.Equal(t, http.StatusTooManyRequests, limited.Status)

	other := server.NewClient()
	other.SetHeader(testserver.ClientIPHeader, "203.0.113.51")
	assert.Equal(t, http.StatusUnauthorized, login(other, "another", "wrong password value").Status,
		"other addresses keep their own budget")
}

func TestNewAccountsMustChangeTheStartPasswordFirst(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	createColleague(t, admin, "colleague", "admin")
	colleague := server.NewClient()

	loginResponse := login(colleague, "colleague", colleaguePassword)
	require.Equal(t, http.StatusOK, loginResponse.Status)
	var session sessionBody
	loginResponse.Decode(t, &session)
	assert.True(t, session.User.MustChangePassword)

	blocked := colleague.Do(http.MethodGet, "/api/v1/admin/users", nil)
	assert.Equal(t, http.StatusForbidden, blocked.Status)
	assert.Equal(t, "auth.password_change_required", blocked.ErrorCode())

	same := colleague.Do(http.MethodPost, "/auth/v1/password", map[string]string{
		"currentPassword": colleaguePassword, "newPassword": colleaguePassword,
	})
	assert.Equal(t, http.StatusBadRequest, same.Status)
	assert.Equal(t, map[string]string{"newPassword": "same_as_current"}, fieldIssues(t, same))

	changed := colleague.Do(http.MethodPost, "/auth/v1/password", map[string]string{
		"currentPassword": colleaguePassword, "newPassword": "colleague chosen password",
	})
	require.Equal(t, http.StatusOK, changed.Status, string(changed.Body))
	assert.NotEmpty(t, changed.SessionCookie(), "the session is rotated")

	assert.Equal(t, http.StatusOK, colleague.Do(http.MethodGet, "/api/v1/admin/users", nil).Status)
}

func TestChangePasswordChecksTheCurrentPasswordAndThePolicy(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()

	wrong := admin.Do(http.MethodPost, "/auth/v1/password", map[string]string{
		"currentPassword": "not my password", "newPassword": "a valid new password",
	})
	weak := admin.Do(http.MethodPost, "/auth/v1/password", map[string]string{
		"currentPassword": testserver.AdminPassword, "newPassword": "short",
	})

	assert.Equal(t, http.StatusBadRequest, wrong.Status)
	assert.Equal(t, "auth.wrong_current_password", wrong.ErrorCode())
	assert.Equal(t, map[string]string{"newPassword": "too_short"}, fieldIssues(t, weak))
}

func TestChangingThePasswordEndsOtherSessions(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	otherDevice := server.NewClient()
	require.Equal(t, http.StatusOK, login(otherDevice, testserver.AdminUsername, testserver.AdminPassword).Status)

	changed := admin.Do(http.MethodPost, "/auth/v1/password", map[string]string{
		"currentPassword": testserver.AdminPassword, "newPassword": "a valid new password",
	})

	require.Equal(t, http.StatusOK, changed.Status)
	assert.Equal(t, http.StatusUnauthorized, otherDevice.Do(http.MethodGet, "/auth/v1/session", nil).Status)
	assert.Equal(t, http.StatusOK, admin.Do(http.MethodGet, "/auth/v1/session", nil).Status)
}

func TestSessionRequiresSignIn(t *testing.T) {
	server := testserver.NewServer(t)

	response := server.NewClient().Do(http.MethodGet, "/auth/v1/session", nil)

	assert.Equal(t, http.StatusUnauthorized, response.Status)
	assert.Equal(t, "auth.unauthenticated", response.ErrorCode())
}
