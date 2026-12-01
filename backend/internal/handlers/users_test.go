package handlers_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/testsupport/testserver"
)

type userBody struct {
	ID                 string  `json:"id"`
	Username           string  `json:"username"`
	Role               string  `json:"role"`
	Disabled           bool    `json:"disabled"`
	MustChangePassword bool    `json:"mustChangePassword"`
	LastLoginAt        *string `json:"lastLoginAt"`
}

type userPage struct {
	Items  []userBody `json:"items"`
	Total  int        `json:"total"`
	Limit  int        `json:"limit"`
	Offset int        `json:"offset"`
}

const unknownUserID = "00000000-0000-4000-8000-000000000000"

// colleagueClient creates a regular account, signs it in and replaces the start password.
func colleagueClient(t *testing.T, server *testserver.Server, admin *testserver.Client, username string) *testserver.Client {
	t.Helper()
	createColleague(t, admin, username, "user")
	client := server.NewClient()
	require.Equal(t, http.StatusOK, login(client, username, colleaguePassword).Status)
	changed := client.Do(http.MethodPost, "/auth/v1/password", map[string]string{
		"currentPassword": colleaguePassword, "newPassword": "colleague chosen password",
	})
	require.Equal(t, http.StatusOK, changed.Status)
	return client
}

func adminID(t *testing.T, admin *testserver.Client) string {
	t.Helper()
	var session sessionBody
	admin.Do(http.MethodGet, "/auth/v1/session", nil).Decode(t, &session)
	return session.User.ID
}

func TestRegularUsersCannotReachUserManagement(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	colleague := colleagueClient(t, server, admin, "colleague")
	targetID := adminID(t, admin)

	requests := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/v1/admin/users", nil},
		{http.MethodPost, "/api/v1/admin/users", map[string]string{"username": "x-user", "password": colleaguePassword, "role": "admin"}},
		{http.MethodPatch, "/api/v1/admin/users/" + targetID, map[string]any{"disabled": true}},
		{http.MethodPost, "/api/v1/admin/users/" + targetID + "/password", map[string]string{"password": "taken over password"}},
		{http.MethodDelete, "/api/v1/admin/users/" + targetID, nil},
	}
	for _, r := range requests {
		response := colleague.Do(r.method, r.path, r.body)

		assert.Equal(t, http.StatusForbidden, response.Status, "%s %s", r.method, r.path)
		assert.Equal(t, "auth.forbidden", response.ErrorCode())
	}
	assert.Contains(t, server.Logs(), "auth.forbidden")
	assert.Equal(t, http.StatusOK, login(server.NewClient(), testserver.AdminUsername, testserver.AdminPassword).Status,
		"the administrator account is untouched")
}

func TestListUsersPaginatesAndNeverExposesPasswordHashes(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	for _, name := range []string{"bob", "carol", "dave"} {
		createColleague(t, admin, name, "user")
	}

	response := admin.Do(http.MethodGet, "/api/v1/admin/users?limit=2&offset=1", nil)

	require.Equal(t, http.StatusOK, response.Status)
	var page userPage
	response.Decode(t, &page)
	assert.Equal(t, 4, page.Total)
	assert.Equal(t, 2, page.Limit)
	assert.Equal(t, 1, page.Offset)
	require.Len(t, page.Items, 2)
	assert.Equal(t, "bob", page.Items[0].Username)
	assert.Equal(t, "carol", page.Items[1].Username)
	assert.True(t, page.Items[0].MustChangePassword)
	assert.NotContains(t, string(response.Body), "argon2")
	assert.NotContains(t, strings.ToLower(string(response.Body)), "passwordhash")
}

func TestListUsersValidatesPagination(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()

	for _, query := range []string{"limit=0", "limit=101", "limit=abc", "offset=-1", "offset=100001"} {
		response := admin.Do(http.MethodGet, "/api/v1/admin/users?"+query, nil)

		assert.Equal(t, http.StatusBadRequest, response.Status, query)
		assert.Equal(t, "request.validation_failed", response.ErrorCode(), query)
	}
	var page userPage
	admin.Do(http.MethodGet, "/api/v1/admin/users", nil).Decode(t, &page)
	assert.Equal(t, 50, page.Limit, "a default page size applies")
}

func TestCreateUserValidatesInput(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()

	invalid := admin.Do(http.MethodPost, "/api/v1/admin/users", map[string]string{
		"username": "<b>x</b>", "password": "short", "role": "root",
	})
	taken := admin.Do(http.MethodPost, "/api/v1/admin/users", map[string]string{
		"username": "ADMIN", "password": colleaguePassword, "role": "user",
	})
	massAssignment := admin.DoRaw(http.MethodPost, "/api/v1/admin/users", "application/json",
		[]byte(`{"username":"eve","password":"`+colleaguePassword+`","role":"user","mustChangePassword":false}`))

	assert.Equal(t, map[string]string{"username": "invalid_format", "password": "too_short", "role": "invalid_value"},
		fieldIssues(t, invalid))
	assert.Equal(t, http.StatusConflict, taken.Status)
	assert.Equal(t, "users.username_taken", taken.ErrorCode())
	assert.Equal(t, http.StatusBadRequest, massAssignment.Status, "privileged fields cannot be set by the client")
}

