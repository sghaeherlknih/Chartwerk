package accounts

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/security"
	"backend/internal/testsupport/passkeytest"
)

var recoveryCodeShape = regexp.MustCompile(`^[A-Z2-7]{4}-[A-Z2-7]{4}-[A-Z2-7]{4}-[A-Z2-7]{4}$`)

// device returns the account's virtual passkey device, creating it on first use.
func (ts testService) device(t *testing.T, userID string) *passkeytest.Authenticator {
	t.Helper()
	if device, ok := ts.devices[userID]; ok {
		return device
	}
	device, err := passkeytest.New(testPasskeys.RelyingPartyID, testOrigin)
	require.NoError(t, err)
	ts.devices[userID] = device
	return device
}

// confirm completes the second step of a password-step session: it enrolls the account's first
// passkey, or confirms with the account's device.
func (ts testService) confirm(t *testing.T, issued IssuedSession) IssuedSession {
	t.Helper()
	if !issued.Principal.HasPasskey {
		return ts.enroll(t, issued.Principal).Session
	}
	return ts.verify(t, issued.Principal, ts.device(t, issued.Principal.UserID))
}

func (ts testService) enroll(t *testing.T, principal security.Principal) Enrollment {
	t.Helper()
	ctx := context.Background()
	options, err := ts.BeginPasskeyEnrollment(ctx, principal)
	require.NoError(t, err)
	enrollment, err := ts.FinishPasskeyEnrollment(ctx, principal, registration(t, ts.device(t, principal.UserID), options), testDevice)
	require.NoError(t, err)
	return enrollment
}

func (ts testService) verify(t *testing.T, principal security.Principal, device *passkeytest.Authenticator) IssuedSession {
	t.Helper()
	issued, err := ts.tryVerify(t, principal, device)
	require.NoError(t, err)
	return issued
}

func (ts testService) tryVerify(t *testing.T, principal security.Principal, device *passkeytest.Authenticator) (IssuedSession, error) {
	t.Helper()
	ctx := context.Background()
	options, err := ts.BeginPasskeyVerification(ctx, principal)
	require.NoError(t, err)
	return ts.FinishPasskeyVerification(ctx, principal, assertion(t, device, options), testDevice)
}

// login signs in with the password and returns the password-step session.
func (ts testService) login(t *testing.T, username, password string) IssuedSession {
	t.Helper()
	issued, err := ts.Login(context.Background(), username, password, testDevice)
	require.NoError(t, err)
	return issued
}

func registration(t *testing.T, device *passkeytest.Authenticator, options *protocol.CredentialCreation) *protocol.ParsedCredentialCreationData {
	t.Helper()
	optionsJSON, err := json.Marshal(options)
	require.NoError(t, err)
	answer, err := device.Register(optionsJSON)
	require.NoError(t, err)
	parsed, err := protocol.ParseCredentialCreationResponseBytes(answer)
	require.NoError(t, err)
	return parsed
}

func assertion(t *testing.T, device *passkeytest.Authenticator, options *protocol.CredentialAssertion) *protocol.ParsedCredentialAssertionData {
	t.Helper()
	optionsJSON, err := json.Marshal(options)
	require.NoError(t, err)
	answer, err := device.Assert(optionsJSON)
	require.NoError(t, err)
	parsed, err := protocol.ParseCredentialRequestResponseBytes(answer)
	require.NoError(t, err)
	return parsed
}

func TestThePasswordOpensOnlyAShortSecondStepSession(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	admin := ts.withAdmin(t)

	assert.False(t, admin.Principal.Verified, "setup proves the password only")
	assert.False(t, admin.Principal.HasPasskey)
	assert.Equal(t, ts.clock.Add(PasswordStepTimeout), admin.ExpiresAt)

	ts.advance(PasswordStepTimeout + time.Second)
	_, err := ts.Authenticate(ctx, admin.Token)
	assert.ErrorIs(t, err, security.ErrSessionNotFound, "an unfinished sign-in ends after the password-step timeout")
}

