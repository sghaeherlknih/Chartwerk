package store

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"backend/internal/market"
)

// SaveLiquidations stores received liquidations; one received before (same contract, time and
// side) is kept.
func (q *Queries) SaveLiquidations(ctx context.Context, liquidations []market.Liquidation) error {
	symbols := make([]string, len(liquidations))
	times := make([]time.Time, len(liquidations))
	sides := make([]string, len(liquidations))
	prices := make([]float64, len(liquidations))
	quantities := make([]float64, len(liquidations))
	for i, liquidation := range liquidations {
		symbols[i], times[i], sides[i] = liquidation.Symbol, liquidation.Time, liquidation.Side
		prices[i], quantities[i] = liquidation.Price, liquidation.Quantity
	}
	_, err := q.db.Exec(ctx, `
		INSERT INTO liquidations (symbol, traded_at, side, price, quantity)
		SELECT * FROM unnest($1::text[], $2::timestamptz[], $3::text[], $4::double precision[], $5::double precision[])
		ON CONFLICT (symbol, traded_at, side) DO NOTHING`,
		symbols, times, sides, prices, quantities)
	if err != nil {
		return translateError(err, "save liquidations")
	}
	return nil
}

// DeleteLiquidationsBefore deletes the liquidations traded before the given time.
func (q *Queries) DeleteLiquidationsBefore(ctx context.Context, before time.Time) (int64, error) {
	tag, err := q.db.Exec(ctx, `DELETE FROM liquidations WHERE traded_at < $1`, before)
	if err != nil {
		return 0, translateError(err, "delete old liquidations")
	}
	return tag.RowsAffected(), nil
}

// LiquidationBins sums the liquidations of a contract per side in periods of length bin (aligned
// to the Unix epoch) between from (inclusive) and to (exclusive): at most limit sums - the newest
// ones - oldest first. Each sum carries the start of its period as its time.
func (q *Queries) LiquidationBins(ctx context.Context, symbol string, bin time.Duration, from, to time.Time, limit int) ([]market.LiquidationBin, error) {
	rows, err := q.db.Query(ctx, `
		SELECT date_bin(make_interval(secs => $2), traded_at, TIMESTAMPTZ '1970-01-01 00:00:00+00') AS period,
		       side, count(*), sum(quantity), sum(price * quantity)
		FROM liquidations
		WHERE symbol = $1 AND traded_at >= $3 AND traded_at < $4
		GROUP BY period, side
		ORDER BY period DESC, side DESC
		LIMIT $5`,
		symbol, bin.Seconds(), from, to, limit)
	if err != nil {
		return nil, translateError(err, "list liquidations")
	}
	bins, err := collect(rows, func(row pgx.Row) (market.LiquidationBin, error) {
		var bin market.LiquidationBin
		err := row.Scan(&bin.Time, &bin.Side, &bin.Count, &bin.Quantity, &bin.Value)
		return bin, err
	}, "list liquidations")
	if err != nil {
		return nil, err
	}
	slices.Reverse(bins)
	return bins, nil
}
