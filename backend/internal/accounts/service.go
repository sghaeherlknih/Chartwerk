// Package accounts implements sign-in, sessions and user administration.
//
// It is the business layer between the HTTP handlers and the store: handlers validate input and
// map errors to responses, this package enforces the rules (who may sign in, how sessions expire,
// that the last administrator cannot be removed) and records security events.
package accounts

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"backend/internal/config"
	"backend/internal/logging"
	"backend/internal/security"
	"backend/internal/store"
)

// Session lifetimes. A session ends after SessionIdleTimeout without use, and in any case
// SessionAbsoluteTimeout after sign-in. Activity is written at most once per touch interval to
// keep authenticated requests from writing to the database every time.
const (
	SessionIdleTimeout     = 7 * 24 * time.Hour
	SessionAbsoluteTimeout = 30 * 24 * time.Hour
	sessionTouchInterval   = time.Hour
)

// Errors returned by the service. Handlers map them to stable API error codes.
var (
	ErrInvalidCredentials   = errors.New("invalid username or password")
	ErrSetupDisabled        = errors.New("setup is disabled because no setup code is configured")
	ErrSetupCompleted       = errors.New("setup has already been completed")
	ErrSetupCodeInvalid     = errors.New("setup code is invalid")
	ErrWrongCurrentPassword = errors.New("current password is wrong")
	ErrPasswordUnchanged    = errors.New("new password equals the current password")
	ErrUserNotFound         = errors.New("user not found")
	ErrUsernameTaken        = errors.New("username is already taken")
	ErrSelfModification     = errors.New("administrators cannot apply this change to their own account")
	ErrLastAdministrator    = errors.New("the last active administrator cannot be removed")
)

// Security and audit event types.
const (
	eventLoginSucceeded   = "auth.login_succeeded"
	eventLoginFailed      = "auth.login_failed"
	eventLogout           = "auth.logout"
	eventSetupCompleted   = "auth.setup_completed"
	eventSetupRejected    = "auth.setup_rejected"
	eventPasswordChanged  = "auth.password_changed"
	eventPasswordRejected = "auth.password_change_rejected"
	eventSessionsCleaned  = "auth.sessions_cleaned"
	eventCleanupFailed    = "auth.session_cleanup_failed"
	eventUserCreated      = "users.created"
	eventUserUpdated      = "users.updated"
	eventUserPasswordSet  = "users.password_reset"
	eventUserDeleted      = "users.deleted"
)

// IssuedSession is a freshly created session. Token goes into the cookie only - never into a
// response body or a log.
type IssuedSession struct {
	Token     string
	ExpiresAt time.Time
	Principal security.Principal
}

// SetupStatus tells the sign-in page whether the one-time administrator setup is needed.
type SetupStatus struct {
	Required bool
	Enabled  bool
}

// Service implements the account rules. Create it with NewService.
type Service struct {
	store     *store.Store
	hasher    *security.PasswordHasher
	setupCode string
	webAuthn  *webauthn.WebAuthn
	logger    *logging.Logger
	now       func() time.Time
}

// NewService returns the accounts service. setupCode may be empty, which disables setup. passkeys
// binds the second sign-in step to the app's address; it fails when that cannot be used.
// Data classification: setupCode is Confidential.
func NewService(st *store.Store, hasher *security.PasswordHasher, setupCode string, passkeys config.PasskeyConfig,
	logger *logging.Logger) (*Service, error) {
	instance, err := newWebAuthn(passkeys)
	if err != nil {
		return nil, err
	}
	return &Service{store: st, hasher: hasher, setupCode: setupCode, webAuthn: instance, logger: logger, now: time.Now}, nil
}

// SetupStatus reports whether no account exists yet and whether setup is configured.
func (s *Service) SetupStatus(ctx context.Context) (SetupStatus, error) {
	count, err := s.store.Queries().CountUsers(ctx)
	if err != nil {
		return SetupStatus{}, err
	}
	return SetupStatus{Required: count == 0, Enabled: s.setupCode != ""}, nil
}

