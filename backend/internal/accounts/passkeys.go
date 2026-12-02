package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"backend/internal/config"
	"backend/internal/security"
	"backend/internal/store"
)

// The second sign-in step, taken over from the BTCTracker and adapted to Chartwerk's sessions.
//
// A correct password opens only a short session that reaches nothing but this step:
//
//   - Without a passkey the account enrolls its first one. That is allowed only while it has none:
//     otherwise someone who knows just the password could add their own passkey and skip the step.
//   - With a passkey the step is passed by proving possession of it, or with a one-time recovery
//     code when the device is lost.
//
// Passing the step replaces the session with a new one (new token, new CSRF token), as on every
// change of privilege.

// Limits and timings of the second step.
const (
	// PasswordStepTimeout is how long a session that proved only the password lives.
	PasswordStepTimeout = 10 * time.Minute
	// passkeyCeremonyTimeout is how long the browser and the user have to answer a prompt.
	passkeyCeremonyTimeout = 5 * time.Minute
	// MaxPasskeysPerUser bounds the passkeys of one account (several devices, a security key).
	MaxPasskeysPerUser = 10
	// MaxPasskeyNameLength bounds the name a user gives a passkey ("Handy", "YubiKey").
	MaxPasskeyNameLength = 64
	// maxListedSessions bounds the session list of one account.
	maxListedSessions = 50
)

// Kinds of pending ceremonies (database constraint sessions_ceremony_kind_valid).
const (
	ceremonyEnroll = "enroll"
	ceremonyVerify = "verify"
	ceremonyAdd    = "add"
)

// Errors of the second step and the passkey management. Handlers map them to API error codes.
var (
	ErrSecondFactorCompleted    = errors.New("the session has already passed the second sign-in step")
	ErrPasskeyAlreadyEnrolled   = errors.New("the account already has a passkey; confirm with it")
	ErrPasskeyNotEnrolled       = errors.New("the account has no passkey yet")
	ErrPasskeyInvalid           = errors.New("the passkey response was not accepted")
	ErrRecoveryCodeInvalid      = errors.New("the recovery code is wrong or already used")
	ErrPasskeyNotFound          = errors.New("passkey not found")
	ErrLastPasskey              = errors.New("the only passkey of an account cannot be removed")
	ErrPasskeyAlreadyRegistered = errors.New("this passkey is already registered")
	ErrPasskeyLimit             = errors.New("the account has the maximum number of passkeys")
	ErrSessionNotFound          = errors.New("session not found")
	ErrPasskeyNameInvalid       = errors.New("the passkey name is too long or contains control characters")
)

// Security events of the second step.
const (
	eventPasskeyEnrolled      = "auth.passkey_enrolled"
	eventPasskeyAdded         = "auth.passkey_added"
	eventPasskeyRemoved       = "auth.passkey_removed"
	eventPasskeyRejected      = "auth.passkey_rejected"
	eventPasskeyCloneWarning  = "auth.passkey_clone_warning"
	eventSecondFactorPassed   = "auth.second_factor_passed"
	eventRecoveryCodeUsed     = "auth.recovery_code_used"
	eventRecoveryCodeRejected = "auth.recovery_code_rejected"
	eventRecoveryCodesRenewed = "auth.recovery_codes_renewed"
	eventSessionRevoked       = "auth.session_revoked"
	eventOtherSessionsRevoked = "auth.other_sessions_revoked"
	eventUserPasskeysReset    = "users.passkeys_reset"
)

// Enrollment is the result of enrolling the first passkey. RecoveryCodes are secrets: they are
// returned exactly once, here, and exist nowhere else in readable form.
type Enrollment struct {
	Session       IssuedSession
	RecoveryCodes []string
}

// SessionView describes one active session of an account to its owner.
type SessionView struct {
	store.SessionInfo
	Current bool
}

// ceremonyRecord is what a session keeps of a started ceremony: the library's challenge data and,
// for an added passkey, the name chosen for it.
type ceremonyRecord struct {
	Data webauthn.SessionData `json:"data"`
	Name string               `json:"name,omitempty"`
}

// passkeyUser presents an account to the WebAuthn library.
type passkeyUser struct {
	id          string
	name        string
	credentials []webauthn.Credential
}