func TestEnrollingTheFirstPasskeyCompletesTheSignIn(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	admin := ts.withAdmin(t)

	enrollment := ts.enroll(t, admin.Principal)

	assert.True(t, enrollment.Session.Principal.Verified)
	assert.True(t, enrollment.Session.Principal.HasPasskey)
	assert.Equal(t, ts.clock.Add(SessionAbsoluteTimeout), enrollment.Session.ExpiresAt)
	assert.NotEqual(t, admin.Token, enrollment.Session.Token, "passing the step replaces the session token")
	assert.NotEqual(t, admin.Principal.CSRFToken, enrollment.Session.Principal.CSRFToken)
	_, err := ts.Authenticate(ctx, admin.Token)
	assert.ErrorIs(t, err, security.ErrSessionNotFound, "the password-step session is gone")
	principal, err := ts.Authenticate(ctx, enrollment.Session.Token)
	require.NoError(t, err)
	assert.True(t, principal.Verified)

	require.Len(t, enrollment.RecoveryCodes, recoveryCodeCount)
	for _, code := range enrollment.RecoveryCodes {
		assert.Regexp(t, recoveryCodeShape, code)
		assert.NotContains(t, ts.logs.String(), code, "recovery codes must never be logged")
	}
	assert.Contains(t, ts.logs.String(), eventPasskeyEnrolled)
	unused, err := ts.RecoveryCodeStatus(ctx, principal)
	require.NoError(t, err)
	assert.Equal(t, recoveryCodeCount, unused)
}

func TestAFirstPasskeyCanBeEnrolledOnlyWhileTheAccountHasNone(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	full := ts.confirm(t, ts.withAdmin(t))
	ts.withUser(t, full.Principal, "colleague")

	// Someone who knows only the password cannot add their own passkey to skip the step.
	_, err := ts.BeginPasskeyEnrollment(ctx, ts.login(t, "admin", adminPassword).Principal)
	assert.ErrorIs(t, err, ErrPasskeyAlreadyEnrolled)

	_, err = ts.BeginPasskeyVerification(ctx, ts.login(t, "colleague", userPassword).Principal)
	assert.ErrorIs(t, err, ErrPasskeyNotEnrolled)

	_, err = ts.BeginPasskeyEnrollment(ctx, full.Principal)
	assert.ErrorIs(t, err, ErrSecondFactorCompleted, "a complete session has nothing left to enroll")
	_, err = ts.BeginPasskeyVerification(ctx, full.Principal)
	assert.ErrorIs(t, err, ErrSecondFactorCompleted)
}

func TestTheEnrolledPasskeyConfirmsLaterSignIns(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	ts.confirm(t, ts.withAdmin(t))

	pending := ts.login(t, "admin", adminPassword)
	assert.True(t, pending.Principal.HasPasskey)
	verified := ts.verify(t, pending.Principal, ts.device(t, pending.Principal.UserID))

	assert.True(t, verified.Principal.Verified)
	_, err := ts.Authenticate(ctx, pending.Token)
	assert.ErrorIs(t, err, security.ErrSessionNotFound)
	passkeys, err := ts.ListPasskeys(ctx, verified.Principal)
	require.NoError(t, err)
	require.Len(t, passkeys, 1)
	require.NotNil(t, passkeys[0].LastUsedAt, "the use is recorded")
	assert.Contains(t, ts.logs.String(), eventSecondFactorPassed)
}

func TestForeignDevicesOriginsAndReplaysAreRejected(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	admin := ts.confirm(t, ts.withAdmin(t))
	device := ts.device(t, admin.Principal.UserID)

	stranger, err := passkeytest.New(testPasskeys.RelyingPartyID, testOrigin)
	require.NoError(t, err)
	_, err = ts.tryVerify(t, ts.login(t, "admin", adminPassword).Principal, stranger)
	assert.ErrorIs(t, err, ErrPasskeyInvalid, "a key that is not enrolled for the account")

	_, err = ts.tryVerify(t, ts.login(t, "admin", adminPassword).Principal, device.WithOrigin("https://evil.example"))
	assert.ErrorIs(t, err, ErrPasskeyInvalid, "an answer produced for another site")

	pending := ts.login(t, "admin", adminPassword)
	options, err := ts.BeginPasskeyVerification(ctx, pending.Principal)
	require.NoError(t, err)
	answer := assertion(t, device, options)
	_, err = ts.FinishPasskeyVerification(ctx, pending.Principal, answer, testDevice)
	require.NoError(t, err)

	replayed := ts.login(t, "admin", adminPassword)
	_, err = ts.FinishPasskeyVerification(ctx, replayed.Principal, answer, testDevice)
	assert.ErrorIs(t, err, ErrPasskeyInvalid, "an answer without a pending challenge of this session")
	assert.Contains(t, ts.logs.String(), "no_pending_ceremony")
	assert.NotContains(t, ts.logs.String(), "evil.example", "the library's detail texts are not logged")
}

