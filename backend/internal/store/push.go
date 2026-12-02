package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrLimitReached is returned when a per-user limit would be exceeded.
var ErrLimitReached = errors.New("limit reached")

// PushSubscriptionRow is a registered browser. Endpoint, P256DH and Auth are Confidential.
type PushSubscriptionRow struct {
	ID            string
	Endpoint      string
	P256DH        []byte
	Auth          []byte
	Label         string
	Alerts        bool
	Orders        bool
	Failures      int
	CreatedAt     time.Time
	LastSuccessAt *time.Time
}

// NewPushSubscription is what a browser sends when it subscribes.
type NewPushSubscription struct {
	Endpoint string
	P256DH   []byte
	Auth     []byte
	Label    string
}

// PushSubscriptionChange holds the fields a user may change; nil leaves a field alone.
type PushSubscriptionChange struct {
	Label  *string
	Alerts *bool
	Orders *bool
}

const (
	pushColumns       = `id::text, endpoint, p256dh, auth, label, alerts, orders, failures, created_at, last_success_at`
	pushColumnsJoined = `p.id::text, p.endpoint, p.p256dh, p.auth, p.label, p.alerts, p.orders, p.failures, p.created_at, p.last_success_at`
)

func scanPushSubscription(row pgx.Row) (PushSubscriptionRow, error) {
	var sub PushSubscriptionRow
	err := row.Scan(&sub.ID, &sub.Endpoint, &sub.P256DH, &sub.Auth, &sub.Label, &sub.Alerts, &sub.Orders, &sub.Failures, &sub.CreatedAt, &sub.LastSuccessAt)
	return sub, err
}

// ListPushSubscriptions returns the user's devices, oldest first.
func (q *Queries) ListPushSubscriptions(ctx context.Context, userID string) ([]PushSubscriptionRow, error) {
	rows, err := q.db.Query(ctx, `SELECT `+pushColumns+` FROM push_subscriptions WHERE user_id = $1::uuid ORDER BY created_at, id`, userID)
	if err != nil {
		return nil, translateError(err, "list push subscriptions")
	}
	return collect(rows, scanPushSubscription, "list push subscriptions")
}

// SavePushSubscription registers a browser for the user, or refreshes its keys when the user
// registered it before (label and choices stay). A browser belongs to one account at a time:
// rows of other users with the same endpoint are removed, so a shared device stops receiving the
// previous user's notifications. created reports whether a new row was added; ErrLimitReached
// when the user already has limit devices. Run it inside Store.InTx.
func (q *Queries) SavePushSubscription(ctx context.Context, userID string, sub NewPushSubscription, limit int) (PushSubscriptionRow, bool, error) {
	if _, err := q.db.Exec(ctx, `DELETE FROM push_subscriptions WHERE endpoint = $1 AND user_id <> $2::uuid`, sub.Endpoint, userID); err != nil {
		return PushSubscriptionRow{}, false, translateError(err, "release push endpoint")
	}
	// Serialises concurrent registrations of the same user, so the limit holds.
	if _, err := q.db.Exec(ctx, `SELECT id FROM users WHERE id = $1::uuid FOR UPDATE`, userID); err != nil {
		return PushSubscriptionRow{}, false, translateError(err, "lock user")
	}
	existing, err := scanPushSubscription(q.db.QueryRow(ctx, `
		UPDATE push_subscriptions SET p256dh = $3, auth = $4, failures = 0, updated_at = now()
		WHERE user_id = $1::uuid AND endpoint = $2
		RETURNING `+pushColumns, userID, sub.Endpoint, sub.P256DH, sub.Auth))
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return PushSubscriptionRow{}, false, translateError(err, "refresh push subscription")
	}
	var count int
	if err := q.db.QueryRow(ctx, `SELECT count(*) FROM push_subscriptions WHERE user_id = $1::uuid`, userID).Scan(&count); err != nil {
		return PushSubscriptionRow{}, false, translateError(err, "count push subscriptions")
	}
	if count >= limit {
		return PushSubscriptionRow{}, false, ErrLimitReached
	}
	created, err := scanPushSubscription(q.db.QueryRow(ctx, `
		INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth, label) VALUES ($1::uuid, $2, $3, $4, $5)
		RETURNING `+pushColumns, userID, sub.Endpoint, sub.P256DH, sub.Auth, sub.Label))
	if err != nil {
		return PushSubscriptionRow{}, false, translateError(err, "create push subscription")
	}
	return created, true, nil
}