func (u passkeyUser) WebAuthnID() []byte                         { return []byte(u.id) }
func (u passkeyUser) WebAuthnName() string                       { return u.name }
func (u passkeyUser) WebAuthnDisplayName() string                { return u.name }
func (u passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

// newWebAuthn configures the WebAuthn library for the app's address.
func newWebAuthn(passkeys config.PasskeyConfig) (*webauthn.WebAuthn, error) {
	timeout := webauthn.TimeoutConfig{Enforce: true, Timeout: passkeyCeremonyTimeout, TimeoutUVD: passkeyCeremonyTimeout}
	instance, err := webauthn.New(&webauthn.Config{
		RPID:          passkeys.RelyingPartyID,
		RPDisplayName: passkeys.DisplayName,
		RPOrigins:     passkeys.Origins,
		// The app does not need to know the make of the authenticator.
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			// A passkey the device offers by itself is nicer to use, but a plain security key
			// must work too.
			ResidentKey: protocol.ResidentKeyRequirementPreferred,
			// The password is already the knowledge factor, so a security key without its own
			// PIN is acceptable as the second step.
			UserVerification: protocol.VerificationPreferred,
		},
		Timeouts: webauthn.TimeoutsConfig{Login: timeout, Registration: timeout},
	})
	if err != nil {
		return nil, fmt.Errorf("configure passkeys: %w", err)
	}
	return instance, nil
}

// BeginPasskeyEnrollment starts enrolling the first passkey of the account and returns the options
// the browser passes to the authenticator.
func (s *Service) BeginPasskeyEnrollment(ctx context.Context, principal security.Principal) (*protocol.CredentialCreation, error) {
	if principal.Verified {
		return nil, ErrSecondFactorCompleted
	}
	user, err := s.loadPasskeyUser(ctx, s.store.Queries(), principal.UserID)
	if err != nil {
		return nil, err
	}
	if len(user.credentials) > 0 {
		return nil, ErrPasskeyAlreadyEnrolled
	}
	options, data, err := s.webAuthn.BeginRegistration(user)
	if err != nil {
		return nil, fmt.Errorf("begin passkey enrollment: %w", err)
	}
	if err := s.storeCeremony(ctx, principal.SessionID, ceremonyEnroll, ceremonyRecord{Data: *data}); err != nil {
		return nil, err
	}
	return options, nil
}

// FinishPasskeyEnrollment verifies the authenticator's answer, stores the passkey together with
// fresh recovery codes and replaces the session with a fully signed-in one.
func (s *Service) FinishPasskeyEnrollment(ctx context.Context, principal security.Principal,
	response *protocol.ParsedCredentialCreationData, device string) (Enrollment, error) {
	if principal.Verified {
		return Enrollment{}, ErrSecondFactorCompleted
	}
	record, err := s.takeCeremony(ctx, principal.SessionID, ceremonyEnroll)
	if err != nil {
		return Enrollment{}, err
	}
	user, err := s.loadPasskeyUser(ctx, s.store.Queries(), principal.UserID)
	if err != nil {
		return Enrollment{}, err
	}
	credential, err := s.webAuthn.CreateCredential(user, record.Data, response)
	if err != nil {
		return Enrollment{}, s.rejectPasskey(ctx, principal.UserID, err)
	}
	encoded, err := json.Marshal(credential)
	if err != nil {
		return Enrollment{}, fmt.Errorf("encode passkey: %w", err)
	}

	codes, hashes := newRecoveryCodes()
	now := s.now() // the first passkey already completes this sign-in
	var enrollment Enrollment
	err = s.store.InTx(ctx, func(q *store.Queries) error {
		if err := q.LockUser(ctx, principal.UserID); err != nil {
			return mapUserError(err)
		}
		count, err := q.CountPasskeys(ctx, principal.UserID)
		if err != nil {
			return err
		}
		if count > 0 {
			// Another request enrolled a passkey in the meantime.
			return ErrPasskeyAlreadyEnrolled
		}
		err = q.InsertPasskey(ctx, store.NewPasskey{
			UserID: principal.UserID, CredentialID: credential.ID, Credential: encoded, LastUsedAt: &now,
		})
		if errors.Is(err, store.ErrConflict) {
			return ErrPasskeyAlreadyRegistered
		}
		if err != nil {
			return err
		}
		if err := q.ReplaceRecoveryCodes(ctx, principal.UserID, hashes); err != nil {
			return err
		}
		issued, err := s.completeSecondStep(ctx, q, principal, device)
		enrollment = Enrollment{Session: issued, RecoveryCodes: codes}
		return err
	})
	if err != nil {
		return Enrollment{}, err
	}
	s.logger.Info(ctx, eventPasskeyEnrolled, "first passkey enrolled", slog.String("user_id", principal.UserID))
	return enrollment, nil
}

