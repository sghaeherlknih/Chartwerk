package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/store"
)

func newAlert(t *testing.T, s *store.Store, userID, condition, frequency string, price float64) store.AlertRow {
	t.Helper()
	alert, err := s.Queries().CreateAlert(context.Background(), userID, store.NewAlert{
		Symbol: "BTCUSDT", Condition: condition, Price: price, Frequency: frequency, Message: "Notiz",
	})
	require.NoError(t, err)
	return alert
}

func TestAlertsBelongToTheirUser(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	alice := createUser(t, s, "alice", "user")
	bob := createUser(t, s, "bob", "user")
	alert := newAlert(t, s, alice.ID, "crossing", "once", 65000)

	assert.Equal(t, "active", alert.Status)
	mine, err := s.Queries().ListAlerts(ctx, alice.ID)
	require.NoError(t, err)
	theirs, err := s.Queries().ListAlerts(ctx, bob.ID)
	require.NoError(t, err)
	assert.Len(t, mine, 1)
	assert.Empty(t, theirs)

	price := 1.0
	_, err = s.Queries().UpdateAlert(ctx, bob.ID, alert.ID, store.AlertChanges{Price: &price})
	assert.ErrorIs(t, err, store.ErrNotFound)
	assert.ErrorIs(t, s.Queries().DeleteAlert(ctx, bob.ID, alert.ID), store.ErrNotFound)

	paused := "paused"
	updated, err := s.Queries().UpdateAlert(ctx, alice.ID, alert.ID, store.AlertChanges{Price: &price, Status: &paused})
	require.NoError(t, err)
	assert.Equal(t, 1.0, updated.Price)
	assert.Equal(t, "paused", updated.Status)
	assert.Equal(t, "crossing", updated.Condition, "unchanged fields stay")
	assert.True(t, updated.UpdatedAt.After(alert.UpdatedAt) || updated.UpdatedAt.Equal(alert.UpdatedAt))

	count, err := s.Queries().CountAlerts(ctx, alice.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, count)
	require.NoError(t, s.Queries().DeleteAlert(ctx, alice.ID, alert.ID))
}

func TestDatabaseRejectsInvalidAlerts(t *testing.T) {
	s := newStore(t)
	alice := createUser(t, s, "alice", "user")

	for _, alert := range []store.NewAlert{
		{Symbol: "btc", Condition: "crossing", Price: 1, Frequency: "once"},
		{Symbol: "BTCUSDT", Condition: "touching", Price: 1, Frequency: "once"},
		{Symbol: "BTCUSDT", Condition: "crossing", Price: 0, Frequency: "once"},
		{Symbol: "BTCUSDT", Condition: "crossing", Price: 1, Frequency: "hourly"},
	} {
		_, err := s.Queries().CreateAlert(context.Background(), alice.ID, alert)
		assert.Error(t, err, alert)
	}
}

func TestActiveAlertsSkipsPausedAlertsAndDisabledUsers(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	alice := createUser(t, s, "alice", "user")
	bob := createUser(t, s, "bob", "user")
	active := newAlert(t, s, alice.ID, "above", "once", 1)
	paused := newAlert(t, s, alice.ID, "above", "once", 2)
	status := "paused"
	_, err := s.Queries().UpdateAlert(ctx, alice.ID, paused.ID, store.AlertChanges{Status: &status})
	require.NoError(t, err)
	newAlert(t, s, bob.ID, "above", "once", 3)
	_, err = s.Queries().DisableUser(ctx, bob.ID, time.Now())
	require.NoError(t, err)

	rows, err := s.Queries().ActiveAlerts(ctx, 100)

	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, active.ID, rows[0].ID)
}

func TestFireAlertRecordsTheEventOnceForOneTimeAlerts(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	alice := createUser(t, s, "alice", "user")
	alert := newAlert(t, s, alice.ID, "crossingUp", "once", 65000)

	fired, event, err := s.Queries().FireAlert(ctx, alert.ID, alert.UpdatedAt, 65010, time.Minute)

	require.NoError(t, err)
	assert.Equal(t, "triggered", fired.Status)
	assert.Equal(t, 1, fired.TriggerCount)
	assert.NotNil(t, fired.LastTriggeredAt)
	assert.Equal(t, alert.ID, *event.AlertID)
	assert.Equal(t, 65000.0, event.Level)
	assert.Equal(t, 65010.0, event.Price)
	assert.Equal(t, "Notiz", event.Message)
	assert.False(t, event.Seen)

	_, _, err = s.Queries().FireAlert(ctx, alert.ID, alert.UpdatedAt, 65020, time.Minute)
	assert.ErrorIs(t, err, store.ErrNotFound, "a triggered alert does not fire again")
}

func TestFireAlertHonoursCooldownAndVersion(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	alice := createUser(t, s, "alice", "user")
	repeating := newAlert(t, s, alice.ID, "above", "everyTime", 1)

	fired, _, err := s.Queries().FireAlert(ctx, repeating.ID, repeating.UpdatedAt, 2, time.Hour)
	require.NoError(t, err)
	assert.Equal(t, "active", fired.Status, "a repeating alert stays active")
	_, _, err = s.Queries().FireAlert(ctx, repeating.ID, repeating.UpdatedAt, 2, time.Hour)
	assert.ErrorIs(t, err, store.ErrNotFound, "still cooling down")
	_, _, err = s.Queries().FireAlert(ctx, repeating.ID, repeating.UpdatedAt, 2, 0)
	assert.NoError(t, err, "no cooldown")

	edited := newAlert(t, s, alice.ID, "above", "once", 1)
	message := "geändert"
	_, err = s.Queries().UpdateAlert(ctx, alice.ID, edited.ID, store.AlertChanges{Message: &message})
	require.NoError(t, err)
	_, _, err = s.Queries().FireAlert(ctx, edited.ID, edited.UpdatedAt, 2, 0)
	assert.ErrorIs(t, err, store.ErrNotFound, "an alert changed after it was loaded is not fired with the old settings")
}

func TestAlertLogListsPrunesMarksAndClears(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	alice := createUser(t, s, "alice", "user")
	bob := createUser(t, s, "bob", "user")
	alert := newAlert(t, s, alice.ID, "above", "everyTime", 1)
	for i := range 5 {
		_, _, err := s.Queries().FireAlert(ctx, alert.ID, alert.UpdatedAt, float64(10+i), 0)
		require.NoError(t, err)
	}

	require.NoError(t, s.Queries().PruneAlertEvents(ctx, alice.ID, 3))
	events, unseen, err := s.Queries().ListAlertEvents(ctx, alice.ID, 10)
	require.NoError(t, err)
	assert.Len(t, events, 3)
	assert.Equal(t, 3, unseen)
	assert.Equal(t, 14.0, events[0].Price, "newest first")
	others, _, err := s.Queries().ListAlertEvents(ctx, bob.ID, 10)
	require.NoError(t, err)
	assert.Empty(t, others)

	require.NoError(t, s.Queries().MarkAlertEventsSeen(ctx, alice.ID))
	_, unseen, err = s.Queries().ListAlertEvents(ctx, alice.ID, 10)
	require.NoError(t, err)
	assert.Zero(t, unseen)

	require.NoError(t, s.Queries().DeleteAlert(ctx, alice.ID, alert.ID))
	events, _, err = s.Queries().ListAlertEvents(ctx, alice.ID, 10)
	require.NoError(t, err)
	assert.Len(t, events, 3, "the log outlives a deleted alert")
	assert.Nil(t, events[0].AlertID)

	deleted, err := s.Queries().DeleteAlertEvents(ctx, alice.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 3, deleted)
}
