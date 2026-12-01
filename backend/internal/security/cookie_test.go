package security_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/security"
)

func TestSetSessionCookieUsesHardenedAttributes(t *testing.T) {
	recorder := httptest.NewRecorder()
	token := security.NewSessionToken()

	security.SetSessionCookie(recorder, token, time.Now().Add(time.Hour))

	cookies := recorder.Result().Cookies()
	require.Len(t, cookies, 1)
	cookie := cookies[0]
	assert.Equal(t, "__Host-session", cookie.Name)
	assert.Equal(t, token, cookie.Value)
	assert.Equal(t, "/", cookie.Path)
	assert.Empty(t, cookie.Domain, "__Host- cookies must not carry a Domain")
	assert.True(t, cookie.HttpOnly)
	assert.True(t, cookie.Secure)
	assert.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
}

func TestClearSessionCookieExpiresIt(t *testing.T) {
	recorder := httptest.NewRecorder()

	security.ClearSessionCookie(recorder)

	header := recorder.Header().Get("Set-Cookie")
	assert.True(t, strings.HasPrefix(header, "__Host-session=;"), header)
	assert.Contains(t, header, "Max-Age=0")
	assert.Contains(t, header, "Secure")
	assert.Contains(t, header, "HttpOnly")
}

func TestSessionTokenFromRequestAcceptsOnlyWellFormedTokens(t *testing.T) {
	valid := security.NewSessionToken()
	cases := map[string]struct {
		value string
		ok    bool
	}{
		"valid token":   {valid, true},
		"too short":     {valid[:10], false},
		"too long":      {valid + "A", false},
		"not base64url": {strings.Repeat("*", len(valid)), false},
		"sql injection": {strings.Repeat("'", len(valid)), false},
		"empty":         {"", false},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/", nil)
			request.AddCookie(&http.Cookie{Name: "__Host-session", Value: testCase.value})

			token, ok := security.SessionTokenFromRequest(request)

			assert.Equal(t, testCase.ok, ok)
			if testCase.ok {
				assert.Equal(t, testCase.value, token)
			}
		})
	}
}

func TestSessionTokenFromRequestWithoutCookie(t *testing.T) {
	_, ok := security.SessionTokenFromRequest(httptest.NewRequest(http.MethodGet, "/", nil))

	assert.False(t, ok)
}