// BeginPasskeyVerification starts the proof of possession and returns the options the browser
// passes to the authenticator.
func (s *Service) BeginPasskeyVerification(ctx context.Context, principal security.Principal) (*protocol.CredentialAssertion, error) {
	if principal.Verified {
		return nil, ErrSecondFactorCompleted
	}
	user, err := s.loadPasskeyUser(ctx, s.store.Queries(), principal.UserID)
	if err != nil {
		return nil, err
	}
	if len(user.credentials) == 0 {
		return nil, ErrPasskeyNotEnrolled
	}
	options, data, err := s.webAuthn.BeginLogin(user)
	if err != nil {
		return nil, fmt.Errorf("begin passkey verification: %w", err)
	}
	if err := s.storeCeremony(ctx, principal.SessionID, ceremonyVerify, ceremonyRecord{Data: *data}); err != nil {
		return nil, err
	}
	return options, nil
}

// FinishPasskeyVerification verifies the signature made with the passkey and replaces the session
// with a fully signed-in one.
func (s *Service) FinishPasskeyVerification(ctx context.Context, principal security.Principal,
	response *protocol.ParsedCredentialAssertionData, device string) (IssuedSession, error) {
	if principal.Verified {
		return IssuedSession{}, ErrSecondFactorCompleted
	}
	record, err := s.takeCeremony(ctx, principal.SessionID, ceremonyVerify)
	if err != nil {
		return IssuedSession{}, err
	}
	user, err := s.loadPasskeyUser(ctx, s.store.Queries(), principal.UserID)
	if err != nil {
		return IssuedSession{}, err
	}
	credential, err := s.webAuthn.ValidateLogin(user, record.Data, response)
	if err != nil {
		return IssuedSession{}, s.rejectPasskey(ctx, principal.UserID, err)
	}
	// The authenticator counts its signatures. A count that did not rise means two devices hold
	// the same key: one of them is a copy.
	if credential.Authenticator.CloneWarning {
		s.logger.Error(ctx, eventPasskeyCloneWarning, "passkey signature counter did not rise; possible copy of the key",
			slog.String("user_id", principal.UserID))
		return IssuedSession{}, ErrPasskeyInvalid
	}
	encoded, err := json.Marshal(credential)
	if err != nil {
		return IssuedSession{}, fmt.Errorf("encode passkey: %w", err)
	}

	var issued IssuedSession
	err = s.store.InTx(ctx, func(q *store.Queries) error {
		if err := q.RecordPasskeyUse(ctx, principal.UserID, credential.ID, encoded, s.now()); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				// The passkey was removed while the prompt was open.
				return ErrPasskeyInvalid
			}
			return err
		}
		var err error
		issued, err = s.completeSecondStep(ctx, q, principal, device)
		return err
	})
	if err != nil {
		return IssuedSession{}, err
	}
	s.logger.Info(ctx, eventSecondFactorPassed, "sign-in confirmed with a passkey", slog.String("user_id", principal.UserID))
	return issued, nil
}