// UpdatePushSubscription changes label and choices of one of the user's devices; ErrNotFound if
// the user has none with this id.
func (q *Queries) UpdatePushSubscription(ctx context.Context, userID, id string, change PushSubscriptionChange) (PushSubscriptionRow, error) {
	sub, err := scanPushSubscription(q.db.QueryRow(ctx, `
		UPDATE push_subscriptions
		SET label = coalesce($3, label), alerts = coalesce($4, alerts), orders = coalesce($5, orders), updated_at = now()
		WHERE id = $1::uuid AND user_id = $2::uuid
		RETURNING `+pushColumns, id, userID, change.Label, change.Alerts, change.Orders))
	if err != nil {
		return PushSubscriptionRow{}, translateError(err, "update push subscription")
	}
	return sub, nil
}

// DeletePushSubscription removes one of the user's devices; ErrNotFound if the user has none
// with this id.
func (q *Queries) DeletePushSubscription(ctx context.Context, userID, id string) error {
	tag, err := q.db.Exec(ctx, `DELETE FROM push_subscriptions WHERE id = $1::uuid AND user_id = $2::uuid`, id, userID)
	if err != nil {
		return translateError(err, "delete push subscription")
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// PushTargets returns the devices of an enabled user that want topic ("alerts", "orders"; any
// other topic reaches every device). A non-empty subscriptionID narrows it to that device.
func (q *Queries) PushTargets(ctx context.Context, userID, topic, subscriptionID string, limit int) ([]PushSubscriptionRow, error) {
	var only *string
	if subscriptionID != "" {
		only = &subscriptionID
	}
	rows, err := q.db.Query(ctx, `
		SELECT `+pushColumnsJoined+`
		FROM push_subscriptions p JOIN users u ON u.id = p.user_id
		WHERE p.user_id = $1::uuid AND u.disabled_at IS NULL
		  AND CASE $2::text WHEN 'alerts' THEN p.alerts WHEN 'orders' THEN p.orders ELSE true END
		  AND ($3::uuid IS NULL OR p.id = $3::uuid)
		ORDER BY p.created_at, p.id
		LIMIT $4`, userID, topic, only, limit)
	if err != nil {
		return nil, translateError(err, "list push targets")
	}
	return collect(rows, scanPushSubscription, "list push targets")
}

// MarkPushDelivered records a successful delivery.
func (q *Queries) MarkPushDelivered(ctx context.Context, id string) error {
	if _, err := q.db.Exec(ctx, `UPDATE push_subscriptions SET failures = 0, last_success_at = now() WHERE id = $1::uuid`, id); err != nil {
		return translateError(err, "mark push delivered")
	}
	return nil
}

// MarkPushFailed counts a failed delivery and deletes the subscription once it reached
// removeAfter failures in a row; it reports whether it was deleted.
func (q *Queries) MarkPushFailed(ctx context.Context, id string, removeAfter int) (bool, error) {
	var failures int
	err := q.db.QueryRow(ctx, `UPDATE push_subscriptions SET failures = failures + 1 WHERE id = $1::uuid RETURNING failures`, id).Scan(&failures)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, translateError(err, "mark push failed")
	}
	if failures < removeAfter {
		return false, nil
	}
	return true, q.RemovePushSubscription(ctx, id)
}

// RemovePushSubscription deletes a subscription the push service no longer knows. Only the
// push service decides this, so it is not scoped to a user.
func (q *Queries) RemovePushSubscription(ctx context.Context, id string) error {
	if _, err := q.db.Exec(ctx, `DELETE FROM push_subscriptions WHERE id = $1::uuid`, id); err != nil {
		return translateError(err, "remove push subscription")
	}
	return nil
}
