package handlers_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/testsupport/testserver"
)

type passkeyBody struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	LastUsedAt *string `json:"lastUsedAt"`
}

type accountSessionBody struct {
	ID       string `json:"id"`
	Device   string `json:"device"`
	Verified bool   `json:"verified"`
	Current  bool   `json:"current"`
}

func listPasskeys(t *testing.T, client *testserver.Client) []passkeyBody {
	t.Helper()
	response := client.Do(http.MethodGet, "/api/v1/account/passkeys", nil)
	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	var page struct {
		Items []passkeyBody `json:"items"`
	}
	response.Decode(t, &page)
	return page.Items
}

func listSessions(t *testing.T, client *testserver.Client) []accountSessionBody {
	t.Helper()
	response := client.Do(http.MethodGet, "/api/v1/account/sessions", nil)
	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	var page struct {
		Items []accountSessionBody `json:"items"`
	}
	response.Decode(t, &page)
	return page.Items
}

func TestThePasswordAloneReachesOnlyTheSecondStep(t *testing.T) {
	server := testserver.NewServer(t)
	client := server.NewClient()
	setup := client.Do(http.MethodPost, "/auth/v1/setup", map[string]string{
		"code": testserver.SetupCode, "username": testserver.AdminUsername, "password": testserver.AdminPassword,
	})
	require.Equal(t, http.StatusCreated, setup.Status)
	var session sessionBody
	setup.Decode(t, &session)
	assert.Equal(t, testserver.SecondFactorEnroll, session.SecondFactor)

	for _, request := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/watchlists"},
		{http.MethodGet, "/api/v1/admin/users"},
		{http.MethodGet, "/api/v1/account/passkeys"},
		{http.MethodPost, "/auth/v1/password"},
	} {
		response := client.Do(request.method, request.path, map[string]string{})
		assert.Equal(t, http.StatusForbidden, response.Status, request.path)
		assert.Equal(t, "auth.second_factor_required", response.ErrorCode(), request.path)
	}
	assert.Contains(t, server.Logs(), "auth.second_factor_pending")

	current := client.Do(http.MethodGet, "/auth/v1/session", nil)
	require.Equal(t, http.StatusOK, current.Status, "the page can ask which step is due")
	current.Decode(t, &session)
	assert.Equal(t, testserver.SecondFactorEnroll, session.SecondFactor)

	verify := client.Do(http.MethodPost, "/auth/v1/passkeys/verify/begin", nil)
	assert.Equal(t, http.StatusConflict, verify.Status)
	assert.Equal(t, "auth.passkey_not_enrolled", verify.ErrorCode())
}

func TestEnrollingOverHTTPRotatesTheSessionAndReturnsTheCodesOnce(t *testing.T) {
	server := testserver.NewServer(t)
	client := server.NewClient()
	setup := client.Do(http.MethodPost, "/auth/v1/setup", map[string]string{
		"code": testserver.SetupCode, "username": testserver.AdminUsername, "password": testserver.AdminPassword,
	})
	require.Equal(t, http.StatusCreated, setup.Status)
	passwordCSRF := client.CSRF

	finish := client.EnrollPasskey(server.NewDevice(testserver.AdminUsername))

	var body struct {
		Session       sessionBody `json:"session"`
		RecoveryCodes []string    `json:"recoveryCodes"`
	}
	finish.Decode(t, &body)
	assert.Equal(t, testserver.SecondFactorComplete, body.Session.SecondFactor)
	assert.Len(t, body.RecoveryCodes, 10)
	assert.NotEmpty(t, finish.SessionCookie(), "the session is replaced")
	assert.Contains(t, finish.Header.Get("Cache-Control"), "no-store", "recovery codes must not be cached")
	assert.NotEqual(t, passwordCSRF, client.CSRF)
	assert.Equal(t, http.StatusOK, client.Do(http.MethodGet, "/api/v1/watchlists", nil).Status)
	for _, code := range body.RecoveryCodes {
		assert.NotContains(t, server.Logs(), code)
	}

	again := client.Do(http.MethodPost, "/auth/v1/passkeys/enroll/begin", nil)
	assert.Equal(t, http.StatusConflict, again.Status)
	assert.Equal(t, "auth.second_factor_completed", again.ErrorCode())
}

