package store

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"backend/internal/market"
)

// SaveOrderBook stores one recorded book; a second recording of the same minute replaces it.
func (q *Queries) SaveOrderBook(ctx context.Context, snapshot market.OrderBookSnapshot) error {
	_, err := q.db.Exec(ctx, `
		INSERT INTO orderbook_snapshots (symbol, taken_at, step, bids_from, bids, asks_from, asks)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (symbol, taken_at) DO UPDATE
		SET step = EXCLUDED.step, bids_from = EXCLUDED.bids_from, bids = EXCLUDED.bids,
		    asks_from = EXCLUDED.asks_from, asks = EXCLUDED.asks`,
		snapshot.Symbol, snapshot.Time, snapshot.Step, snapshot.BidsFrom, snapshot.Bids, snapshot.AsksFrom, snapshot.Asks)
	if err != nil {
		return translateError(err, "save order book")
	}
	return nil
}

// DeleteOrderBooksBefore deletes the books recorded before the given time.
func (q *Queries) DeleteOrderBooksBefore(ctx context.Context, before time.Time) (int64, error) {
	tag, err := q.db.Exec(ctx, `DELETE FROM orderbook_snapshots WHERE taken_at < $1`, before)
	if err != nil {
		return 0, translateError(err, "delete old order books")
	}
	return tag.RowsAffected(), nil
}

// OrderBookColumns returns the newest book of each period of length bin (aligned to the Unix
// epoch) between from (inclusive) and to (exclusive), at most limit periods - the newest ones -
// oldest first. Each book carries the start of its period as its time.
func (q *Queries) OrderBookColumns(ctx context.Context, symbol string, bin time.Duration, from, to time.Time, limit int) ([]market.OrderBookSnapshot, error) {
	rows, err := q.db.Query(ctx, `
		SELECT DISTINCT ON (period)
		       date_bin(make_interval(secs => $2), taken_at, TIMESTAMPTZ '1970-01-01 00:00:00+00') AS period,
		       step, bids_from, bids, asks_from, asks
		FROM orderbook_snapshots
		WHERE symbol = $1 AND taken_at >= $3 AND taken_at < $4
		ORDER BY period DESC, taken_at DESC
		LIMIT $5`,
		symbol, bin.Seconds(), from, to, limit)
	if err != nil {
		return nil, translateError(err, "list order books")
	}
	columns, err := collect(rows, func(row pgx.Row) (market.OrderBookSnapshot, error) {
		snapshot := market.OrderBookSnapshot{Symbol: symbol}
		err := row.Scan(&snapshot.Time, &snapshot.Step, &snapshot.BidsFrom, &snapshot.Bids, &snapshot.AsksFrom, &snapshot.Asks)
		return snapshot, err
	}, "list order books")
	if err != nil {
		return nil, err
	}
	slices.Reverse(columns)
	return columns, nil
}
