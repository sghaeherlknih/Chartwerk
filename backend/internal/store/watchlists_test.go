package store_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/store"
)

func TestWatchlistsBelongToTheirUserAndKeepTheirOrder(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	alice := createUser(t, s, "alice", "user")
	bob := createUser(t, s, "bob", "user")

	list, err := s.Queries().CreateWatchlist(ctx, alice.ID, "Krypto", []string{"ETHUSDT", "BTCUSDT"})
	require.NoError(t, err)
	empty, err := s.Queries().CreateWatchlist(ctx, alice.ID, "Leer", nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"ETHUSDT", "BTCUSDT"}, list.Symbols)
	assert.Equal(t, []string{}, empty.Symbols)

	mine, err := s.Queries().ListWatchlists(ctx, alice.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"Krypto", "Leer"}, []string{mine[0].Name, mine[1].Name})
	theirs, err := s.Queries().ListWatchlists(ctx, bob.ID)
	require.NoError(t, err)
	assert.Empty(t, theirs)

	name := "Majors"
	renamed, err := s.Queries().UpdateWatchlist(ctx, alice.ID, list.ID, store.WatchlistChanges{Name: &name})
	require.NoError(t, err)
	assert.Equal(t, []string{"ETHUSDT", "BTCUSDT"}, renamed.Symbols, "nil symbols keep the list")
	reordered, err := s.Queries().UpdateWatchlist(ctx, alice.ID, list.ID, store.WatchlistChanges{Symbols: []string{"BTCUSDT", "SOLUSDT", "ETHUSDT"}})
	require.NoError(t, err)
	assert.Equal(t, "Majors", reordered.Name)
	assert.Equal(t, []string{"BTCUSDT", "SOLUSDT", "ETHUSDT"}, reordered.Symbols)
	cleared, err := s.Queries().UpdateWatchlist(ctx, alice.ID, list.ID, store.WatchlistChanges{Symbols: []string{}})
	require.NoError(t, err)
	assert.Empty(t, cleared.Symbols)

	_, err = s.Queries().UpdateWatchlist(ctx, bob.ID, list.ID, store.WatchlistChanges{Name: &name})
	assert.ErrorIs(t, err, store.ErrNotFound)
	assert.ErrorIs(t, s.Queries().DeleteWatchlist(ctx, bob.ID, list.ID), store.ErrNotFound)
	require.NoError(t, s.Queries().DeleteWatchlist(ctx, alice.ID, list.ID))
	count, err := s.Queries().CountWatchlists(ctx, alice.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

func TestDatabaseRejectsInvalidWatchlists(t *testing.T) {
	s := newStore(t)
	alice := createUser(t, s, "alice", "user")

	_, err := s.Queries().CreateWatchlist(context.Background(), alice.ID, "", nil)
	assert.Error(t, err)
	_, err = s.Queries().CreateWatchlist(context.Background(), alice.ID, "x", []string{"btc/usdt"})
	assert.Error(t, err)
}