func TestASignatureCounterThatDoesNotRiseIsRefusedAsACopiedKey(t *testing.T) {
	ts := newTestService(t, testSetupCode)
	admin := ts.confirm(t, ts.withAdmin(t))
	device := ts.device(t, admin.Principal.UserID)
	ts.verify(t, ts.login(t, "admin", adminPassword).Principal, device)

	device.FreezeCounter = true
	_, err := ts.tryVerify(t, ts.login(t, "admin", adminPassword).Principal, device)

	assert.ErrorIs(t, err, ErrPasskeyInvalid)
	assert.Contains(t, ts.logs.String(), eventPasskeyCloneWarning)
}

func TestRecoveryCodesWorkOnceAndCanBeRenewed(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	enrollment := ts.enroll(t, ts.withAdmin(t).Principal)
	code := enrollment.RecoveryCodes[0]

	typed := strings.ToLower(strings.ReplaceAll(code, "-", " "))
	issued, err := ts.RedeemRecoveryCode(ctx, ts.login(t, "admin", adminPassword).Principal, typed, testDevice)
	require.NoError(t, err, "case, spaces and dashes do not matter")
	assert.True(t, issued.Principal.Verified)
	assert.Contains(t, ts.logs.String(), eventRecoveryCodeUsed)

	_, err = ts.RedeemRecoveryCode(ctx, ts.login(t, "admin", adminPassword).Principal, code, testDevice)
	assert.ErrorIs(t, err, ErrRecoveryCodeInvalid, "a used code never works again")
	_, err = ts.RedeemRecoveryCode(ctx, ts.login(t, "admin", adminPassword).Principal, "not a code", testDevice)
	assert.ErrorIs(t, err, ErrRecoveryCodeInvalid)
	_, err = ts.RedeemRecoveryCode(ctx, issued.Principal, enrollment.RecoveryCodes[1], testDevice)
	assert.ErrorIs(t, err, ErrSecondFactorCompleted)

	unused, err := ts.RecoveryCodeStatus(ctx, issued.Principal)
	require.NoError(t, err)
	assert.Equal(t, recoveryCodeCount-1, unused)

	renewed, err := ts.RenewRecoveryCodes(ctx, issued.Principal)
	require.NoError(t, err)
	require.Len(t, renewed, recoveryCodeCount)
	_, err = ts.RedeemRecoveryCode(ctx, ts.login(t, "admin", adminPassword).Principal, enrollment.RecoveryCodes[1], testDevice)
	assert.ErrorIs(t, err, ErrRecoveryCodeInvalid, "renewing invalidates the old codes")
	_, err = ts.RedeemRecoveryCode(ctx, ts.login(t, "admin", adminPassword).Principal, renewed[0], testDevice)
	assert.NoError(t, err)
	for _, value := range append(renewed, enrollment.RecoveryCodes...) {
		assert.NotContains(t, ts.logs.String(), value)
	}
}