// RedeemRecoveryCode completes the second step with a one-time recovery code, for when the passkey
// device is lost. Each code works once.
func (s *Service) RedeemRecoveryCode(ctx context.Context, principal security.Principal, typed, device string) (IssuedSession, error) {
	if principal.Verified {
		return IssuedSession{}, ErrSecondFactorCompleted
	}
	normalized, wellFormed := normalizeRecoveryCode(typed)
	if !wellFormed {
		s.logger.Warn(ctx, eventRecoveryCodeRejected, "malformed recovery code", slog.String("user_id", principal.UserID))
		return IssuedSession{}, ErrRecoveryCodeInvalid
	}

	var issued IssuedSession
	err := s.store.InTx(ctx, func(q *store.Queries) error {
		consumed, err := q.ConsumeRecoveryCode(ctx, principal.UserID, hashRecoveryCode(normalized), s.now())
		if err != nil {
			return err
		}
		if !consumed {
			return ErrRecoveryCodeInvalid
		}
		issued, err = s.completeSecondStep(ctx, q, principal, device)
		return err
	})
	if errors.Is(err, ErrRecoveryCodeInvalid) {
		s.logger.Warn(ctx, eventRecoveryCodeRejected, "wrong or used recovery code", slog.String("user_id", principal.UserID))
		return IssuedSession{}, err
	}
	if err != nil {
		return IssuedSession{}, err
	}
	s.logger.Warn(ctx, eventRecoveryCodeUsed, "sign-in confirmed with a recovery code", slog.String("user_id", principal.UserID))
	return issued, nil
}

// ListPasskeys returns the passkeys of the principal's account.
func (s *Service) ListPasskeys(ctx context.Context, principal security.Principal) ([]store.PasskeyInfo, error) {
	return s.store.Queries().ListPasskeys(ctx, principal.UserID)
}

// BeginPasskeyAddition starts adding a further passkey, for example a second device. Devices that
// already hold a passkey of this account are excluded, so the same device is not registered twice.
func (s *Service) BeginPasskeyAddition(ctx context.Context, principal security.Principal, name string) (*protocol.CredentialCreation, error) {
	if !principal.Verified {
		return nil, ErrPasskeyNotEnrolled
	}
	name, err := cleanPasskeyName(name)
	if err != nil {
		return nil, err
	}
	user, err := s.loadPasskeyUser(ctx, s.store.Queries(), principal.UserID)
	if err != nil {
		return nil, err
	}
	if len(user.credentials) >= MaxPasskeysPerUser {
		return nil, ErrPasskeyLimit
	}
	excluded := make([]protocol.CredentialDescriptor, 0, len(user.credentials))
	for _, credential := range user.credentials {
		excluded = append(excluded, credential.Descriptor())
	}
	options, data, err := s.webAuthn.BeginRegistration(user, webauthn.WithExclusions(excluded))
	if err != nil {
		return nil, fmt.Errorf("begin passkey addition: %w", err)
	}
	if err := s.storeCeremony(ctx, principal.SessionID, ceremonyAdd, ceremonyRecord{Data: *data, Name: name}); err != nil {
		return nil, err
	}
	return options, nil
}

// FinishPasskeyAddition verifies the authenticator's answer and stores the further passkey.
func (s *Service) FinishPasskeyAddition(ctx context.Context, principal security.Principal,
	response *protocol.ParsedCredentialCreationData) (store.PasskeyInfo, error) {
	if !principal.Verified {
		return store.PasskeyInfo{}, ErrPasskeyNotEnrolled
	}
	record, err := s.takeCeremony(ctx, principal.SessionID, ceremonyAdd)
	if err != nil {
		return store.PasskeyInfo{}, err
	}
	user, err := s.loadPasskeyUser(ctx, s.store.Queries(), principal.UserID)
	if err != nil {
		return store.PasskeyInfo{}, err
	}
	credential, err := s.webAuthn.CreateCredential(user, record.Data, response)
	if err != nil {
		return store.PasskeyInfo{}, s.rejectPasskey(ctx, principal.UserID, err)
	}
	encoded, err := json.Marshal(credential)
	if err != nil {
		return store.PasskeyInfo{}, fmt.Errorf("encode passkey: %w", err)
	}

	var added store.PasskeyInfo
	err = s.store.InTx(ctx, func(q *store.Queries) error {
		if err := q.LockUser(ctx, principal.UserID); err != nil {
			return mapUserError(err)
		}
		count, err := q.CountPasskeys(ctx, principal.UserID)
		if err != nil {
			return err
		}
		if count >= MaxPasskeysPerUser {
			return ErrPasskeyLimit
		}
		err = q.InsertPasskey(ctx, store.NewPasskey{
			UserID: principal.UserID, CredentialID: credential.ID, Credential: encoded, Name: record.Name,
		})
		if errors.Is(err, store.ErrConflict) {
			return ErrPasskeyAlreadyRegistered
		}
		if err != nil {
			return err
		}
		passkeys, err := q.ListPasskeys(ctx, principal.UserID)
		if err != nil {
			return err
		}
		added = passkeys[len(passkeys)-1]
		return nil
	})
	if err != nil {
		return store.PasskeyInfo{}, err
	}
	s.logger.Info(ctx, eventPasskeyAdded, "further passkey added", slog.String("user_id", principal.UserID))
	return added, nil
}

