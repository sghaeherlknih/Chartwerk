package store

import (
	"context"
	"time"
)

// Session is one signed-in browser session together with the account it belongs to.
type Session struct {
	ID                string
	UserID            string
	CreatedAt         time.Time
	LastSeenAt        time.Time
	IdleExpiresAt     time.Time
	AbsoluteExpiresAt time.Time
	// VerifiedAt is when the session passed the second sign-in step (passkey or recovery code);
	// nil while only the password is proven.
	VerifiedAt *time.Time
	// HasPasskey reports whether the account has at least one passkey enrolled.
	HasPasskey bool
	User       User
}

// NewSession holds the values for CreateSession. TokenHash is Confidential.
type NewSession struct {
	UserID            string
	TokenHash         []byte
	CreatedAt         time.Time
	IdleExpiresAt     time.Time
	AbsoluteExpiresAt time.Time
	// VerifiedAt is set when the session starts with both sign-in steps passed.
	VerifiedAt *time.Time
	// Device is the coarse browser/system label of the session ("chrome/windows").
	Device string
}

// SessionInfo describes one active session to its owner. It carries no token material.
type SessionInfo struct {
	ID         string
	Device     string
	CreatedAt  time.Time
	LastSeenAt time.Time
	Verified   bool
}

// CreateSession stores a new session and returns its id.
func (q *Queries) CreateSession(ctx context.Context, input NewSession) (string, error) {
	var id string
	err := q.db.QueryRow(ctx, `
		INSERT INTO sessions (user_id, token_hash, created_at, last_seen_at, idle_expires_at, absolute_expires_at,
		                      verified_at, device)
		VALUES ($1::uuid, $2, $3, $3, $4, $5, $6, $7)
		RETURNING id::text`,
		input.UserID, input.TokenHash, input.CreatedAt, input.IdleExpiresAt, input.AbsoluteExpiresAt,
		input.VerifiedAt, input.Device).Scan(&id)
	if err != nil {
		return "", translateError(err, "create session")
	}
	return id, nil
}

// GetActiveSession returns the session with the given token hash if it has not expired and its
// account is enabled. Otherwise it returns ErrNotFound.
func (q *Queries) GetActiveSession(ctx context.Context, tokenHash []byte, now time.Time) (Session, error) {
	row := q.db.QueryRow(ctx, `
		SELECT s.id::text, s.created_at, s.last_seen_at, s.idle_expires_at, s.absolute_expires_at, s.verified_at,
		       EXISTS (SELECT 1 FROM passkeys p WHERE p.user_id = u.id),
		       u.id::text, u.username, u.password_hash, u.role, u.must_change_password,
		       u.disabled_at, u.last_login_at, u.created_at, u.updated_at
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1
		  AND s.idle_expires_at > $2
		  AND s.absolute_expires_at > $2
		  AND u.disabled_at IS NULL`,
		tokenHash, now)
	var session Session
	user := &session.User
	err := row.Scan(&session.ID, &session.CreatedAt, &session.LastSeenAt, &session.IdleExpiresAt,
		&session.AbsoluteExpiresAt, &session.VerifiedAt, &session.HasPasskey,
		&user.ID, &user.Username, &user.PasswordHash, &user.Role, &user.MustChangePassword,
		&user.DisabledAt, &user.LastLoginAt, &user.CreatedAt, &user.UpdatedAt)
	if err != nil {
		return Session{}, translateError(err, "get active session")
	}
	session.UserID = user.ID
	return session, nil
}

// TouchSession records activity and extends the idle expiry (never beyond the absolute expiry,
// which the caller enforces when computing idleExpiresAt).
func (q *Queries) TouchSession(ctx context.Context, id string, seenAt, idleExpiresAt time.Time) error {
	_, err := q.db.Exec(ctx, `UPDATE sessions SET last_seen_at = $2, idle_expires_at = $3 WHERE id = $1::uuid`,
		id, seenAt, idleExpiresAt)
	if err != nil {
		return translateError(err, "touch session")
	}
	return nil
}