func TestFurtherPasskeysCanBeAddedRenamedAndRemovedButNotTheLast(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	admin := ts.confirm(t, ts.withAdmin(t)).Principal
	colleague := ts.confirm(t, ts.login(t, ts.withUser(t, admin, "colleague").Username, userPassword)).Principal

	second, err := passkeytest.New(testPasskeys.RelyingPartyID, testOrigin)
	require.NoError(t, err)
	options, err := ts.BeginPasskeyAddition(ctx, admin, "  YubiKey  ")
	require.NoError(t, err)
	added, err := ts.FinishPasskeyAddition(ctx, admin, registration(t, second, options))
	require.NoError(t, err)
	assert.Equal(t, "YubiKey", added.Name)
	assert.Contains(t, ts.logs.String(), eventPasskeyAdded)

	// The browser is asked to skip known devices; the database refuses a repeat in any case.
	options, err = ts.BeginPasskeyAddition(ctx, admin, "")
	require.NoError(t, err)
	_, err = ts.FinishPasskeyAddition(ctx, admin, registration(t, second, options))
	assert.ErrorIs(t, err, ErrPasskeyAlreadyRegistered)

	_, err = ts.BeginPasskeyAddition(ctx, admin, strings.Repeat("x", MaxPasskeyNameLength+1))
	assert.ErrorIs(t, err, ErrPasskeyNameInvalid)

	renamed, err := ts.RenamePasskey(ctx, admin, added.ID, "Schlüsselbund")
	require.NoError(t, err)
	assert.Equal(t, "Schlüsselbund", renamed.Name)

	// Nobody reaches the passkeys of another account, whatever id they send.
	_, err = ts.RenamePasskey(ctx, colleague, added.ID, "mine now")
	assert.ErrorIs(t, err, ErrPasskeyNotFound)
	assert.ErrorIs(t, ts.DeletePasskey(ctx, colleague, added.ID), ErrPasskeyNotFound)

	require.NoError(t, ts.DeletePasskey(ctx, admin, added.ID))
	passkeys, err := ts.ListPasskeys(ctx, admin)
	require.NoError(t, err)
	require.Len(t, passkeys, 1)
	assert.ErrorIs(t, ts.DeletePasskey(ctx, admin, passkeys[0].ID), ErrLastPasskey,
		"the last passkey stays, or the account would lose its second step")
	assert.ErrorIs(t, ts.DeletePasskey(ctx, admin, added.ID), ErrPasskeyNotFound)
}

func TestAnAccountHoldsAtMostTheMaximumNumberOfPasskeys(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	admin := ts.confirm(t, ts.withAdmin(t)).Principal

	for range MaxPasskeysPerUser - 1 {
		device, err := passkeytest.New(testPasskeys.RelyingPartyID, testOrigin)
		require.NoError(t, err)
		options, err := ts.BeginPasskeyAddition(ctx, admin, "")
		require.NoError(t, err)
		_, err = ts.FinishPasskeyAddition(ctx, admin, registration(t, device, options))
		require.NoError(t, err)
	}

	_, err := ts.BeginPasskeyAddition(ctx, admin, "")
	assert.ErrorIs(t, err, ErrPasskeyLimit)
}

func TestUsersSeeAndEndTheirOwnSessionsOnly(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	current := ts.confirm(t, ts.withAdmin(t))
	other := ts.confirm(t, ts.login(t, "admin", adminPassword))
	pending := ts.login(t, "admin", adminPassword)
	colleague := ts.confirm(t, ts.login(t, ts.withUser(t, current.Principal, "colleague").Username, userPassword))

	sessions, err := ts.ListSessions(ctx, current.Principal)
	require.NoError(t, err)
	require.Len(t, sessions, 3)
	byID := map[string]SessionView{}
	for _, session := range sessions {
		byID[session.ID] = session
		assert.Equal(t, testDevice, session.Device)
	}
	assert.True(t, byID[current.Principal.SessionID].Current)
	assert.True(t, byID[other.Principal.SessionID].Verified)
	assert.False(t, byID[pending.Principal.SessionID].Verified, "an unfinished sign-in shows as such")

	assert.ErrorIs(t, ts.RevokeSession(ctx, current.Principal, current.Principal.SessionID), ErrSessionNotFound,
		"the current session ends with sign-out")
	assert.ErrorIs(t, ts.RevokeSession(ctx, current.Principal, colleague.Principal.SessionID), ErrSessionNotFound,
		"another account's session is out of reach")
	_, err = ts.Authenticate(ctx, colleague.Token)
	require.NoError(t, err)

	require.NoError(t, ts.RevokeSession(ctx, current.Principal, other.Principal.SessionID))
	_, err = ts.Authenticate(ctx, other.Token)
	assert.ErrorIs(t, err, security.ErrSessionNotFound)

	revoked, err := ts.RevokeOtherSessions(ctx, current.Principal)
	require.NoError(t, err)
	assert.Equal(t, int64(1), revoked)
	_, err = ts.Authenticate(ctx, current.Token)
	assert.NoError(t, err, "the current session stays")
	_, err = ts.Authenticate(ctx, colleague.Token)
	assert.NoError(t, err)
}

