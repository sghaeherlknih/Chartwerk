package accounts

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/config"
	"backend/internal/logging"
	"backend/internal/security"
	"backend/internal/store"
	"backend/internal/testsupport"
	"backend/internal/testsupport/passkeytest"
)

// Synthetic test values - never real credentials.
const (
	testSetupCode   = "synthetic-setup-code-0123456789"
	adminPassword   = "admin password for tests"
	userPassword    = "user password for tests"
	changedPassword = "a brand new password value"
	testDevice      = "chrome/windows"
	testOrigin      = "http://localhost:3000"
)

// testPasskeys binds the test service to the address the virtual devices answer for.
var testPasskeys = config.PasskeyConfig{RelyingPartyID: "localhost", Origins: []string{testOrigin}, DisplayName: "Chartwerk"}

// testService bundles a service on a fresh database with a controllable clock and captured logs.
type testService struct {
	*Service
	logs  *bytes.Buffer
	clock *time.Time
	// devices holds one virtual passkey device per account, as a phone would.
	devices map[string]*passkeytest.Authenticator
}

func newTestService(t *testing.T, setupCode string) testService {
	t.Helper()
	pool, _ := testsupport.NewMigratedPool(t)
	logs := &bytes.Buffer{}
	clock := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	service, err := NewService(store.New(pool), security.NewPasswordHasher(), setupCode, testPasskeys, logging.New(logs, slog.LevelDebug))
	require.NoError(t, err)
	service.now = func() time.Time { return clock }
	return testService{Service: service, logs: logs, clock: &clock, devices: map[string]*passkeytest.Authenticator{}}
}

func (ts testService) advance(d time.Duration) {
	*ts.clock = ts.clock.Add(d)
}

// withAdmin completes setup and returns the administrator's session.
func (ts testService) withAdmin(t *testing.T) IssuedSession {
	t.Helper()
	issued, err := ts.Setup(context.Background(), testSetupCode, "admin", adminPassword, testDevice)
	require.NoError(t, err)
	return issued
}

// withUser lets the administrator create a regular account and returns it.
func (ts testService) withUser(t *testing.T, admin security.Principal, username string) store.User {
	t.Helper()
	user, err := ts.CreateUser(context.Background(), admin, username, userPassword, security.RoleUser)
	require.NoError(t, err)
	return user
}

func TestSetupStatus(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)

	status, err := ts.SetupStatus(ctx)
	require.NoError(t, err)
	assert.Equal(t, SetupStatus{Required: true, Enabled: true}, status)

	ts.withAdmin(t)
	status, err = ts.SetupStatus(ctx)
	require.NoError(t, err)
	assert.Equal(t, SetupStatus{Required: false, Enabled: true}, status)

	disabled := newTestService(t, "")
	status, err = disabled.SetupStatus(ctx)
	require.NoError(t, err)
	assert.False(t, status.Enabled)
}

func TestSetupCreatesASignedInAdministrator(t *testing.T) {
	ts := newTestService(t, testSetupCode)

	issued := ts.withAdmin(t)

	assert.Equal(t, security.RoleAdmin, issued.Principal.Role)
	assert.False(t, issued.Principal.MustChangePassword)
	assert.NotEmpty(t, issued.Token)
	assert.Equal(t, security.CSRFTokenFor(issued.Token), issued.Principal.CSRFToken)
	assert.Contains(t, ts.logs.String(), "auth.setup_completed")

	admin, err := ts.store.Queries().GetUserByID(context.Background(), issued.Principal.UserID)
	require.NoError(t, err)
	require.NotNil(t, admin.LastLoginAt, "setup signs the administrator in and records it")
	assert.True(t, admin.LastLoginAt.Equal(*ts.clock))
}

func TestSetupRefusesWithoutCodeWrongCodeOrExistingUsers(t *testing.T) {
	ctx := context.Background()

	_, err := newTestService(t, "").Setup(ctx, "", "admin", adminPassword, testDevice)
	assert.ErrorIs(t, err, ErrSetupDisabled, "setup must be impossible without a configured code")

	ts := newTestService(t, testSetupCode)
	_, err = ts.Setup(ctx, "wrong-code", "admin", adminPassword, testDevice)
	assert.ErrorIs(t, err, ErrSetupCodeInvalid)
	assert.Contains(t, ts.logs.String(), "auth.setup_rejected")
	assert.NotContains(t, ts.logs.String(), "wrong-code", "submitted codes must not be logged")

	ts.withAdmin(t)
	_, err = ts.Setup(ctx, testSetupCode, "second", adminPassword, testDevice)
	assert.ErrorIs(t, err, ErrSetupCompleted, "setup works only once")
}

