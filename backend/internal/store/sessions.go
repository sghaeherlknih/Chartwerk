package store

import (
	"context"
	"time"
)

// Session is one signed-in browser session together with the account it belongs to.
type Session struct {
	ID                string
	UserID            string
	LastSeenAt        time.Time
	IdleExpiresAt     time.Time
	AbsoluteExpiresAt time.Time
	User              User
}

// NewSession holds the values for CreateSession. TokenHash is Confidential.
type NewSession struct {
	UserID            string
	TokenHash         []byte
	CreatedAt         time.Time
	IdleExpiresAt     time.Time
	AbsoluteExpiresAt time.Time
}

// CreateSession stores a new session and returns its id.
func (q *Queries) CreateSession(ctx context.Context, input NewSession) (string, error) {
	var id string
	err := q.db.QueryRow(ctx, `
		INSERT INTO sessions (user_id, token_hash, created_at, last_seen_at, idle_expires_at, absolute_expires_at)
		VALUES ($1::uuid, $2, $3, $3, $4, $5)
		RETURNING id::text`,
		input.UserID, input.TokenHash, input.CreatedAt, input.IdleExpiresAt, input.AbsoluteExpiresAt).Scan(&id)
	if err != nil {
		return "", translateError(err, "create session")
	}
	return id, nil
}

// GetActiveSession returns the session with the given token hash if it has not expired and its
// account is enabled. Otherwise it returns ErrNotFound.
func (q *Queries) GetActiveSession(ctx context.Context, tokenHash []byte, now time.Time) (Session, error) {
	row := q.db.QueryRow(ctx, `
		SELECT s.id::text, s.last_seen_at, s.idle_expires_at, s.absolute_expires_at,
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
	err := row.Scan(&session.ID, &session.LastSeenAt, &session.IdleExpiresAt, &session.AbsoluteExpiresAt,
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
