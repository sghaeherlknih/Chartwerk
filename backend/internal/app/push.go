package app

import (
	"context"
	"log/slog"

	"backend/internal/config"
	"backend/internal/logging"
	"backend/internal/push"
	"backend/internal/store"
)

const (
	eventPushEnabled  = "push.enabled"
	eventPushDisabled = "push.disabled"
)

// newPushService returns the Web Push service, or nil when push is not configured.
func newPushService(ctx context.Context, cfg config.PushConfig, st *store.Store, logger *logging.Logger) (*push.Service, error) {
	if !cfg.Enabled() {
		logger.Info(ctx, eventPushDisabled, "push notifications are off; set PUSH_VAPID_PRIVATE_KEY and PUSH_SUBJECT to enable them")
		return nil, nil
	}
	keys, err := push.ParseKeys(cfg.PrivateKey)
	if err != nil {
		return nil, err
	}
	logger.Info(ctx, eventPushEnabled, "push notifications are on", slog.Int("max_devices_per_message", push.MaxTargets))
	return push.NewService(pushRepository{st: st}, keys, cfg.Subject, logger), nil
}

// pushRepository adapts the store to the push service.
type pushRepository struct {
	st *store.Store
}

func (r pushRepository) Targets(ctx context.Context, userID string, topic push.Topic, subscriptionID string) ([]push.Target, error) {
	rows, err := r.st.Queries().PushTargets(ctx, userID, string(topic), subscriptionID, push.MaxTargets)
	if err != nil {
		return nil, err
	}
	targets := make([]push.Target, 0, len(rows))
	for _, row := range rows {
		targets = append(targets, push.Target{ID: row.ID, Subscription: push.Subscription{Endpoint: row.Endpoint, P256DH: row.P256DH, Auth: row.Auth}})
	}
	return targets, nil
}

func (r pushRepository) Delivered(ctx context.Context, subscriptionID string) error {
	return r.st.Queries().MarkPushDelivered(ctx, subscriptionID)
}

func (r pushRepository) Failed(ctx context.Context, subscriptionID string, removeAfter int) (bool, error) {
	return r.st.Queries().MarkPushFailed(ctx, subscriptionID, removeAfter)
}

func (r pushRepository) Remove(ctx context.Context, subscriptionID string) error {
	return r.st.Queries().RemovePushSubscription(ctx, subscriptionID)
}