func TestLaterSignInsAreConfirmedWithTheEnrolledPasskey(t *testing.T) {
	server := testserver.NewServer(t)
	server.AdminClient()
	client := server.NewClient()

	pending := passwordStep(client, testserver.AdminUsername, testserver.AdminPassword)
	require.Equal(t, http.StatusOK, pending.Status)
	var session sessionBody
	pending.Decode(t, &session)
	assert.Equal(t, testserver.SecondFactorVerify, session.SecondFactor)

	stranger := client.VerifyPasskey(server.StrayDevice())
	assert.Equal(t, http.StatusUnauthorized, stranger.Status)
	assert.Equal(t, "auth.passkey_invalid", stranger.ErrorCode())

	foreign := client.VerifyPasskey(server.Device(testserver.AdminUsername).WithOrigin("https://evil.example"))
	assert.Equal(t, http.StatusUnauthorized, foreign.Status)

	malformed := client.DoRaw(http.MethodPost, "/auth/v1/passkeys/verify/finish", "application/json", []byte(`{"id":1}`))
	assert.Equal(t, http.StatusBadRequest, malformed.Status)
	assert.Equal(t, "auth.passkey_invalid", malformed.ErrorCode())

	verified := client.VerifyPasskey(server.Device(testserver.AdminUsername))
	require.Equal(t, http.StatusOK, verified.Status, string(verified.Body))
	verified.Decode(t, &session)
	assert.Equal(t, testserver.SecondFactorComplete, session.SecondFactor)
	assert.NotEmpty(t, verified.SessionCookie())
	assert.Equal(t, http.StatusOK, client.Do(http.MethodGet, "/api/v1/admin/users", nil).Status)
}

func TestRecoveryCodesCompleteTheSignInOnce(t *testing.T) {
	server := testserver.NewServer(t)
	codes := server.AdminClient().RecoveryCodes
	require.Len(t, codes, 10)

	client := server.NewClient()
	require.Equal(t, http.StatusOK, passwordStep(client, testserver.AdminUsername, testserver.AdminPassword).Status)
	empty := client.Do(http.MethodPost, "/auth/v1/recovery", map[string]string{"code": " "})
	assert.Equal(t, map[string]string{"code": "invalid_value"}, fieldIssues(t, empty))

	redeemed := client.Do(http.MethodPost, "/auth/v1/recovery", map[string]string{"code": codes[0]})
	require.Equal(t, http.StatusOK, redeemed.Status, string(redeemed.Body))
	var session sessionBody
	redeemed.Decode(t, &session)
	assert.Equal(t, testserver.SecondFactorComplete, session.SecondFactor)

	again := server.NewClient()
	require.Equal(t, http.StatusOK, passwordStep(again, testserver.AdminUsername, testserver.AdminPassword).Status)
	reused := again.Do(http.MethodPost, "/auth/v1/recovery", map[string]string{"code": codes[0]})
	assert.Equal(t, http.StatusUnauthorized, reused.Status)
	assert.Equal(t, "auth.recovery_code_invalid", reused.ErrorCode())
	assert.NotContains(t, server.Logs(), codes[0])
}

func TestRecoveryCodeGuessingIsRateLimitedPerAccount(t *testing.T) {
	server := testserver.NewServer(t)
	codes := server.AdminClient().RecoveryCodes
	client := server.NewClient()
	require.Equal(t, http.StatusOK, passwordStep(client, testserver.AdminUsername, testserver.AdminPassword).Status)

	for attempt := 1; attempt <= 10; attempt++ {
		client.SetHeader(testserver.ClientIPHeader, fmt.Sprintf("198.51.100.%d", attempt))
		wrong := client.Do(http.MethodPost, "/auth/v1/recovery", map[string]string{"code": "AAAA-BBBB-CCCC-DDDD"})
		require.Equal(t, http.StatusUnauthorized, wrong.Status)
	}
	client.SetHeader(testserver.ClientIPHeader, "198.51.100.200")
	limited := client.Do(http.MethodPost, "/auth/v1/recovery", map[string]string{"code": codes[0]})

	assert.Equal(t, http.StatusTooManyRequests, limited.Status, "a new address does not reset the account's budget")
	assert.Equal(t, "request.rate_limited", limited.ErrorCode())
	assert.NotContains(t, server.Logs(), "198.51.100.")
}