func TestUpdateUserChangesRoleAndAccess(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	colleague := colleagueClient(t, server, admin, "colleague")
	var session sessionBody
	colleague.Do(http.MethodGet, "/auth/v1/session", nil).Decode(t, &session)
	path := "/api/v1/admin/users/" + session.User.ID

	disabled := admin.Do(http.MethodPatch, path, map[string]any{"disabled": true})
	require.Equal(t, http.StatusOK, disabled.Status, string(disabled.Body))
	var body userBody
	disabled.Decode(t, &body)
	assert.True(t, body.Disabled)
	assert.Equal(t, http.StatusUnauthorized, colleague.Do(http.MethodGet, "/auth/v1/session", nil).Status,
		"disabling ends the user's sessions immediately")
	assert.Equal(t, http.StatusUnauthorized, login(server.NewClient(), "colleague", "colleague chosen password").Status)

	enabledAndPromoted := admin.Do(http.MethodPatch, path, map[string]any{"disabled": false, "role": "admin"})
	require.Equal(t, http.StatusOK, enabledAndPromoted.Status)
	enabledAndPromoted.Decode(t, &body)
	assert.False(t, body.Disabled)
	assert.Equal(t, "admin", body.Role)
}

func TestUpdateUserRejectsBadRequests(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	ownPath := "/api/v1/admin/users/" + adminID(t, admin)

	empty := admin.Do(http.MethodPatch, ownPath, map[string]any{})
	badRole := admin.Do(http.MethodPatch, ownPath, map[string]any{"role": "superuser"})
	selfDemote := admin.Do(http.MethodPatch, ownPath, map[string]any{"role": "user"})
	unknown := admin.Do(http.MethodPatch, "/api/v1/admin/users/"+unknownUserID, map[string]any{"disabled": true})
	malformed := admin.Do(http.MethodPatch, "/api/v1/admin/users/1%27%20OR%201=1", map[string]any{"disabled": true})

	assert.Equal(t, http.StatusBadRequest, empty.Status)
	assert.Equal(t, map[string]string{"role": "invalid_value"}, fieldIssues(t, badRole))
	assert.Equal(t, http.StatusConflict, selfDemote.Status)
	assert.Equal(t, "users.self_modification", selfDemote.ErrorCode())
	assert.Equal(t, http.StatusNotFound, unknown.Status)
	assert.Equal(t, "users.not_found", unknown.ErrorCode())
	assert.Equal(t, http.StatusNotFound, malformed.Status, "malformed ids never reach the database")
}

func TestResetPasswordForcesANewPasswordAndEndsSessions(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	colleague := colleagueClient(t, server, admin, "colleague")
	var session sessionBody
	colleague.Do(http.MethodGet, "/auth/v1/session", nil).Decode(t, &session)

	reset := admin.Do(http.MethodPost, "/api/v1/admin/users/"+session.User.ID+"/password",
		map[string]string{"password": "fresh start password"})

	require.Equal(t, http.StatusNoContent, reset.Status, string(reset.Body))
	assert.Equal(t, http.StatusUnauthorized, colleague.Do(http.MethodGet, "/auth/v1/session", nil).Status)
	relogin := login(server.NewClient(), "colleague", "fresh start password")
	require.Equal(t, http.StatusOK, relogin.Status)
	var renewed sessionBody
	relogin.Decode(t, &renewed)
	assert.True(t, renewed.User.MustChangePassword)
	assert.NotContains(t, server.Logs(), "fresh start password")

	weak := admin.Do(http.MethodPost, "/api/v1/admin/users/"+session.User.ID+"/password", map[string]string{"password": "x"})
	assert.Equal(t, map[string]string{"password": "too_short"}, fieldIssues(t, weak))
}

func TestDeleteUser(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	colleague := colleagueClient(t, server, admin, "colleague")
	var session sessionBody
	colleague.Do(http.MethodGet, "/auth/v1/session", nil).Decode(t, &session)

	self := admin.Do(http.MethodDelete, "/api/v1/admin/users/"+adminID(t, admin), nil)
	deleted := admin.Do(http.MethodDelete, "/api/v1/admin/users/"+session.User.ID, nil)
	again := admin.Do(http.MethodDelete, "/api/v1/admin/users/"+session.User.ID, nil)

	assert.Equal(t, http.StatusConflict, self.Status)
	assert.Equal(t, "users.self_modification", self.ErrorCode())
	assert.Equal(t, http.StatusNoContent, deleted.Status)
	assert.Equal(t, http.StatusNotFound, again.Status)
	assert.Equal(t, http.StatusUnauthorized, colleague.Do(http.MethodGet, "/auth/v1/session", nil).Status)
}
