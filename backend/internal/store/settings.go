package store

import (
	"context"
	"encoding/json"
	"time"
)

// SettingsRow is a stored settings document.
type SettingsRow struct {
	Data      json.RawMessage
	UpdatedAt time.Time
}

// GetSettings returns one settings document of a user; ErrNotFound if none was saved yet.
func (q *Queries) GetSettings(ctx context.Context, userID, name string) (SettingsRow, error) {
	var row SettingsRow
	err := q.db.QueryRow(ctx, `SELECT data, updated_at FROM user_settings WHERE user_id = $1::uuid AND name = $2`, userID, name).
		Scan(&row.Data, &row.UpdatedAt)
	if err != nil {
		return SettingsRow{}, translateError(err, "get settings")
	}
	return row, nil
}

// SaveSettings creates or replaces one settings document of a user.
func (q *Queries) SaveSettings(ctx context.Context, userID, name string, data json.RawMessage) (SettingsRow, error) {
	var row SettingsRow
	err := q.db.QueryRow(ctx, `
		INSERT INTO user_settings (user_id, name, data) VALUES ($1::uuid, $2, $3)
		ON CONFLICT (user_id, name) DO UPDATE SET data = EXCLUDED.data, updated_at = now()
		RETURNING data, updated_at`, userID, name, data).Scan(&row.Data, &row.UpdatedAt)
	if err != nil {
		return SettingsRow{}, translateError(err, "save settings")
	}
	return row, nil
}