func TestAdministratorsResetThePasskeysOfOthersOnly(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	admin := ts.confirm(t, ts.withAdmin(t)).Principal
	colleague := ts.withUser(t, admin, "colleague")
	session := ts.confirm(t, ts.login(t, "colleague", userPassword))

	counts, err := ts.PasskeyCounts(ctx, []string{admin.UserID, colleague.ID})
	require.NoError(t, err)
	assert.Equal(t, map[string]int{admin.UserID: 1, colleague.ID: 1}, counts)

	require.NoError(t, ts.ResetPasskeys(ctx, admin, colleague.ID))

	_, err = ts.Authenticate(ctx, session.Token)
	assert.ErrorIs(t, err, security.ErrSessionNotFound, "the reset ends the account's sessions")
	unused, err := ts.store.Queries().CountUnusedRecoveryCodes(ctx, colleague.ID)
	require.NoError(t, err)
	assert.Zero(t, unused, "and its recovery codes")
	pending := ts.login(t, "colleague", userPassword)
	assert.False(t, pending.Principal.HasPasskey)
	delete(ts.devices, colleague.ID)
	assert.True(t, ts.confirm(t, pending).Principal.Verified, "the user enrolls a new passkey")
	assert.Contains(t, ts.logs.String(), eventUserPasskeysReset)

	assert.ErrorIs(t, ts.ResetPasskeys(ctx, admin, admin.UserID), ErrSelfModification)
	assert.ErrorIs(t, ts.ResetPasskeys(ctx, admin, "00000000-0000-0000-0000-000000000000"), ErrUserNotFound)
}

func TestChangingThePasswordKeepsTheSignInLevel(t *testing.T) {
	ctx := context.Background()
	ts := newTestService(t, testSetupCode)
	admin := ts.confirm(t, ts.withAdmin(t))

	changed, err := ts.ChangePassword(ctx, admin.Principal, adminPassword, changedPassword, testDevice)

	require.NoError(t, err)
	assert.True(t, changed.Principal.Verified, "a complete session stays complete")
	assert.True(t, changed.Principal.HasPasskey)
}

func TestRecoveryCodeNormalisation(t *testing.T) {
	for typed, expected := range map[string]string{
		"ABCD-EFGH-2345-67AB":   "ABCDEFGH234567AB",
		" abcd efgh 2345 67ab ": "ABCDEFGH234567AB",
		"0BCD-1FGH-2345-67AB":   "OBCDIFGH234567AB",
	} {
		normalized, ok := normalizeRecoveryCode(typed)
		assert.True(t, ok, typed)
		assert.Equal(t, expected, normalized)
	}
	for _, typed := range []string{"", "ABCD", "ABCD-EFGH-2345-67A8", "ABCD-EFGH-2345-67AB-CDEF", strings.Repeat("A", 100)} {
		_, ok := normalizeRecoveryCode(typed)
		assert.False(t, ok, typed)
	}
}

func TestDescribeDevice(t *testing.T) {
	for userAgent, expected := range map[string]string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0 Safari/537.36":               "chrome/windows",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0 Safari/537.36 Edg/142.0":     "edge/windows",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 19_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.0 Safari/604.1": "safari/ios",
		"Mozilla/5.0 (Linux; Android 16) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0 Mobile Safari/537.36":                  "chrome/android",
		"": "other/other",
	} {
		assert.Equal(t, expected, DescribeDevice(userAgent), userAgent)
	}
}