// RenamePasskey changes the name of one of the principal's passkeys.
func (s *Service) RenamePasskey(ctx context.Context, principal security.Principal, passkeyID, name string) (store.PasskeyInfo, error) {
	name, err := cleanPasskeyName(name)
	if err != nil {
		return store.PasskeyInfo{}, err
	}
	passkey, err := s.store.Queries().RenamePasskey(ctx, principal.UserID, passkeyID, name)
	if errors.Is(err, store.ErrNotFound) {
		return store.PasskeyInfo{}, ErrPasskeyNotFound
	}
	return passkey, err
}

// DeletePasskey removes one of the principal's passkeys, but never the last: that would leave the
// account without its second sign-in step.
func (s *Service) DeletePasskey(ctx context.Context, principal security.Principal, passkeyID string) error {
	err := s.store.InTx(ctx, func(q *store.Queries) error {
		if err := q.LockUser(ctx, principal.UserID); err != nil {
			return mapUserError(err)
		}
		passkeys, err := q.ListPasskeys(ctx, principal.UserID)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(passkeys, func(passkey store.PasskeyInfo) bool { return passkey.ID == passkeyID }) {
			return ErrPasskeyNotFound
		}
		if len(passkeys) <= 1 {
			return ErrLastPasskey
		}
		return q.DeletePasskey(ctx, principal.UserID, passkeyID)
	})
	if err != nil {
		return err
	}
	s.logger.Warn(ctx, eventPasskeyRemoved, "passkey removed", slog.String("user_id", principal.UserID))
	return nil
}

// RecoveryCodeStatus returns how many unused recovery codes the principal has left.
func (s *Service) RecoveryCodeStatus(ctx context.Context, principal security.Principal) (int, error) {
	return s.store.Queries().CountUnusedRecoveryCodes(ctx, principal.UserID)
}

// RenewRecoveryCodes replaces all recovery codes of the principal. The old ones stop working at
// once; the new ones are returned exactly once.
func (s *Service) RenewRecoveryCodes(ctx context.Context, principal security.Principal) ([]string, error) {
	codes, hashes := newRecoveryCodes()
	err := s.store.InTx(ctx, func(q *store.Queries) error {
		return q.ReplaceRecoveryCodes(ctx, principal.UserID, hashes)
	})
	if err != nil {
		return nil, err
	}
	s.logger.Warn(ctx, eventRecoveryCodesRenewed, "recovery codes renewed", slog.String("user_id", principal.UserID))
	return codes, nil
}

// ListSessions returns the active sessions of the principal's account, marking the current one.
func (s *Service) ListSessions(ctx context.Context, principal security.Principal) ([]SessionView, error) {
	sessions, err := s.store.Queries().ListUserSessions(ctx, principal.UserID, s.now(), maxListedSessions)
	if err != nil {
		return nil, err
	}
	views := make([]SessionView, 0, len(sessions))
	for _, session := range sessions {
		views = append(views, SessionView{SessionInfo: session, Current: session.ID == principal.SessionID})
	}
	return views, nil
}

// RevokeSession ends another session of the principal's account, for instance one on a device
// they no longer have. The current session is ended with sign-out, not here.
func (s *Service) RevokeSession(ctx context.Context, principal security.Principal, sessionID string) error {
	if sessionID == principal.SessionID {
		return ErrSessionNotFound
	}
	err := s.store.Queries().DeleteUserSession(ctx, principal.UserID, sessionID)
	if errors.Is(err, store.ErrNotFound) {
		return ErrSessionNotFound
	}
	if err != nil {
		return err
	}
	s.logger.Info(ctx, eventSessionRevoked, "session ended by its owner", slog.String("user_id", principal.UserID))
	return nil
}