func TestConcurrentSetupCreatesExactlyOneAdministrator(t *testing.T) {
	ts := newTestService(t, testSetupCode)
	const attempts = 4
	var wg sync.WaitGroup
	errs := make([]error, attempts)
	for i := range attempts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = ts.Setup(context.Background(), testSetupCode, "admin"+string(rune('a'+i)), adminPassword, testDevice)
		}()
	}
	wg.Wait()

	succeeded := 0
	for _, err := range errs {
		if err == nil {
			succeeded++
			continue
		}
		assert.ErrorIs(t, err, ErrSetupCompleted)
	}
	assert.Equal(t, 1, succeeded)
	count, err := ts.store.Queries().CountUsers(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

func TestLoginFailuresAreIndistinguishable(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	admin := ts.withAdmin(t)
	disabled := ts.withUser(t, admin.Principal, "disabled-user")
	disable := true
	_, err := ts.UpdateUser(ctx, admin.Principal, disabled.ID, UserPatch{Disabled: &disable})
	require.NoError(t, err)

	_, unknownErr := ts.Login(ctx, "nobody", adminPassword, testDevice)
	_, wrongErr := ts.Login(ctx, "admin", "not the password", testDevice)
	_, disabledErr := ts.Login(ctx, "disabled-user", userPassword, testDevice)

	assert.ErrorIs(t, unknownErr, ErrInvalidCredentials)
	assert.ErrorIs(t, wrongErr, ErrInvalidCredentials)
	assert.ErrorIs(t, disabledErr, ErrInvalidCredentials)
	for _, reason := range []string{"unknown_user", "wrong_password", "account_disabled"} {
		assert.Contains(t, ts.logs.String(), reason)
	}
	assert.NotContains(t, ts.logs.String(), "nobody", "usernames are PII and must not be logged")
	assert.NotContains(t, ts.logs.String(), "not the password")
}

func TestLoginStartsASessionAndRecordsTheTime(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	ts.confirm(t, ts.withAdmin(t))

	issued, err := ts.Login(ctx, "admin", adminPassword, testDevice)

	require.NoError(t, err)
	assert.Equal(t, ts.clock.Add(PasswordStepTimeout), issued.ExpiresAt, "the password opens only the short second-step session")
	assert.False(t, issued.Principal.Verified)
	assert.True(t, issued.Principal.HasPasskey, "the administrator enrolled a passkey at setup")
	principal, err := ts.Authenticate(ctx, issued.Token)
	require.NoError(t, err)
	assert.Equal(t, issued.Principal, principal)
	user, err := ts.store.Queries().GetUserByUsername(ctx, "admin")
	require.NoError(t, err)
	require.NotNil(t, user.LastLoginAt)
	assert.True(t, user.LastLoginAt.Equal(*ts.clock))
}

func TestAuthenticateRejectsUnknownTokens(t *testing.T) {
	ts := newTestService(t, testSetupCode)

	_, err := ts.Authenticate(context.Background(), security.NewSessionToken())

	assert.ErrorIs(t, err, security.ErrSessionNotFound)
}

func TestSessionsExpireWhenIdleAndAfterTheAbsoluteLimit(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	issued := ts.confirm(t, ts.withAdmin(t))

	ts.advance(SessionIdleTimeout - time.Minute)
	_, err := ts.Authenticate(ctx, issued.Token)
	require.NoError(t, err, "still within the idle window; this use extends it")

	ts.advance(SessionIdleTimeout - time.Minute)
	_, err = ts.Authenticate(ctx, issued.Token)
	require.NoError(t, err, "the previous use extended the idle expiry")

	ts.advance(SessionIdleTimeout + time.Minute)
	_, err = ts.Authenticate(ctx, issued.Token)
	assert.ErrorIs(t, err, security.ErrSessionNotFound, "unused for longer than the idle timeout")

	login, err := ts.Login(ctx, "admin", adminPassword, testDevice)
	require.NoError(t, err)
	fresh := ts.confirm(t, login)
	for elapsed := time.Duration(0); elapsed < SessionAbsoluteTimeout; elapsed += 6 * 24 * time.Hour {
		ts.advance(6 * 24 * time.Hour)
		if _, err = ts.Authenticate(ctx, fresh.Token); err != nil {
			break
		}
	}
	assert.ErrorIs(t, err, security.ErrSessionNotFound, "regular use never extends past the absolute limit")
}

func TestLogoutAndRevokeTokenEndTheSession(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	first := ts.withAdmin(t)
	second, err := ts.Login(ctx, "admin", adminPassword, testDevice)
	require.NoError(t, err)

	require.NoError(t, ts.Logout(ctx, first.Principal))
	require.NoError(t, ts.RevokeToken(ctx, second.Token))

	_, err = ts.Authenticate(ctx, first.Token)
	assert.ErrorIs(t, err, security.ErrSessionNotFound)
	_, err = ts.Authenticate(ctx, second.Token)
	assert.ErrorIs(t, err, security.ErrSessionNotFound)
}

func TestNewUsersMustChangeTheirStartPassword(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	admin := ts.withAdmin(t)
	ts.withUser(t, admin.Principal, "colleague")

	issued, err := ts.Login(ctx, "colleague", userPassword, testDevice)
	require.NoError(t, err)
	assert.True(t, issued.Principal.MustChangePassword)

	_, err = ts.ChangePassword(ctx, issued.Principal, userPassword, userPassword, testDevice)
	assert.ErrorIs(t, err, ErrPasswordUnchanged, "the start password cannot be kept")

	changed, err := ts.ChangePassword(ctx, issued.Principal, userPassword, changedPassword, testDevice)
	require.NoError(t, err)
	assert.False(t, changed.Principal.MustChangePassword)

	_, err = ts.Authenticate(ctx, issued.Token)
	assert.ErrorIs(t, err, security.ErrSessionNotFound, "changing the password ends the old sessions")
	_, err = ts.Authenticate(ctx, changed.Token)
	assert.NoError(t, err, "the caller continues with a fresh session")

	_, err = ts.Login(ctx, "colleague", userPassword, testDevice)
	assert.ErrorIs(t, err, ErrInvalidCredentials)
	_, err = ts.Login(ctx, "colleague", changedPassword, testDevice)
	assert.NoError(t, err)
}

func TestChangePasswordRequiresTheCurrentPassword(t *testing.T) {
	ts := newTestService(t, testSetupCode)
	admin := ts.withAdmin(t)

	_, err := ts.ChangePassword(context.Background(), admin.Principal, "wrong current", changedPassword, testDevice)

	assert.ErrorIs(t, err, ErrWrongCurrentPassword)
	assert.Contains(t, ts.logs.String(), "auth.password_change_rejected")
}

func TestCreateUserRejectsTakenNames(t *testing.T) {
	ts := newTestService(t, testSetupCode)
	admin := ts.withAdmin(t)

	_, err := ts.CreateUser(context.Background(), admin.Principal, "admin", userPassword, security.RoleUser)

	assert.ErrorIs(t, err, ErrUsernameTaken)
}

func TestAdministratorsCannotLockThemselvesOut(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	admin := ts.withAdmin(t)
	demote := security.RoleUser
	disable := true

	_, err := ts.UpdateUser(ctx, admin.Principal, admin.Principal.UserID, UserPatch{Role: &demote})
	assert.ErrorIs(t, err, ErrSelfModification)
	_, err = ts.UpdateUser(ctx, admin.Principal, admin.Principal.UserID, UserPatch{Disabled: &disable})
	assert.ErrorIs(t, err, ErrSelfModification)
	assert.ErrorIs(t, ts.DeleteUser(ctx, admin.Principal, admin.Principal.UserID), ErrSelfModification)
	assert.ErrorIs(t, ts.ResetPassword(ctx, admin.Principal, admin.Principal.UserID, changedPassword), ErrSelfModification)
}

func TestTheLastActiveAdministratorStaysInPlace(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	admin := ts.withAdmin(t)
	second := ts.withUser(t, admin.Principal, "second-admin")
	promote := security.RoleAdmin
	demote := security.RoleUser
	disable := true
	_, err := ts.UpdateUser(ctx, admin.Principal, second.ID, UserPatch{Role: &promote})
	require.NoError(t, err)
	secondPrincipal := security.Principal{UserID: second.ID, Role: security.RoleAdmin}

	// With two administrators, one may demote the other ...
	_, err = ts.UpdateUser(ctx, secondPrincipal, admin.Principal.UserID, UserPatch{Disabled: &disable})
	require.NoError(t, err)
	// ... but now "second-admin" is the last active one and cannot be removed by anybody.
	_, err = ts.UpdateUser(ctx, admin.Principal, second.ID, UserPatch{Role: &demote})
	assert.ErrorIs(t, err, ErrLastAdministrator)
	assert.ErrorIs(t, ts.DeleteUser(ctx, admin.Principal, second.ID), ErrLastAdministrator)
}

func TestDisablingAUserEndsTheirSessionsAndEnablingRestoresSignIn(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	admin := ts.withAdmin(t)
	user := ts.withUser(t, admin.Principal, "colleague")
	session, err := ts.Login(ctx, "colleague", userPassword, testDevice)
	require.NoError(t, err)
	disable, enable := true, false

	disabled, err := ts.UpdateUser(ctx, admin.Principal, user.ID, UserPatch{Disabled: &disable})
	require.NoError(t, err)
	assert.NotNil(t, disabled.DisabledAt)
	_, err = ts.Authenticate(ctx, session.Token)
	assert.ErrorIs(t, err, security.ErrSessionNotFound)

	enabled, err := ts.UpdateUser(ctx, admin.Principal, user.ID, UserPatch{Disabled: &enable})
	require.NoError(t, err)
	assert.Nil(t, enabled.DisabledAt)
	_, err = ts.Login(ctx, "colleague", userPassword, testDevice)
	assert.NoError(t, err)
	assert.Contains(t, ts.logs.String(), "users.updated")
}

func TestResetPasswordForcesAChangeAndEndsSessions(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	admin := ts.withAdmin(t)
	user := ts.withUser(t, admin.Principal, "colleague")
	session, err := ts.Login(ctx, "colleague", userPassword, testDevice)
	require.NoError(t, err)

	require.NoError(t, ts.ResetPassword(ctx, admin.Principal, user.ID, changedPassword))

	_, err = ts.Authenticate(ctx, session.Token)
	assert.ErrorIs(t, err, security.ErrSessionNotFound)
	issued, err := ts.Login(ctx, "colleague", changedPassword, testDevice)
	require.NoError(t, err)
	assert.True(t, issued.Principal.MustChangePassword)
	assert.NotContains(t, ts.logs.String(), changedPassword)
}

func TestAdminOperationsOnUnknownUsers(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	admin := ts.withAdmin(t)
	unknownID := "00000000-0000-4000-8000-000000000000"
	disable := true

	_, err := ts.UpdateUser(ctx, admin.Principal, unknownID, UserPatch{Disabled: &disable})
	assert.ErrorIs(t, err, ErrUserNotFound)
	assert.ErrorIs(t, ts.ResetPassword(ctx, admin.Principal, unknownID, changedPassword), ErrUserNotFound)
	assert.ErrorIs(t, ts.DeleteUser(ctx, admin.Principal, unknownID), ErrUserNotFound)
}

func TestDeleteUserRemovesTheAccountAndItsSessions(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	admin := ts.withAdmin(t)
	user := ts.withUser(t, admin.Principal, "colleague")
	session, err := ts.Login(ctx, "colleague", userPassword, testDevice)
	require.NoError(t, err)

	require.NoError(t, ts.DeleteUser(ctx, admin.Principal, user.ID))

	_, err = ts.Authenticate(ctx, session.Token)
	assert.ErrorIs(t, err, security.ErrSessionNotFound)
	_, err = ts.Login(ctx, "colleague", userPassword, testDevice)
	assert.ErrorIs(t, err, ErrInvalidCredentials)
}

func TestCleanupRemovesOnlyExpiredSessions(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	old := ts.withAdmin(t)
	ts.advance(SessionIdleTimeout + time.Hour)
	current, err := ts.Login(ctx, "admin", adminPassword, testDevice)
	require.NoError(t, err)

	removed, err := ts.CleanupExpiredSessions(ctx)

	require.NoError(t, err)
	assert.EqualValues(t, 1, removed)
	_, err = ts.Authenticate(ctx, current.Token)
	assert.NoError(t, err)
	_, err = ts.Authenticate(ctx, old.Token)
	assert.ErrorIs(t, err, security.ErrSessionNotFound)
}

func TestRunSessionCleanupStopsWithItsContext(t *testing.T) {
	ts := newTestService(t, testSetupCode)
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})

	go func() {
		ts.RunSessionCleanup(ctx, time.Millisecond)
		close(finished)
	}()
	cancel()

	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("cleanup loop did not stop after its context was cancelled")
	}
}

func TestTokensNeverAppearInLogs(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	issued := ts.withAdmin(t)
	_, _ = ts.Authenticate(ctx, issued.Token)
	_ = ts.Logout(ctx, issued.Principal)

	assert.NotContains(t, ts.logs.String(), issued.Token)
	assert.NotContains(t, ts.logs.String(), issued.Principal.CSRFToken)
	assert.False(t, strings.Contains(ts.logs.String(), testSetupCode), "the setup code must not be logged")
}
