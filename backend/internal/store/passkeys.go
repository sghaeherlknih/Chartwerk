package store

import (
	"context"
	"time"
)

// PasskeyInfo describes one passkey to its owner. It carries no key material.
type PasskeyInfo struct {
	ID         string
	Name       string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// NewPasskey holds the values for InsertPasskey. Credential is the library's JSON document of the
// credential (public key, counter, flags); the store does not interpret it.
// Data classification: Confidential.
type NewPasskey struct {
	UserID       string
	CredentialID []byte
	Credential   []byte
	Name         string
	// LastUsedAt is set when the new passkey already completes a sign-in (the first enrollment).
	LastUsedAt *time.Time
}

// LockUser takes a row lock on the account for the rest of the transaction, so two requests that
// check and change its passkeys cannot interleave. It must run inside Store.InTx and returns
// ErrNotFound for an unknown account.
func (q *Queries) LockUser(ctx context.Context, userID string) error {
	var id string
	err := q.db.QueryRow(ctx, `SELECT id::text FROM users WHERE id = $1::uuid FOR UPDATE`, userID).Scan(&id)
	if err != nil {
		return translateError(err, "lock user")
	}
	return nil
}

// ListPasskeyCredentials returns the credential documents of all passkeys of the user, oldest first.
func (q *Queries) ListPasskeyCredentials(ctx context.Context, userID string) ([][]byte, error) {
	rows, err := q.db.Query(ctx, `SELECT credential FROM passkeys WHERE user_id = $1::uuid ORDER BY created_at, id`, userID)
	if err != nil {
		return nil, translateError(err, "list passkey credentials")
	}
	defer rows.Close()
	credentials := make([][]byte, 0)
	for rows.Next() {
		var credential []byte
		if err := rows.Scan(&credential); err != nil {
			return nil, translateError(err, "scan passkey credential")
		}
		credentials = append(credentials, credential)
	}
	if err := rows.Err(); err != nil {
		return nil, translateError(err, "list passkey credentials")
	}
	return credentials, nil
}

// CountPasskeys returns how many passkeys the user has.
func (q *Queries) CountPasskeys(ctx context.Context, userID string) (int, error) {
	var count int
	if err := q.db.QueryRow(ctx, `SELECT count(*) FROM passkeys WHERE user_id = $1::uuid`, userID).Scan(&count); err != nil {
		return 0, translateError(err, "count passkeys")
	}
	return count, nil
}

// CountPasskeysByUser returns the number of passkeys for each of the given accounts. Accounts
// without a passkey are missing from the map.
func (q *Queries) CountPasskeysByUser(ctx context.Context, userIDs []string) (map[string]int, error) {
	counts := make(map[string]int, len(userIDs))
	if len(userIDs) == 0 {
		return counts, nil
	}
	rows, err := q.db.Query(ctx, `
		SELECT user_id::text, count(*) FROM passkeys WHERE user_id = ANY($1::uuid[]) GROUP BY user_id`, userIDs)
	if err != nil {
		return nil, translateError(err, "count passkeys by user")
	}
	defer rows.Close()
	for rows.Next() {
		var userID string
		var count int
		if err := rows.Scan(&userID, &count); err != nil {
			return nil, translateError(err, "scan passkey count")
		}
		counts[userID] = count
	}
	if err := rows.Err(); err != nil {
		return nil, translateError(err, "count passkeys by user")
	}
	return counts, nil
}

// InsertPasskey stores a passkey. It returns ErrConflict when this device key is registered
// already, for this or any other account.
func (q *Queries) InsertPasskey(ctx context.Context, input NewPasskey) error {
	_, err := q.db.Exec(ctx, `
		INSERT INTO passkeys (user_id, credential_id, credential, name, last_used_at) VALUES ($1::uuid, $2, $3, $4, $5)`,
		input.UserID, input.CredentialID, input.Credential, input.Name, input.LastUsedAt)
	if err != nil {
		return translateError(err, "insert passkey")
	}
	return nil
}

// RecordPasskeyUse saves the credential document after a successful second step (its signature
// counter has changed) and notes the time. It returns ErrNotFound when the passkey does not
// belong to the user.
func (q *Queries) RecordPasskeyUse(ctx context.Context, userID string, credentialID, credential []byte, at time.Time) error {
	tag, err := q.db.Exec(ctx, `
		UPDATE passkeys SET credential = $3, last_used_at = $4 WHERE user_id = $1::uuid AND credential_id = $2`,
		userID, credentialID, credential, at)
	if err != nil {
		return translateError(err, "record passkey use")
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ListPasskeys returns the passkeys of the user, oldest first.
func (q *Queries) ListPasskeys(ctx context.Context, userID string) ([]PasskeyInfo, error) {
	rows, err := q.db.Query(ctx, `
		SELECT id::text, name, created_at, last_used_at FROM passkeys WHERE user_id = $1::uuid ORDER BY created_at, id`,
		userID)
	if err != nil {
		return nil, translateError(err, "list passkeys")
	}
	defer rows.Close()
	passkeys := make([]PasskeyInfo, 0)
	for rows.Next() {
		var passkey PasskeyInfo
		if err := rows.Scan(&passkey.ID, &passkey.Name, &passkey.CreatedAt, &passkey.LastUsedAt); err != nil {
			return nil, translateError(err, "scan passkey")
		}
		passkeys = append(passkeys, passkey)
	}
	if err := rows.Err(); err != nil {
		return nil, translateError(err, "list passkeys")
	}
	return passkeys, nil
}

// RenamePasskey changes the name of one passkey of the user. It returns ErrNotFound when the user
// has no passkey with this id.
func (q *Queries) RenamePasskey(ctx context.Context, userID, passkeyID, name string) (PasskeyInfo, error) {
	var passkey PasskeyInfo
	err := q.db.QueryRow(ctx, `
		UPDATE passkeys SET name = $3 WHERE id = $2::uuid AND user_id = $1::uuid
		RETURNING id::text, name, created_at, last_used_at`,
		userID, passkeyID, name).Scan(&passkey.ID, &passkey.Name, &passkey.CreatedAt, &passkey.LastUsedAt)
	if err != nil {
		return PasskeyInfo{}, translateError(err, "rename passkey")
	}
	return passkey, nil
}

// DeletePasskey removes one passkey of the user. It returns ErrNotFound when the user has no
// passkey with this id. The caller enforces that the last passkey stays.
func (q *Queries) DeletePasskey(ctx context.Context, userID, passkeyID string) error {
	tag, err := q.db.Exec(ctx, `DELETE FROM passkeys WHERE id = $2::uuid AND user_id = $1::uuid`, userID, passkeyID)
	if err != nil {
		return translateError(err, "delete passkey")
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteUserPasskeys removes every passkey and recovery code of the user and returns how many
// passkeys were removed.
func (q *Queries) DeleteUserPasskeys(ctx context.Context, userID string) (int64, error) {
	tag, err := q.db.Exec(ctx, `DELETE FROM passkeys WHERE user_id = $1::uuid`, userID)
	if err != nil {
		return 0, translateError(err, "delete user passkeys")
	}
	if _, err := q.db.Exec(ctx, `DELETE FROM recovery_codes WHERE user_id = $1::uuid`, userID); err != nil {
		return 0, translateError(err, "delete user recovery codes")
	}
	return tag.RowsAffected(), nil
}

// ReplaceRecoveryCodes invalidates every recovery code of the user, used or not, and stores the
// given hashes instead. Run it inside Store.InTx so that both happen or neither.
func (q *Queries) ReplaceRecoveryCodes(ctx context.Context, userID string, codeHashes []string) error {
	if _, err := q.db.Exec(ctx, `DELETE FROM recovery_codes WHERE user_id = $1::uuid`, userID); err != nil {
		return translateError(err, "clear recovery codes")
	}
	_, err := q.db.Exec(ctx, `INSERT INTO recovery_codes (user_id, code_hash) SELECT $1::uuid, unnest($2::text[])`,
		userID, codeHashes)
	if err != nil {
		return translateError(err, "store recovery codes")
	}
	return nil
}

// CountUnusedRecoveryCodes returns how many recovery codes the user has left.
func (q *Queries) CountUnusedRecoveryCodes(ctx context.Context, userID string) (int, error) {
	var unused int
	err := q.db.QueryRow(ctx, `SELECT count(*) FROM recovery_codes WHERE user_id = $1::uuid AND used_at IS NULL`,
		userID).Scan(&unused)
	if err != nil {
		return 0, translateError(err, "count recovery codes")
	}
	return unused, nil
}

// ConsumeRecoveryCode marks the user's unused recovery code with this hash as used and reports
// whether there was one. A code is consumed only once, even when two requests present it at the
// same moment.
func (q *Queries) ConsumeRecoveryCode(ctx context.Context, userID, codeHash string, at time.Time) (bool, error) {
	tag, err := q.db.Exec(ctx, `
		UPDATE recovery_codes SET used_at = $3 WHERE user_id = $1::uuid AND code_hash = $2 AND used_at IS NULL`,
		userID, codeHash, at)
	if err != nil {
		return false, translateError(err, "consume recovery code")
	}
	return tag.RowsAffected() == 1, nil
}