// RevokeOtherSessions ends every session of the principal's account except the current one.
func (s *Service) RevokeOtherSessions(ctx context.Context, principal security.Principal) (int64, error) {
	removed, err := s.store.Queries().DeleteOtherUserSessions(ctx, principal.UserID, principal.SessionID)
	if err != nil {
		return 0, err
	}
	s.logger.Info(ctx, eventOtherSessionsRevoked, "other sessions ended by their owner",
		slog.String("user_id", principal.UserID), slog.Int64("count", removed))
	return removed, nil
}

// completeSecondStep replaces the password-step session with a fully signed-in one: new token,
// new CSRF token, full lifetime. It runs in the caller's transaction.
func (s *Service) completeSecondStep(ctx context.Context, q *store.Queries, principal security.Principal, device string) (IssuedSession, error) {
	if err := q.DeleteSession(ctx, principal.SessionID); err != nil {
		return IssuedSession{}, err
	}
	user, err := q.GetUserByID(ctx, principal.UserID)
	if err != nil {
		return IssuedSession{}, mapUserError(err)
	}
	return s.issueSession(ctx, q, user, true, device)
}

func (s *Service) loadPasskeyUser(ctx context.Context, q *store.Queries, userID string) (passkeyUser, error) {
	user, err := q.GetUserByID(ctx, userID)
	if err != nil {
		return passkeyUser{}, mapUserError(err)
	}
	documents, err := q.ListPasskeyCredentials(ctx, userID)
	if err != nil {
		return passkeyUser{}, err
	}
	credentials := make([]webauthn.Credential, 0, len(documents))
	for _, document := range documents {
		var credential webauthn.Credential
		if err := json.Unmarshal(document, &credential); err != nil {
			return passkeyUser{}, fmt.Errorf("read stored passkey: %w", err)
		}
		credentials = append(credentials, credential)
	}
	return passkeyUser{id: user.ID, name: user.Username, credentials: credentials}, nil
}

// storeCeremony keeps the challenge of a started ceremony with the session.
func (s *Service) storeCeremony(ctx context.Context, sessionID, kind string, record ceremonyRecord) error {
	encoded, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("encode passkey ceremony: %w", err)
	}
	if err := s.store.Queries().SetSessionCeremony(ctx, sessionID, kind, encoded); err != nil {
		return fmt.Errorf("store passkey ceremony: %w", err)
	}
	return nil
}

// takeCeremony returns the pending ceremony of the given kind and removes it in the same move:
// whatever the answer turns out to be, a challenge is used only once.
func (s *Service) takeCeremony(ctx context.Context, sessionID, kind string) (ceremonyRecord, error) {
	encoded, err := s.store.Queries().TakeSessionCeremony(ctx, sessionID, kind)
	if errors.Is(err, store.ErrNotFound) {
		s.logger.Warn(ctx, eventPasskeyRejected, "passkey answer without a pending prompt", slog.String("reason", "no_pending_ceremony"))
		return ceremonyRecord{}, ErrPasskeyInvalid
	}
	if err != nil {
		return ceremonyRecord{}, err
	}
	var record ceremonyRecord
	if err := json.Unmarshal(encoded, &record); err != nil {
		return ceremonyRecord{}, fmt.Errorf("read passkey ceremony: %w", err)
	}
	return record, nil
}

// rejectPasskey logs a refused authenticator answer with the library's error category only: its
// detail texts can quote parts of the request.
func (s *Service) rejectPasskey(ctx context.Context, userID string, err error) error {
	reason := "verification_failed"
	var protocolErr *protocol.Error
	if errors.As(err, &protocolErr) && protocolErr.Type != "" {
		reason = protocolErr.Type
	}
	s.logger.Warn(ctx, eventPasskeyRejected, "passkey answer rejected", slog.String("user_id", userID), slog.String("reason", reason))
	return ErrPasskeyInvalid
}

// cleanPasskeyName trims a passkey name and checks its length.
func cleanPasskeyName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > MaxPasskeyNameLength || strings.ContainsFunc(name, isControl) {
		return "", ErrPasskeyNameInvalid
	}
	return name, nil
}

func isControl(r rune) bool {
	return r < 0x20 || r == 0x7f
}
