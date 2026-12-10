package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// AlertRow is a stored alert. Price is the level of the watched metric: a price, or a figure
// of the pair's derivatives in percent.
type AlertRow struct {
	ID              string
	UserID          string
	Symbol          string
	Metric          string
	Condition       string
	Price           float64
	Frequency       string
	Message         string
	Status          string
	TriggerCount    int
	LastTriggeredAt *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// NewAlert holds the fields of an alert to create.
type NewAlert struct {
	Symbol string
	// Metric is what the alert watches; empty means the price.
	Metric    string
	Condition string
	Price     float64
	Frequency string
	Message   string
}

// AlertChanges holds the fields of an alert to change; nil fields stay as they are.
type AlertChanges struct {
	Condition *string
	Price     *float64
	Frequency *string
	Message   *string
	Status    *string
}

// AlertEventRow is one entry of the log of fired alerts.
type AlertEventRow struct {
	ID          string
	AlertID     *string
	Symbol      string
	Metric      string
	Condition   string
	Level       float64
	Price       float64
	Message     string
	Seen        bool
	TriggeredAt time.Time
}

const alertColumns = `id::text, user_id::text, symbol, metric, condition, price, frequency, message, status,
	trigger_count, last_triggered_at, created_at, updated_at`

const alertEventColumns = `id::text, alert_id::text, symbol, metric, condition, level, price, message, seen, triggered_at`

func scanAlert(row pgx.Row) (AlertRow, error) {
	var alert AlertRow
	err := row.Scan(&alert.ID, &alert.UserID, &alert.Symbol, &alert.Metric, &alert.Condition, &alert.Price, &alert.Frequency,
		&alert.Message, &alert.Status, &alert.TriggerCount, &alert.LastTriggeredAt, &alert.CreatedAt, &alert.UpdatedAt)
	return alert, err
}

func scanAlertEvent(row pgx.Row) (AlertEventRow, error) {
	var event AlertEventRow
	err := row.Scan(&event.ID, &event.AlertID, &event.Symbol, &event.Metric, &event.Condition, &event.Level, &event.Price,
		&event.Message, &event.Seen, &event.TriggeredAt)
	return event, err
}

// ListAlerts returns all alerts of one user, newest first. Filtering by user id is the
// object-level authorization for reads.
func (q *Queries) ListAlerts(ctx context.Context, userID string) ([]AlertRow, error) {
	rows, err := q.db.Query(ctx, `SELECT `+alertColumns+` FROM alerts WHERE user_id = $1::uuid ORDER BY created_at DESC, id`, userID)
	if err != nil {
		return nil, translateError(err, "list alerts")
	}
	defer rows.Close()
	alerts := make([]AlertRow, 0)
	for rows.Next() {
		alert, err := scanAlert(rows)
		if err != nil {
			return nil, translateError(err, "scan alert")
		}
		alerts = append(alerts, alert)
	}
	if err := rows.Err(); err != nil {
		return nil, translateError(err, "list alerts")
	}
	return alerts, nil
}

// CountAlerts returns how many alerts a user has.
func (q *Queries) CountAlerts(ctx context.Context, userID string) (int, error) {
	var count int
	if err := q.db.QueryRow(ctx, `SELECT count(*) FROM alerts WHERE user_id = $1::uuid`, userID).Scan(&count); err != nil {
		return 0, translateError(err, "count alerts")
	}
	return count, nil
}

// CreateAlert stores a new, active alert for the user.
func (q *Queries) CreateAlert(ctx context.Context, userID string, alert NewAlert) (AlertRow, error) {
	row := q.db.QueryRow(ctx, `
		INSERT INTO alerts (user_id, symbol, metric, condition, price, frequency, message)
		VALUES ($1::uuid, $2, coalesce(nullif($3, ''), 'price'), $4, $5, $6, $7)
		RETURNING `+alertColumns,
		userID, alert.Symbol, alert.Metric, alert.Condition, alert.Price, alert.Frequency, alert.Message)
	created, err := scanAlert(row)
	if err != nil {
		return AlertRow{}, translateError(err, "create alert")
	}
	return created, nil
}

// GetAlert returns one of the user's alerts; ErrNotFound if the user has none with this id.
func (q *Queries) GetAlert(ctx context.Context, userID, id string) (AlertRow, error) {
	alert, err := scanAlert(q.db.QueryRow(ctx, `SELECT `+alertColumns+` FROM alerts WHERE id = $1::uuid AND user_id = $2::uuid`, id, userID))
	if err != nil {
		return AlertRow{}, translateError(err, "get alert")
	}
	return alert, nil
}

// UpdateAlert changes one of the user's alerts; ErrNotFound if the user has none with this id.
func (q *Queries) UpdateAlert(ctx context.Context, userID, id string, changes AlertChanges) (AlertRow, error) {
	row := q.db.QueryRow(ctx, `
		UPDATE alerts SET
			condition = coalesce($3, condition),
			price = coalesce($4, price),
			frequency = coalesce($5, frequency),
			message = coalesce($6, message),
			status = coalesce($7, status),
			updated_at = now()
		WHERE id = $1::uuid AND user_id = $2::uuid
		RETURNING `+alertColumns,
		id, userID, changes.Condition, changes.Price, changes.Frequency, changes.Message, changes.Status)
	updated, err := scanAlert(row)
	if err != nil {
		return AlertRow{}, translateError(err, "update alert")
	}
	return updated, nil
}

// DeleteAlert removes one of the user's alerts; ErrNotFound if the user has none with this id.
func (q *Queries) DeleteAlert(ctx context.Context, userID, id string) error {
	tag, err := q.db.Exec(ctx, `DELETE FROM alerts WHERE id = $1::uuid AND user_id = $2::uuid`, id, userID)
	if err != nil {
		return translateError(err, "delete alert")
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ActiveAlerts returns every active alert of enabled users, for the checking engine.
func (q *Queries) ActiveAlerts(ctx context.Context, limit int) ([]AlertRow, error) {
	rows, err := q.db.Query(ctx, `
		SELECT `+alertColumns+` FROM alerts
		WHERE status = 'active' AND user_id IN (SELECT id FROM users WHERE disabled_at IS NULL)
		ORDER BY created_at, id
		LIMIT $1`, limit)
	if err != nil {
		return nil, translateError(err, "list active alerts")
	}
	defer rows.Close()
	alerts := make([]AlertRow, 0)
	for rows.Next() {
		alert, err := scanAlert(rows)
		if err != nil {
			return nil, translateError(err, "scan alert")
		}
		alerts = append(alerts, alert)
	}
	if err := rows.Err(); err != nil {
		return nil, translateError(err, "list active alerts")
	}
	return alerts, nil
}

// FireAlert records that an alert fired at price (the watched metric's value): a one-time alert
// becomes "triggered", a repeating one stays active. It only fires an alert that is still active,
// unchanged since `version` (its updated_at), owned by an enabled user and not fired within
// `cooldown`; otherwise it returns ErrNotFound. Run it inside InTx together with PruneAlertEvents.
func (q *Queries) FireAlert(ctx context.Context, id string, version time.Time, price float64, cooldown time.Duration) (AlertRow, AlertEventRow, error) {
	row := q.db.QueryRow(ctx, `
		UPDATE alerts SET
			status = CASE WHEN frequency = 'once' THEN 'triggered' ELSE status END,
			trigger_count = trigger_count + 1,
			last_triggered_at = now()
		WHERE id = $1::uuid AND status = 'active' AND updated_at = $2
			AND (last_triggered_at IS NULL OR last_triggered_at <= now() - make_interval(secs => $3))
			AND user_id IN (SELECT id FROM users WHERE disabled_at IS NULL)
		RETURNING `+alertColumns,
		id, version, cooldown.Seconds())
	alert, err := scanAlert(row)
	if err != nil {
		return AlertRow{}, AlertEventRow{}, translateError(err, "fire alert")
	}
	event, err := scanAlertEvent(q.db.QueryRow(ctx, `
		INSERT INTO alert_events (alert_id, user_id, symbol, metric, condition, level, price, message)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8)
		RETURNING `+alertEventColumns,
		alert.ID, alert.UserID, alert.Symbol, alert.Metric, alert.Condition, alert.Price, price, alert.Message))
	if err != nil {
		return AlertRow{}, AlertEventRow{}, translateError(err, "log fired alert")
	}
	return alert, event, nil
}

// PruneAlertEvents keeps only the newest `keep` log entries of a user.
func (q *Queries) PruneAlertEvents(ctx context.Context, userID string, keep int) error {
	_, err := q.db.Exec(ctx, `
		DELETE FROM alert_events
		WHERE user_id = $1::uuid AND id NOT IN (
			SELECT id FROM alert_events WHERE user_id = $1::uuid ORDER BY triggered_at DESC, id LIMIT $2)`,
		userID, keep)
	if err != nil {
		return translateError(err, "prune alert log")
	}
	return nil
}

// ListAlertEvents returns the newest log entries of a user and how many are unseen.
func (q *Queries) ListAlertEvents(ctx context.Context, userID string, limit int) ([]AlertEventRow, int, error) {
	rows, err := q.db.Query(ctx, `
		SELECT `+alertEventColumns+` FROM alert_events
		WHERE user_id = $1::uuid ORDER BY triggered_at DESC, id LIMIT $2`, userID, limit)
	if err != nil {
		return nil, 0, translateError(err, "list alert log")
	}
	defer rows.Close()
	events := make([]AlertEventRow, 0)
	for rows.Next() {
		event, err := scanAlertEvent(rows)
		if err != nil {
			return nil, 0, translateError(err, "scan alert log")
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, translateError(err, "list alert log")
	}
	var unseen int
	if err := q.db.QueryRow(ctx, `SELECT count(*) FROM alert_events WHERE user_id = $1::uuid AND NOT seen`, userID).Scan(&unseen); err != nil {
		return nil, 0, translateError(err, "count unseen alerts")
	}
	return events, unseen, nil
}

// MarkAlertEventsSeen marks all of a user's log entries as seen.
func (q *Queries) MarkAlertEventsSeen(ctx context.Context, userID string) error {
	if _, err := q.db.Exec(ctx, `UPDATE alert_events SET seen = true WHERE user_id = $1::uuid AND NOT seen`, userID); err != nil {
		return translateError(err, "mark alert log seen")
	}
	return nil
}

// DeleteAlertEvents empties a user's log and returns how many entries were removed.
func (q *Queries) DeleteAlertEvents(ctx context.Context, userID string) (int64, error) {
	tag, err := q.db.Exec(ctx, `DELETE FROM alert_events WHERE user_id = $1::uuid`, userID)
	if err != nil {
		return 0, translateError(err, "clear alert log")
	}
	return tag.RowsAffected(), nil
}
