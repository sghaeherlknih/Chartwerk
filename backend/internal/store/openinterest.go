package store

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"backend/internal/market"
)

// SaveOpenInterest stores readings of a contract (each time once); a reading recorded before is
// replaced.
func (q *Queries) SaveOpenInterest(ctx context.Context, symbol string, points []market.OpenInterestPoint) error {
	times := make([]time.Time, len(points))
	interests := make([]float64, len(points))
	values := make([]float64, len(points))
	for i, point := range points {
		times[i], interests[i], values[i] = time.Unix(point.Time, 0), point.OpenInterest, point.Value
	}
	_, err := q.db.Exec(ctx, `
		INSERT INTO open_interest_readings (symbol, taken_at, open_interest, value)
		SELECT $1, reading.taken_at, reading.open_interest, reading.value
		FROM unnest($2::timestamptz[], $3::double precision[], $4::double precision[]) AS reading (taken_at, open_interest, value)
		ON CONFLICT (symbol, taken_at) DO UPDATE
		SET open_interest = EXCLUDED.open_interest, value = EXCLUDED.value`,
		symbol, times, interests, values)
	if err != nil {
		return translateError(err, "save open interest")
	}
	return nil
}

// NewestOpenInterest returns the time of the newest recorded reading of a contract, the zero time
// when there is none.
func (q *Queries) NewestOpenInterest(ctx context.Context, symbol string) (time.Time, error) {
	var newest *time.Time
	if err := q.db.QueryRow(ctx, `SELECT max(taken_at) FROM open_interest_readings WHERE symbol = $1`, symbol).Scan(&newest); err != nil {
		return time.Time{}, translateError(err, "find newest open interest")
	}
	if newest == nil {
		return time.Time{}, nil
	}
	return *newest, nil
}

// OpenInterestReadings returns the readings of a contract whose times are multiples of every
// (counted from the Unix epoch, like the provider's periods): at most limit, the newest ones,
// oldest first.
func (q *Queries) OpenInterestReadings(ctx context.Context, symbol string, every time.Duration, limit int) ([]market.OpenInterestPoint, error) {
	rows, err := q.db.Query(ctx, `
		SELECT extract(epoch FROM taken_at)::bigint, open_interest, value
		FROM open_interest_readings
		WHERE symbol = $1 AND extract(epoch FROM taken_at)::bigint % $2 = 0
		ORDER BY taken_at DESC
		LIMIT $3`,
		symbol, int64(every/time.Second), limit)
	if err != nil {
		return nil, translateError(err, "list open interest")
	}
	points, err := collect(rows, func(row pgx.Row) (market.OpenInterestPoint, error) {
		var point market.OpenInterestPoint
		err := row.Scan(&point.Time, &point.OpenInterest, &point.Value)
		return point, err
	}, "list open interest")
	if err != nil {
		return nil, err
	}
	slices.Reverse(points)
	return points, nil
}

// DeleteOpenInterestBefore deletes the readings taken before the given time.
func (q *Queries) DeleteOpenInterestBefore(ctx context.Context, before time.Time) (int64, error) {
	tag, err := q.db.Exec(ctx, `DELETE FROM open_interest_readings WHERE taken_at < $1`, before)
	if err != nil {
		return 0, translateError(err, "delete old open interest")
	}
	return tag.RowsAffected(), nil
}
