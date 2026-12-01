package store

import (
	"context"
	"time"
)

// User is one account row.
// Data classification: Username PII, PasswordHash Confidential, all other fields Internal.
type User struct {
	ID                 string
	Username           string
	PasswordHash       string
	Role               string
	MustChangePassword bool
	DisabledAt         *time.Time
	LastLoginAt        *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// NewUser holds the values for CreateUser.
type NewUser struct {
	Username           string
	PasswordHash       string
	Role               string
	MustChangePassword bool
}

// PasswordUpdate holds the values for SetUserPassword.
type PasswordUpdate struct {
	PasswordHash       string
	MustChangePassword bool
}

// setupLockKey identifies the advisory lock that serialises the one-time admin setup.
const setupLockKey = 7_301_202_601

const userColumns = `id::text, username, password_hash, role, must_change_password,
	disabled_at, last_login_at, created_at, updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanUser(row rowScanner) (User, error) {
	var user User
	err := row.Scan(&user.ID, &user.Username, &user.PasswordHash, &user.Role, &user.MustChangePassword,
		&user.DisabledAt, &user.LastLoginAt, &user.CreatedAt, &user.UpdatedAt)
	return user, err
}

// LockSetup takes a transaction-scoped lock so two concurrent setup requests cannot both create
// an administrator. It must run inside Store.InTx.
func (q *Queries) LockSetup(ctx context.Context) error {
	if _, err := q.db.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(setupLockKey)); err != nil {
		return translateError(err, "lock setup")
	}
	return nil
}

// CountUsers returns the number of accounts.
func (q *Queries) CountUsers(ctx context.Context) (int, error) {
	var count int
	if err := q.db.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&count); err != nil {
		return 0, translateError(err, "count users")
	}
	return count, nil
}

// CreateUser inserts an account. It returns ErrConflict when the username is taken.
func (q *Queries) CreateUser(ctx context.Context, input NewUser) (User, error) {
	row := q.db.QueryRow(ctx, `
		INSERT INTO users (username, password_hash, role, must_change_password)
		VALUES ($1, $2, $3, $4)
		RETURNING `+userColumns,
		input.Username, input.PasswordHash, input.Role, input.MustChangePassword)
	user, err := scanUser(row)
	if err != nil {
		return User{}, translateError(err, "create user")
	}
	return user, nil
}

// GetUserByUsername returns the account with the given (normalised) username.
func (q *Queries) GetUserByUsername(ctx context.Context, username string) (User, error) {
	user, err := scanUser(q.db.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE username = $1`, username))
	if err != nil {
		return User{}, translateError(err, "get user by username")
	}
	return user, nil
}

// GetUserByID returns the account with the given id.
func (q *Queries) GetUserByID(ctx context.Context, id string) (User, error) {
	user, err := scanUser(q.db.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE id = $1::uuid`, id))
	if err != nil {
		return User{}, translateError(err, "get user by id")
	}
	return user, nil
}

// ListUsers returns one page of accounts ordered by username, plus the total number of accounts.
func (q *Queries) ListUsers(ctx context.Context, limit, offset int) ([]User, int, error) {
	total, err := q.CountUsers(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := q.db.Query(ctx, `SELECT `+userColumns+` FROM users ORDER BY username LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, translateError(err, "list users")
	}
	defer rows.Close()

	users := make([]User, 0, limit)
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, 0, translateError(err, "scan user")
		}
		users = append(users, user)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, translateError(err, "list users")
	}
	return users, total, nil
}

// LockActiveAdmins locks the rows of all enabled administrators and returns their ids. Run it
// inside Store.InTx before demoting, disabling or deleting a user, so two concurrent requests
// cannot remove the last administrator between them.
func (q *Queries) LockActiveAdmins(ctx context.Context) ([]string, error) {
	rows, err := q.db.Query(ctx, `
		SELECT id::text FROM users
		WHERE role = 'admin' AND disabled_at IS NULL
		ORDER BY id
		FOR UPDATE`)
	if err != nil {
		return nil, translateError(err, "lock administrators")
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, translateError(err, "scan administrator")
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, translateError(err, "lock administrators")
	}
	return ids, nil
}

// SetUserRole changes the role of an account.
func (q *Queries) SetUserRole(ctx context.Context, id, role string) (User, error) {
	return q.updateUser(ctx, "set user role",
		`UPDATE users SET role = $2, updated_at = now() WHERE id = $1::uuid RETURNING `+userColumns, id, role)
}

// DisableUser blocks an account from signing in.
func (q *Queries) DisableUser(ctx context.Context, id string, at time.Time) (User, error) {
	return q.updateUser(ctx, "disable user",
		`UPDATE users SET disabled_at = $2, updated_at = now() WHERE id = $1::uuid RETURNING `+userColumns, id, at)
}

// EnableUser lifts a block set by DisableUser.
func (q *Queries) EnableUser(ctx context.Context, id string) (User, error) {
	return q.updateUser(ctx, "enable user",
		`UPDATE users SET disabled_at = NULL, updated_at = now() WHERE id = $1::uuid RETURNING `+userColumns, id)
}

// SetUserPassword replaces the password hash and the must-change flag of an account.
func (q *Queries) SetUserPassword(ctx context.Context, id string, update PasswordUpdate) (User, error) {
	return q.updateUser(ctx, "set user password", `
		UPDATE users SET password_hash = $2, must_change_password = $3, updated_at = now()
		WHERE id = $1::uuid RETURNING `+userColumns,
		id, update.PasswordHash, update.MustChangePassword)
}

// RecordLogin stores the time of a successful sign-in.
func (q *Queries) RecordLogin(ctx context.Context, id string, at time.Time) error {
	if _, err := q.db.Exec(ctx, `UPDATE users SET last_login_at = $2 WHERE id = $1::uuid`, id, at); err != nil {
		return translateError(err, "record login")
	}
	return nil
}

// DeleteUser removes an account; its sessions are removed by the foreign key cascade.
func (q *Queries) DeleteUser(ctx context.Context, id string) error {
	tag, err := q.db.Exec(ctx, `DELETE FROM users WHERE id = $1::uuid`, id)
	if err != nil {
		return translateError(err, "delete user")
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (q *Queries) updateUser(ctx context.Context, operation, sql string, args ...any) (User, error) {
	user, err := scanUser(q.db.QueryRow(ctx, sql, args...))
	if err != nil {
		return User{}, translateError(err, operation)
	}
	return user, nil
}