func TestUsersManageTheirOwnPasskeysAndRecoveryCodes(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	colleague := colleagueClient(t, server, admin, "colleague")

	initial := listPasskeys(t, admin)
	require.Len(t, initial, 1)
	assert.NotNil(t, initial[0].LastUsedAt, "the enrollment counts as a use")

	tooLong := admin.Do(http.MethodPost, "/api/v1/account/passkeys/begin", map[string]string{"name": string(make([]byte, 65))})
	assert.Equal(t, http.StatusBadRequest, tooLong.Status)

	options := admin.Do(http.MethodPost, "/api/v1/account/passkeys/begin", map[string]string{"name": "YubiKey"})
	require.Equal(t, http.StatusOK, options.Status, string(options.Body))
	answer, err := server.StrayDevice().Register(options.Body)
	require.NoError(t, err)
	added := admin.DoRaw(http.MethodPost, "/api/v1/account/passkeys/finish", "application/json", answer)
	require.Equal(t, http.StatusCreated, added.Status, string(added.Body))
	var passkey passkeyBody
	added.Decode(t, &passkey)
	assert.Equal(t, "YubiKey", passkey.Name)
	assert.Len(t, listPasskeys(t, admin), 2)
	assert.Len(t, listPasskeys(t, colleague), 1, "each account sees only its own passkeys")

	path := "/api/v1/account/passkeys/" + passkey.ID
	renamed := admin.Do(http.MethodPatch, path, map[string]string{"name": "Schlüsselbund"})
	require.Equal(t, http.StatusOK, renamed.Status)
	renamed.Decode(t, &passkey)
	assert.Equal(t, "Schlüsselbund", passkey.Name)

	foreignRename := colleague.Do(http.MethodPatch, path, map[string]string{"name": "mine"})
	assert.Equal(t, http.StatusNotFound, foreignRename.Status)
	assert.Equal(t, "passkeys.not_found", foreignRename.ErrorCode())
	assert.Equal(t, http.StatusNotFound, colleague.Do(http.MethodDelete, path, nil).Status)
	assert.Equal(t, http.StatusNotFound, admin.Do(http.MethodDelete, "/api/v1/account/passkeys/not-a-uuid", nil).Status)

	require.Equal(t, http.StatusNoContent, admin.Do(http.MethodDelete, path, nil).Status)
	last := admin.Do(http.MethodDelete, "/api/v1/account/passkeys/"+initial[0].ID, nil)
	assert.Equal(t, http.StatusConflict, last.Status)
	assert.Equal(t, "passkeys.last_one", last.ErrorCode())

	renewed := admin.Do(http.MethodPost, "/api/v1/account/recovery-codes", nil)
	require.Equal(t, http.StatusOK, renewed.Status)
	assert.Contains(t, renewed.Header.Get("Cache-Control"), "no-store")
	var codes struct {
		RecoveryCodes []string `json:"recoveryCodes"`
	}
	renewed.Decode(t, &codes)
	assert.Len(t, codes.RecoveryCodes, 10)
	var status struct {
		Unused int `json:"unused"`
	}
	admin.Do(http.MethodGet, "/api/v1/account/recovery-codes", nil).Decode(t, &status)
	assert.Equal(t, 10, status.Unused)
}

