package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/store"
)

func savePush(t *testing.T, s *store.Store, userID, endpoint string) store.PushSubscriptionRow {
	t.Helper()
	var row store.PushSubscriptionRow
	err := s.InTx(context.Background(), func(q *store.Queries) error {
		var err error
		row, _, err = q.SavePushSubscription(context.Background(), userID, store.NewPushSubscription{
			Endpoint: endpoint, P256DH: append([]byte{4}, make([]byte, 64)...), Auth: make([]byte, 16), Label: "Phone",
		}, 10)
		return err
	})
	require.NoError(t, err)
	return row
}

func pushTargetIDs(t *testing.T, s *store.Store, userID, topic, only string) []string {
	t.Helper()
	rows, err := s.Queries().PushTargets(context.Background(), userID, topic, only, 20)
	require.NoError(t, err)
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids
}

func TestPushTargetsFollowTheDeviceChoices(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := createUser(t, s, "alice", "user")
	phone := savePush(t, s, user.ID, "https://fcm.googleapis.com/fcm/send/phone")
	laptop := savePush(t, s, user.ID, "https://updates.push.services.mozilla.com/wpush/v2/laptop")
	off := false
	_, err := s.Queries().UpdatePushSubscription(ctx, user.ID, laptop.ID, store.PushSubscriptionChange{Orders: &off})
	require.NoError(t, err)

	assert.Equal(t, []string{phone.ID, laptop.ID}, pushTargetIDs(t, s, user.ID, "alerts", ""))
	assert.Equal(t, []string{phone.ID}, pushTargetIDs(t, s, user.ID, "orders", ""))
	assert.Equal(t, []string{laptop.ID}, pushTargetIDs(t, s, user.ID, "test", laptop.ID), "test messages ignore the choices")

	_, err = s.Queries().DisableUser(ctx, user.ID, time.Now())
	require.NoError(t, err)
	assert.Empty(t, pushTargetIDs(t, s, user.ID, "alerts", ""), "disabled accounts receive nothing")
}

func TestFailingSubscriptionsAreRemovedAfterTheLimit(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := createUser(t, s, "alice", "user")
	phone := savePush(t, s, user.ID, "https://fcm.googleapis.com/fcm/send/phone")

	removed, err := s.Queries().MarkPushFailed(ctx, phone.ID, 2)
	require.NoError(t, err)
	assert.False(t, removed)
	require.NoError(t, s.Queries().MarkPushDelivered(ctx, phone.ID))
	removed, err = s.Queries().MarkPushFailed(ctx, phone.ID, 2)
	require.NoError(t, err)
	assert.False(t, removed, "a delivery resets the count")
	removed, err = s.Queries().MarkPushFailed(ctx, phone.ID, 2)
	require.NoError(t, err)
	assert.True(t, removed)

	rows, err := s.Queries().ListPushSubscriptions(ctx, user.ID)
	require.NoError(t, err)
	assert.Empty(t, rows)
	removed, err = s.Queries().MarkPushFailed(ctx, phone.ID, 2)
	require.NoError(t, err)
	assert.False(t, removed, "an already removed subscription is ignored")
}

func TestPushSubscriptionsAreDeletedWithTheirUser(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := createUser(t, s, "alice", "user")
	savePush(t, s, user.ID, "https://fcm.googleapis.com/fcm/send/phone")

	require.NoError(t, s.Queries().DeleteUser(ctx, user.ID))

	assert.Empty(t, pushTargetIDs(t, s, user.ID, "test", ""))
}