// SetSessionCeremony stores the pending passkey ceremony of a session, replacing any earlier one.
// kind is "enroll", "verify" or "add" (database constraint sessions_ceremony_kind_valid).
func (q *Queries) SetSessionCeremony(ctx context.Context, sessionID, kind string, ceremony []byte) error {
	tag, err := q.db.Exec(ctx, `UPDATE sessions SET ceremony = $3, ceremony_kind = $2 WHERE id = $1::uuid`,
		sessionID, kind, ceremony)
	if err != nil {
		return translateError(err, "set session ceremony")
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// TakeSessionCeremony returns the pending ceremony of the given kind and clears it in the same
// statement: whatever the answer turns out to be, a challenge is used only once. It returns
// ErrNotFound when there is no pending ceremony, or one of another kind (which is cleared too).
func (q *Queries) TakeSessionCeremony(ctx context.Context, sessionID, kind string) ([]byte, error) {
	var ceremony []byte
	var pendingKind *string
	err := q.db.QueryRow(ctx, `
		UPDATE sessions s SET ceremony = NULL, ceremony_kind = NULL
		FROM (SELECT id, ceremony, ceremony_kind FROM sessions WHERE id = $1::uuid FOR UPDATE) pending
		WHERE s.id = pending.id
		RETURNING pending.ceremony, pending.ceremony_kind`,
		sessionID).Scan(&ceremony, &pendingKind)
	if err != nil {
		return nil, translateError(err, "take session ceremony")
	}
	if pendingKind == nil || *pendingKind != kind || len(ceremony) == 0 {
		return nil, ErrNotFound
	}
	return ceremony, nil
}

// ListUserSessions returns the active sessions of an account, most recently used first.
func (q *Queries) ListUserSessions(ctx context.Context, userID string, now time.Time, limit int) ([]SessionInfo, error) {
	rows, err := q.db.Query(ctx, `
		SELECT id::text, device, created_at, last_seen_at, verified_at IS NOT NULL
		FROM sessions
		WHERE user_id = $1::uuid AND idle_expires_at > $2 AND absolute_expires_at > $2
		ORDER BY last_seen_at DESC, id
		LIMIT $3`,
		userID, now, limit)
	if err != nil {
		return nil, translateError(err, "list user sessions")
	}
	defer rows.Close()
	sessions := make([]SessionInfo, 0)
	for rows.Next() {
		var session SessionInfo
		if err := rows.Scan(&session.ID, &session.Device, &session.CreatedAt, &session.LastSeenAt, &session.Verified); err != nil {
			return nil, translateError(err, "scan user session")
		}
		sessions = append(sessions, session)
	}
	if err := rows.Err(); err != nil {
		return nil, translateError(err, "list user sessions")
	}
	return sessions, nil
}

// DeleteUserSession ends one session of an account. It returns ErrNotFound when the account has
// no session with this id, so an id of someone else's session reveals nothing.
func (q *Queries) DeleteUserSession(ctx context.Context, userID, sessionID string) error {
	tag, err := q.db.Exec(ctx, `DELETE FROM sessions WHERE id = $2::uuid AND user_id = $1::uuid`, userID, sessionID)
	if err != nil {
		return translateError(err, "delete user session")
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteOtherUserSessions ends every session of an account except keepID and returns how many
// were ended.
func (q *Queries) DeleteOtherUserSessions(ctx context.Context, userID, keepID string) (int64, error) {
	tag, err := q.db.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1::uuid AND id <> $2::uuid`, userID, keepID)
	if err != nil {
		return 0, translateError(err, "delete other user sessions")
	}
	return tag.RowsAffected(), nil
}

// DeleteSession ends one session.
func (q *Queries) DeleteSession(ctx context.Context, id string) error {
	if _, err := q.db.Exec(ctx, `DELETE FROM sessions WHERE id = $1::uuid`, id); err != nil {
		return translateError(err, "delete session")
	}
	return nil
}

// DeleteSessionByTokenHash ends the session with the given token hash, if it exists.
func (q *Queries) DeleteSessionByTokenHash(ctx context.Context, tokenHash []byte) error {
	if _, err := q.db.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, tokenHash); err != nil {
		return translateError(err, "delete session by token")
	}
	return nil
}

// DeleteUserSessions ends every session of an account.
func (q *Queries) DeleteUserSessions(ctx context.Context, userID string) error {
	if _, err := q.db.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1::uuid`, userID); err != nil {
		return translateError(err, "delete user sessions")
	}
	return nil
}

// DeleteExpiredSessions removes sessions past either expiry and returns how many were removed.
func (q *Queries) DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error) {
	tag, err := q.db.Exec(ctx, `DELETE FROM sessions WHERE idle_expires_at <= $1 OR absolute_expires_at <= $1`, now)
	if err != nil {
		return 0, translateError(err, "delete expired sessions")
	}
	return tag.RowsAffected(), nil
}
