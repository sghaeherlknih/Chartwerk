package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// ScriptRow is a stored ChartScript.
type ScriptRow struct {
	ID        string
	Name      string
	Source    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

const scriptColumns = `id::text, name, source, created_at, updated_at`

func scanScript(row pgx.Row) (ScriptRow, error) {
	var script ScriptRow
	err := row.Scan(&script.ID, &script.Name, &script.Source, &script.CreatedAt, &script.UpdatedAt)
	return script, err
}

// ListScripts returns the user's scripts, oldest first. Filtering by user id is the object-level
// authorization for reads.
func (q *Queries) ListScripts(ctx context.Context, userID string) ([]ScriptRow, error) {
	rows, err := q.db.Query(ctx, `SELECT `+scriptColumns+` FROM scripts WHERE user_id = $1::uuid ORDER BY created_at, id`, userID)
	if err != nil {
		return nil, translateError(err, "list scripts")
	}
	return collect(rows, scanScript, "list scripts")
}

// CountScripts returns how many scripts a user has.
func (q *Queries) CountScripts(ctx context.Context, userID string) (int, error) {
	var count int
	if err := q.db.QueryRow(ctx, `SELECT count(*) FROM scripts WHERE user_id = $1::uuid`, userID).Scan(&count); err != nil {
		return 0, translateError(err, "count scripts")
	}
	return count, nil
}

// CreateScript stores a new script for the user.
func (q *Queries) CreateScript(ctx context.Context, userID, name, source string) (ScriptRow, error) {
	script, err := scanScript(q.db.QueryRow(ctx, `INSERT INTO scripts (user_id, name, source) VALUES ($1::uuid, $2, $3) RETURNING `+scriptColumns, userID, name, source))
	if err != nil {
		return ScriptRow{}, translateError(err, "create script")
	}
	return script, nil
}

// UpdateScript replaces name and source of one of the user's scripts; ErrNotFound if the user has
// none with this id.
func (q *Queries) UpdateScript(ctx context.Context, userID, id, name, source string) (ScriptRow, error) {
	script, err := scanScript(q.db.QueryRow(ctx, `
		UPDATE scripts SET name = $3, source = $4, updated_at = now()
		WHERE id = $1::uuid AND user_id = $2::uuid
		RETURNING `+scriptColumns, id, userID, name, source))
	if err != nil {
		return ScriptRow{}, translateError(err, "update script")
	}
	return script, nil
}

// DeleteScript removes one of the user's scripts; ErrNotFound if the user has none with this id.
func (q *Queries) DeleteScript(ctx context.Context, userID, id string) error {
	tag, err := q.db.Exec(ctx, `DELETE FROM scripts WHERE id = $1::uuid AND user_id = $2::uuid`, id, userID)
	if err != nil {
		return translateError(err, "delete script")
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
