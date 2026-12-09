package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"backend/internal/market"
)

// SaveDerivativesReadings stores readings of an asset's perpetuals; a reading of the same contract
// and time recorded before is replaced, except that a reading without funding (from a venue's
// history) keeps the funding recorded before. A reading that comes twice in one call (pages of a
// venue's history may overlap) is stored once.
func (q *Queries) SaveDerivativesReadings(ctx context.Context, asset string, readings []market.VenueReading) error {
	venues := make([]string, len(readings))
	contracts := make([]string, len(readings))
	times := make([]time.Time, len(readings))
	interests := make([]float64, len(readings))
	fundings := make([]*float64, len(readings))
	for i, reading := range readings {
		venues[i], contracts[i], times[i] = reading.Venue, reading.Contract, reading.Time
		interests[i], fundings[i] = reading.OpenInterest, reading.Funding
	}
	_, err := q.db.Exec(ctx, `
		INSERT INTO derivatives_readings (asset, venue, contract, taken_at, open_interest, funding)
		SELECT DISTINCT ON (reading.venue, reading.contract, reading.taken_at)
		       $1, reading.venue, reading.contract, reading.taken_at, reading.open_interest, reading.funding
		FROM unnest($2::text[], $3::text[], $4::timestamptz[], $5::double precision[], $6::double precision[])
			AS reading (venue, contract, taken_at, open_interest, funding)
		ORDER BY reading.venue, reading.contract, reading.taken_at, reading.funding NULLS LAST
		ON CONFLICT (asset, venue, contract, taken_at) DO UPDATE
		SET open_interest = EXCLUDED.open_interest,
		    funding = coalesce(EXCLUDED.funding, derivatives_readings.funding)`,
		asset, venues, contracts, times, interests, fundings)
	if err != nil {
		return translateError(err, "save derivatives readings")
	}
	return nil
}

// NewestDerivativesReading returns the time of the newest reading of an asset, the zero time when
// there is none.
func (q *Queries) NewestDerivativesReading(ctx context.Context, asset string) (time.Time, error) {
	var newest *time.Time
	if err := q.db.QueryRow(ctx, `SELECT max(taken_at) FROM derivatives_readings WHERE asset = $1`, asset).Scan(&newest); err != nil {
		return time.Time{}, translateError(err, "find newest derivatives reading")
	}
	if newest == nil {
		return time.Time{}, nil
	}
	return *newest, nil
}

// DerivativesReadings returns the last reading of each of an asset's contracts in every period of
// length bin (aligned to the Unix epoch) between from (inclusive) and to (exclusive), at most limit
// of them, oldest first.
func (q *Queries) DerivativesReadings(ctx context.Context, asset string, bin time.Duration, from, to time.Time, limit int) ([]market.VenueReading, error) {
	rows, err := q.db.Query(ctx, `
		SELECT venue, contract, taken_at, open_interest, funding
		FROM (
			SELECT DISTINCT ON (venue, contract, period) venue, contract, taken_at, open_interest, funding
			FROM (
				SELECT *, date_bin(make_interval(secs => $2), taken_at, TIMESTAMPTZ '1970-01-01 00:00:00+00') AS period
				FROM derivatives_readings
				WHERE asset = $1 AND taken_at >= $3 AND taken_at < $4
			) AS binned
			ORDER BY venue, contract, period, taken_at DESC
		) AS last_of_period
		ORDER BY taken_at, venue, contract
		LIMIT $5`,
		asset, bin.Seconds(), from, to, limit)
	if err != nil {
		return nil, translateError(err, "list derivatives readings")
	}
	return collect(rows, func(row pgx.Row) (market.VenueReading, error) {
		var reading market.VenueReading
		err := row.Scan(&reading.Venue, &reading.Contract, &reading.Time, &reading.OpenInterest, &reading.Funding)
		return reading, err
	}, "list derivatives readings")
}

// ThinDerivativesReadings deletes the readings taken before the given time that are not on a full
// hour.
func (q *Queries) ThinDerivativesReadings(ctx context.Context, before time.Time) (int64, error) {
	tag, err := q.db.Exec(ctx, `
		DELETE FROM derivatives_readings
		WHERE taken_at < $1 AND taken_at <> date_trunc('hour', taken_at)`, before)
	if err != nil {
		return 0, translateError(err, "thin derivatives readings")
	}
	return tag.RowsAffected(), nil
}

// DeleteDerivativesReadingsBefore deletes the readings taken before the given time.
func (q *Queries) DeleteDerivativesReadingsBefore(ctx context.Context, before time.Time) (int64, error) {
	tag, err := q.db.Exec(ctx, `DELETE FROM derivatives_readings WHERE taken_at < $1`, before)
	if err != nil {
		return 0, translateError(err, "delete old derivatives readings")
	}
	return tag.RowsAffected(), nil
}