// Setup creates the first administrator and opens the password step for them: the next thing they
// do is enroll their first passkey. It works only while no account exists and only with the
// configured setup code. device is the coarse label of the browser (DescribeDevice).
func (s *Service) Setup(ctx context.Context, code, username, password, device string) (IssuedSession, error) {
	if s.setupCode == "" {
		return IssuedSession{}, ErrSetupDisabled
	}
	if !security.ConstantTimeEqual(code, s.setupCode) {
		s.logger.Warn(ctx, eventSetupRejected, "setup attempted with a wrong code")
		return IssuedSession{}, ErrSetupCodeInvalid
	}
	// Hash before the transaction so the setup lock is not held during the expensive derivation.
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return IssuedSession{}, err
	}

	var issued IssuedSession
	err = s.store.InTx(ctx, func(q *store.Queries) error {
		if err := q.LockSetup(ctx); err != nil {
			return err
		}
		count, err := q.CountUsers(ctx)
		if err != nil {
			return err
		}
		if count > 0 {
			return ErrSetupCompleted
		}
		admin, err := q.CreateUser(ctx, store.NewUser{Username: username, PasswordHash: hash, Role: security.RoleAdmin})
		if err != nil {
			return err
		}
		// Setup signs the administrator in, so it counts as their first sign-in.
		if err := q.RecordLogin(ctx, admin.ID, s.now()); err != nil {
			return err
		}
		issued, err = s.issueSession(ctx, q, admin, false, device)
		return err
	})
	if err != nil {
		return IssuedSession{}, err
	}
	s.logger.Info(ctx, eventSetupCompleted, "first administrator created", slog.String("user_id", issued.Principal.UserID))
	return issued, nil
}

// Login verifies the credentials and starts a password-step session: it reaches only the second
// sign-in step (passkey or recovery code) and ends after PasswordStepTimeout.
//
// Unknown users, wrong passwords and disabled accounts all return ErrInvalidCredentials after the
// same amount of hashing work, so neither the response nor its timing reveals which one applied.
func (s *Service) Login(ctx context.Context, username, password, device string) (IssuedSession, error) {
	user, err := s.store.Queries().GetUserByUsername(ctx, username)
	if errors.Is(err, store.ErrNotFound) {
		if dummyErr := s.hasher.VerifyAgainstDummy(ctx, password); dummyErr != nil {
			return IssuedSession{}, dummyErr
		}
		s.logFailedLogin(ctx, "unknown_user", "")
		return IssuedSession{}, ErrInvalidCredentials
	}
	if err != nil {
		return IssuedSession{}, err
	}

	matches, err := s.hasher.Verify(ctx, password, user.PasswordHash)
	if err != nil {
		return IssuedSession{}, err
	}
	if !matches {
		s.logFailedLogin(ctx, "wrong_password", user.ID)
		return IssuedSession{}, ErrInvalidCredentials
	}
	if user.DisabledAt != nil {
		s.logFailedLogin(ctx, "account_disabled", user.ID)
		return IssuedSession{}, ErrInvalidCredentials
	}

	issued, err := s.issueSession(ctx, s.store.Queries(), user, false, device)
	if err != nil {
		return IssuedSession{}, err
	}
	if err := s.store.Queries().RecordLogin(ctx, user.ID, s.now()); err != nil {
		return IssuedSession{}, err
	}
	s.logger.Info(ctx, eventLoginSucceeded, "password accepted; second step pending", slog.String("user_id", user.ID))
	return issued, nil
}

// Authenticate resolves a session token to its principal and extends the idle expiry when due.
// It implements security.SessionAuthenticator.
func (s *Service) Authenticate(ctx context.Context, token string) (security.Principal, error) {
	now := s.now()
	session, err := s.store.Queries().GetActiveSession(ctx, security.HashSessionToken(token), now)
	if errors.Is(err, store.ErrNotFound) {
		return security.Principal{}, security.ErrSessionNotFound
	}
	if err != nil {
		return security.Principal{}, err
	}
	if now.Sub(session.LastSeenAt) >= sessionTouchInterval {
		idleExpiresAt := minTime(now.Add(SessionIdleTimeout), session.AbsoluteExpiresAt)
		if err := s.store.Queries().TouchSession(ctx, session.ID, now, idleExpiresAt); err != nil {
			return security.Principal{}, err
		}
	}
	return principalFor(session.User, session.ID, token, session.VerifiedAt != nil, session.HasPasskey), nil
}

// Logout ends the principal's current session.
func (s *Service) Logout(ctx context.Context, principal security.Principal) error {
	if err := s.store.Queries().DeleteSession(ctx, principal.SessionID); err != nil {
		return err
	}
	s.logger.Info(ctx, eventLogout, "user signed out", slog.String("user_id", principal.UserID))
	return nil
}

// RevokeToken ends the session behind a token, if any. Login calls it for a cookie that is still
// present, so signing in again always replaces the old session (session rotation).
func (s *Service) RevokeToken(ctx context.Context, token string) error {
	return s.store.Queries().DeleteSessionByTokenHash(ctx, security.HashSessionToken(token))
}

