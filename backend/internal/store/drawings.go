package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// DrawingRow is a stored drawing: its id, symbol and the validated JSON document.
type DrawingRow struct {
	ID     string
	Symbol string
	Data   json.RawMessage
}

// ListDrawings returns up to limit drawings of one user and symbol, oldest first.
// Filtering by user id here is the object-level authorization for reads.
func (q *Queries) ListDrawings(ctx context.Context, userID, symbol string, limit int) ([]DrawingRow, error) {
	rows, err := q.db.Query(ctx, `
		SELECT id::text, symbol, data FROM drawings
		WHERE user_id = $1::uuid AND symbol = $2
		ORDER BY created_at, id
		LIMIT $3`, userID, symbol, limit)
	if err != nil {
		return nil, translateError(err, "list drawings")
	}
	defer rows.Close()
	drawings := make([]DrawingRow, 0)
	for rows.Next() {
		var row DrawingRow
		if err := rows.Scan(&row.ID, &row.Symbol, &row.Data); err != nil {
			return nil, translateError(err, "scan drawing")
		}
		drawings = append(drawings, row)
	}
	if err := rows.Err(); err != nil {
		return nil, translateError(err, "list drawings")
	}
	return drawings, nil
}

// CountDrawings returns how many drawings a user has in total and for one symbol.
func (q *Queries) CountDrawings(ctx context.Context, userID, symbol string) (total, forSymbol int, err error) {
	err = q.db.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE symbol = $2)
		FROM drawings WHERE user_id = $1::uuid`, userID, symbol).Scan(&total, &forSymbol)
	if err != nil {
		return 0, 0, translateError(err, "count drawings")
	}
	return total, forSymbol, nil
}

// DrawingExists reports whether the user owns a drawing with this id.
func (q *Queries) DrawingExists(ctx context.Context, userID, id string) (bool, error) {
	var exists bool
	err := q.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM drawings WHERE id = $1::uuid AND user_id = $2::uuid)`, id, userID).Scan(&exists)
	if err != nil {
		return false, translateError(err, "check drawing")
	}
	return exists, nil
}

// SaveDrawing creates the drawing or replaces the user's existing one with the same id.
//
// If the id already belongs to another user, nothing is written and ErrNotFound is returned, so
// nobody can overwrite (or detect) someone else's drawing by guessing its id.
func (q *Queries) SaveDrawing(ctx context.Context, userID string, row DrawingRow) error {
	tag, err := q.db.Exec(ctx, `
		INSERT INTO drawings (id, user_id, symbol, data)
		VALUES ($1::uuid, $2::uuid, $3, $4)
		ON CONFLICT (id) DO UPDATE
		SET symbol = EXCLUDED.symbol, data = EXCLUDED.data, updated_at = now()
		WHERE drawings.user_id = EXCLUDED.user_id`,
		row.ID, userID, row.Symbol, row.Data)
	if err != nil {
		return translateError(err, "save drawing")
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteDrawing removes one of the user's drawings; ErrNotFound if the user has none with this id.
func (q *Queries) DeleteDrawing(ctx context.Context, userID, id string) error {
	tag, err := q.db.Exec(ctx, `DELETE FROM drawings WHERE id = $1::uuid AND user_id = $2::uuid`, id, userID)
	if err != nil {
		return translateError(err, "delete drawing")
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteSymbolDrawings removes all of the user's drawings on one symbol and returns how many.
func (q *Queries) DeleteSymbolDrawings(ctx context.Context, userID, symbol string) (int64, error) {
	tag, err := q.db.Exec(ctx, `DELETE FROM drawings WHERE user_id = $1::uuid AND symbol = $2`, userID, symbol)
	if err != nil {
		return 0, fmt.Errorf("delete symbol drawings: %w", err)
	}
	return tag.RowsAffected(), nil
}
