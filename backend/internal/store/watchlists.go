package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// WatchlistRow is a stored watchlist with its ordered symbols.
type WatchlistRow struct {
	ID        string
	Name      string
	Symbols   []string
	CreatedAt time.Time
}

// WatchlistChanges holds the fields to change; nil fields stay as they are.
type WatchlistChanges struct {
	Name    *string
	Symbols []string // nil keeps the symbols; an empty slice clears them
}

const watchlistColumns = `id::text, name, symbols, created_at`

func scanWatchlist(row pgx.Row) (WatchlistRow, error) {
	var list WatchlistRow
	err := row.Scan(&list.ID, &list.Name, &list.Symbols, &list.CreatedAt)
	if list.Symbols == nil {
		list.Symbols = []string{}
	}
	return list, err
}

// ListWatchlists returns the user's watchlists, oldest first. Filtering by user id is the
// object-level authorization for reads.
func (q *Queries) ListWatchlists(ctx context.Context, userID string) ([]WatchlistRow, error) {
	rows, err := q.db.Query(ctx, `SELECT `+watchlistColumns+` FROM watchlists WHERE user_id = $1::uuid ORDER BY created_at, id`, userID)
	if err != nil {
		return nil, translateError(err, "list watchlists")
	}
	defer rows.Close()
	lists := make([]WatchlistRow, 0)
	for rows.Next() {
		list, err := scanWatchlist(rows)
		if err != nil {
			return nil, translateError(err, "scan watchlist")
		}
		lists = append(lists, list)
	}
	if err := rows.Err(); err != nil {
		return nil, translateError(err, "list watchlists")
	}
	return lists, nil
}

// CountWatchlists returns how many watchlists a user has.
func (q *Queries) CountWatchlists(ctx context.Context, userID string) (int, error) {
	var count int
	if err := q.db.QueryRow(ctx, `SELECT count(*) FROM watchlists WHERE user_id = $1::uuid`, userID).Scan(&count); err != nil {
		return 0, translateError(err, "count watchlists")
	}
	return count, nil
}

// CreateWatchlist stores a new watchlist for the user.
func (q *Queries) CreateWatchlist(ctx context.Context, userID, name string, symbols []string) (WatchlistRow, error) {
	if symbols == nil {
		symbols = []string{}
	}
	list, err := scanWatchlist(q.db.QueryRow(ctx, `
		INSERT INTO watchlists (user_id, name, symbols) VALUES ($1::uuid, $2, $3)
		RETURNING `+watchlistColumns, userID, name, symbols))
	if err != nil {
		return WatchlistRow{}, translateError(err, "create watchlist")
	}
	return list, nil
}

// UpdateWatchlist renames a watchlist or replaces its symbols; ErrNotFound if the user has none
// with this id.
func (q *Queries) UpdateWatchlist(ctx context.Context, userID, id string, changes WatchlistChanges) (WatchlistRow, error) {
	list, err := scanWatchlist(q.db.QueryRow(ctx, `
		UPDATE watchlists SET
			name = coalesce($3, name),
			symbols = coalesce($4, symbols),
			updated_at = now()
		WHERE id = $1::uuid AND user_id = $2::uuid
		RETURNING `+watchlistColumns, id, userID, changes.Name, changes.Symbols))
	if err != nil {
		return WatchlistRow{}, translateError(err, "update watchlist")
	}
	return list, nil
}

// DeleteWatchlist removes one of the user's watchlists; ErrNotFound if the user has none with
// this id.
func (q *Queries) DeleteWatchlist(ctx context.Context, userID, id string) error {
	tag, err := q.db.Exec(ctx, `DELETE FROM watchlists WHERE id = $1::uuid AND user_id = $2::uuid`, id, userID)
	if err != nil {
		return translateError(err, "delete watchlist")
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