func TestUsersSeeAndEndTheirOwnSessions(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	phone := server.NewClient()
	require.Equal(t, http.StatusOK, login(phone, testserver.AdminUsername, testserver.AdminPassword).Status)
	colleague := colleagueClient(t, server, admin, "colleague")

	sessions := listSessions(t, admin)
	require.Len(t, sessions, 2)
	var other accountSessionBody
	for _, session := range sessions {
		assert.True(t, session.Verified)
		if !session.Current {
			other = session
		}
	}
	require.NotEmpty(t, other.ID)

	colleagueSessions := listSessions(t, colleague)
	require.Len(t, colleagueSessions, 1)
	foreign := admin.Do(http.MethodDelete, "/api/v1/account/sessions/"+colleagueSessions[0].ID, nil)
	assert.Equal(t, http.StatusNotFound, foreign.Status)
	assert.Equal(t, "sessions.not_found", foreign.ErrorCode())

	require.Equal(t, http.StatusNoContent, admin.Do(http.MethodDelete, "/api/v1/account/sessions/"+other.ID, nil).Status)
	assert.Equal(t, http.StatusUnauthorized, phone.Do(http.MethodGet, "/auth/v1/session", nil).Status)

	require.Equal(t, http.StatusOK, login(phone, testserver.AdminUsername, testserver.AdminPassword).Status)
	revoked := admin.Do(http.MethodPost, "/api/v1/account/sessions/revoke-others", nil)
	require.Equal(t, http.StatusOK, revoked.Status)
	var count struct {
		Revoked int `json:"revoked"`
	}
	revoked.Decode(t, &count)
	assert.Equal(t, 1, count.Revoked)
	assert.Equal(t, http.StatusUnauthorized, phone.Do(http.MethodGet, "/auth/v1/session", nil).Status)
	assert.Equal(t, http.StatusOK, admin.Do(http.MethodGet, "/auth/v1/session", nil).Status)
	assert.Equal(t, http.StatusOK, colleague.Do(http.MethodGet, "/auth/v1/session", nil).Status)
}

func TestAdministratorsResetPasskeysOfOtherAccounts(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	colleague := colleagueClient(t, server, admin, "colleague")
	var colleagueSession sessionBody
	colleague.Do(http.MethodGet, "/auth/v1/session", nil).Decode(t, &colleagueSession)
	colleagueID := colleagueSession.User.ID

	var page struct {
		Items []struct {
			ID       string `json:"id"`
			Passkeys int    `json:"passkeys"`
		} `json:"items"`
	}
	admin.Do(http.MethodGet, "/api/v1/admin/users", nil).Decode(t, &page)
	counts := map[string]int{}
	for _, user := range page.Items {
		counts[user.ID] = user.Passkeys
	}
	assert.Equal(t, 1, counts[colleagueID])

	denied := colleague.Do(http.MethodDelete, "/api/v1/admin/users/"+adminID(t, admin)+"/passkeys", nil)
	assert.Equal(t, http.StatusForbidden, denied.Status, "only administrators reset passkeys")

	self := admin.Do(http.MethodDelete, "/api/v1/admin/users/"+adminID(t, admin)+"/passkeys", nil)
	assert.Equal(t, http.StatusConflict, self.Status)
	assert.Equal(t, http.StatusNotFound, admin.Do(http.MethodDelete, "/api/v1/admin/users/"+unknownUserID+"/passkeys", nil).Status)

	require.Equal(t, http.StatusNoContent, admin.Do(http.MethodDelete, "/api/v1/admin/users/"+colleagueID+"/passkeys", nil).Status)
	assert.Equal(t, http.StatusUnauthorized, colleague.Do(http.MethodGet, "/auth/v1/session", nil).Status, "the reset signs the account out")
	assert.Contains(t, server.Logs(), "users.passkeys_reset")

	relogin := passwordStep(server.NewClient(), "colleague", "colleague chosen password")
	require.Equal(t, http.StatusOK, relogin.Status)
	var session sessionBody
	relogin.Decode(t, &session)
	assert.Equal(t, testserver.SecondFactorEnroll, session.SecondFactor, "the user enrolls a new passkey at the next sign-in")
}