// ChangePassword replaces the principal's password after checking the current one. It ends all
// sessions of the account and returns a fresh one for the caller, at the caller's sign-in level.
func (s *Service) ChangePassword(ctx context.Context, principal security.Principal, current, next, device string) (IssuedSession, error) {
	user, err := s.store.Queries().GetUserByID(ctx, principal.UserID)
	if err != nil {
		return IssuedSession{}, mapUserError(err)
	}
	matches, err := s.hasher.Verify(ctx, current, user.PasswordHash)
	if err != nil {
		return IssuedSession{}, err
	}
	if !matches {
		s.logger.Warn(ctx, eventPasswordRejected, "password change with a wrong current password",
			slog.String("user_id", user.ID))
		return IssuedSession{}, ErrWrongCurrentPassword
	}
	if security.ConstantTimeEqual(current, next) {
		return IssuedSession{}, ErrPasswordUnchanged
	}
	hash, err := s.hasher.Hash(ctx, next)
	if err != nil {
		return IssuedSession{}, err
	}

	var issued IssuedSession
	err = s.store.InTx(ctx, func(q *store.Queries) error {
		updated, err := q.SetUserPassword(ctx, user.ID, store.PasswordUpdate{PasswordHash: hash})
		if err != nil {
			return err
		}
		if err := q.DeleteUserSessions(ctx, user.ID); err != nil {
			return err
		}
		issued, err = s.issueSession(ctx, q, updated, principal.Verified, device)
		return err
	})
	if err != nil {
		return IssuedSession{}, mapUserError(err)
	}
	s.logger.Info(ctx, eventPasswordChanged, "user changed their password", slog.String("user_id", user.ID))
	return issued, nil
}

// CleanupExpiredSessions deletes every expired session and returns how many were removed.
func (s *Service) CleanupExpiredSessions(ctx context.Context) (int64, error) {
	return s.store.Queries().DeleteExpiredSessions(ctx, s.now())
}

// RunSessionCleanup deletes expired sessions every interval until ctx ends (data retention).
func (s *Service) RunSessionCleanup(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.cleanupOnce(ctx)
		}
	}
}

func (s *Service) cleanupOnce(ctx context.Context) {
	removed, err := s.CleanupExpiredSessions(ctx)
	if err != nil {
		s.logger.Error(ctx, eventCleanupFailed, "expired sessions could not be deleted", slog.String("error", err.Error()))
		return
	}
	if removed > 0 {
		s.logger.Info(ctx, eventSessionsCleaned, "expired sessions deleted", slog.Int64("count", removed))
	}
}

// issueSession creates a session for user using q, so it can join the caller's transaction.
// verified sessions have passed both sign-in steps and get the full lifetime; password-step
// sessions end after PasswordStepTimeout.
func (s *Service) issueSession(ctx context.Context, q *store.Queries, user store.User, verified bool, device string) (IssuedSession, error) {
	token := security.NewSessionToken()
	now := s.now()
	session := store.NewSession{
		UserID:            user.ID,
		TokenHash:         security.HashSessionToken(token),
		CreatedAt:         now,
		IdleExpiresAt:     now.Add(PasswordStepTimeout),
		AbsoluteExpiresAt: now.Add(PasswordStepTimeout),
		Device:            device,
	}
	if verified {
		session.IdleExpiresAt = now.Add(SessionIdleTimeout)
		session.AbsoluteExpiresAt = now.Add(SessionAbsoluteTimeout)
		session.VerifiedAt = &now
	}
	if session.Device == "" {
		session.Device = DescribeDevice("")
	}
	sessionID, err := q.CreateSession(ctx, session)
	if err != nil {
		return IssuedSession{}, err
	}
	passkeys, err := q.CountPasskeys(ctx, user.ID)
	if err != nil {
		return IssuedSession{}, err
	}
	return IssuedSession{
		Token:     token,
		ExpiresAt: session.AbsoluteExpiresAt,
		Principal: principalFor(user, sessionID, token, verified, passkeys > 0),
	}, nil
}

func (s *Service) logFailedLogin(ctx context.Context, reason, userID string) {
	attrs := []slog.Attr{slog.String("reason", reason)}
	if userID != "" {
		attrs = append(attrs, slog.String("user_id", userID))
	}
	s.logger.Warn(ctx, eventLoginFailed, "sign-in failed", attrs...)
}

func principalFor(user store.User, sessionID, token string, verified, hasPasskey bool) security.Principal {
	return security.Principal{
		UserID:             user.ID,
		Username:           user.Username,
		Role:               user.Role,
		MustChangePassword: user.MustChangePassword,
		Verified:           verified,
		HasPasskey:         hasPasskey,
		SessionID:          sessionID,
		CSRFToken:          security.CSRFTokenFor(token),
	}
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// mapUserError translates store errors about a single user into service errors.
func mapUserError(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return ErrUserNotFound
	case errors.Is(err, store.ErrConflict):
		return ErrUsernameTaken
	default:
		return err
	}
}
