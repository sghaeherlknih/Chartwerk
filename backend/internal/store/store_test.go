package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/store"
	"backend/internal/testsupport"
)

// syntheticHash stands in for an argon2id hash; the store treats it as an opaque string.
const syntheticHash = "$argon2id$v=19$m=19456,t=2,p=1$c3ludGhldGlj$c3ludGhldGljLWhhc2g"

func newStore(t *testing.T) *store.Store {
	t.Helper()
	pool, _ := testsupport.NewMigratedPool(t)
	return store.New(pool)
}

func createUser(t *testing.T, s *store.Store, username, role string) store.User {
	t.Helper()
	user, err := s.Queries().CreateUser(context.Background(), store.NewUser{
		Username: username, PasswordHash: syntheticHash, Role: role,
	})
	require.NoError(t, err)
	return user
}

func TestCreateAndReadUsers(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()

	created := createUser(t, s, "alice", "admin")
	byName, err := s.Queries().GetUserByUsername(ctx, "alice")
	require.NoError(t, err)
	byID, err := s.Queries().GetUserByID(ctx, created.ID)
	require.NoError(t, err)

	assert.Equal(t, created, byName)
	assert.Equal(t, created, byID)
	assert.Equal(t, "admin", created.Role)
	assert.Nil(t, created.DisabledAt)
	assert.NotEmpty(t, created.ID)
}

func TestCreateUserRejectsDuplicateNames(t *testing.T) {
	s := newStore(t)
	createUser(t, s, "alice", "user")

	_, err := s.Queries().CreateUser(context.Background(), store.NewUser{
		Username: "alice", PasswordHash: syntheticHash, Role: "user",
	})

	assert.ErrorIs(t, err, store.ErrConflict)
}

func TestDatabaseConstraintsBackUpValidation(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()

	_, err := s.Queries().CreateUser(ctx, store.NewUser{Username: "Bad Name", PasswordHash: syntheticHash, Role: "user"})
	assert.Error(t, err, "the format check must also hold at the database level")

	_, err = s.Queries().CreateUser(ctx, store.NewUser{Username: "carol", PasswordHash: syntheticHash, Role: "root"})
	assert.Error(t, err, "unknown roles must be rejected by the database")
}

func TestUnknownUsersReportNotFound(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	unknownID := "00000000-0000-4000-8000-000000000000"

	_, err := s.Queries().GetUserByUsername(ctx, "nobody")
	assert.ErrorIs(t, err, store.ErrNotFound)
	_, err = s.Queries().GetUserByID(ctx, unknownID)
	assert.ErrorIs(t, err, store.ErrNotFound)
	assert.ErrorIs(t, s.Queries().DeleteUser(ctx, unknownID), store.ErrNotFound)
	_, err = s.Queries().SetUserRole(ctx, unknownID, "admin")
	assert.ErrorIs(t, err, store.ErrNotFound)
}

func TestListUsersPaginatesInNameOrder(t *testing.T) {
	s := newStore(t)
	for _, name := range []string{"dave", "alice", "carol", "bob"} {
		createUser(t, s, name, "user")
	}

	firstPage, total, err := s.Queries().ListUsers(context.Background(), 2, 0)
	require.NoError(t, err)
	secondPage, _, err := s.Queries().ListUsers(context.Background(), 2, 2)
	require.NoError(t, err)
	beyond, totalBeyond, err := s.Queries().ListUsers(context.Background(), 2, 10)
	require.NoError(t, err)

	assert.Equal(t, 4, total)
	assert.Equal(t, []string{"alice", "bob"}, usernames(firstPage))
	assert.Equal(t, []string{"carol", "dave"}, usernames(secondPage))
	assert.Empty(t, beyond)
	assert.Equal(t, 4, totalBeyond)
}

func usernames(users []store.User) []string {
	names := make([]string, 0, len(users))
	for _, user := range users {
		names = append(names, user.Username)
	}
	return names
}

func TestUserUpdates(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := createUser(t, s, "alice", "user")
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	promoted, err := s.Queries().SetUserRole(ctx, user.ID, "admin")
	require.NoError(t, err)
	assert.Equal(t, "admin", promoted.Role)

	disabled, err := s.Queries().DisableUser(ctx, user.ID, at)
	require.NoError(t, err)
	require.NotNil(t, disabled.DisabledAt)
	assert.True(t, disabled.DisabledAt.Equal(at))

	enabled, err := s.Queries().EnableUser(ctx, user.ID)
	require.NoError(t, err)
	assert.Nil(t, enabled.DisabledAt)

	updated, err := s.Queries().SetUserPassword(ctx, user.ID, store.PasswordUpdate{PasswordHash: "new-hash", MustChangePassword: true})
	require.NoError(t, err)
	assert.Equal(t, "new-hash", updated.PasswordHash)
	assert.True(t, updated.MustChangePassword)

	require.NoError(t, s.Queries().RecordLogin(ctx, user.ID, at))
	reloaded, err := s.Queries().GetUserByID(ctx, user.ID)
	require.NoError(t, err)
	require.NotNil(t, reloaded.LastLoginAt)
	assert.True(t, reloaded.LastLoginAt.Equal(at))
}

func TestLockActiveAdminsListsOnlyEnabledAdministrators(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	admin := createUser(t, s, "alice", "admin")
	disabledAdmin := createUser(t, s, "bob", "admin")
	createUser(t, s, "carol", "user")
	_, err := s.Queries().DisableUser(ctx, disabledAdmin.ID, time.Now())
	require.NoError(t, err)

	var ids []string
	err = s.InTx(ctx, func(q *store.Queries) error {
		var lockErr error
		ids, lockErr = q.LockActiveAdmins(ctx)
		return lockErr
	})

	require.NoError(t, err)
	assert.Equal(t, []string{admin.ID}, ids)
}

func TestInTxRollsBackOnError(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	failure := errors.New("abort after insert")

	err := s.InTx(ctx, func(q *store.Queries) error {
		if _, err := q.CreateUser(ctx, store.NewUser{Username: "ghost", PasswordHash: syntheticHash, Role: "user"}); err != nil {
			return err
		}
		return failure
	})

	assert.ErrorIs(t, err, failure)
	_, err = s.Queries().GetUserByUsername(ctx, "ghost")
	assert.ErrorIs(t, err, store.ErrNotFound, "a failed transaction must leave no partial data")
}

func TestSessionLifecycle(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user := createUser(t, s, "alice", "user")
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	hash := []byte("synthetic-token-hash-0123456789ab")

	id, err := s.Queries().CreateSession(ctx, store.NewSession{
		UserID: user.ID, TokenHash: hash, CreatedAt: now,
		IdleExpiresAt: now.Add(time.Hour), AbsoluteExpiresAt: now.Add(24 * time.Hour),
	})
	require.NoError(t, err)

	session, err := s.Queries().GetActiveSession(ctx, hash, now.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, id, session.ID)
	assert.Equal(t, user.ID, session.UserID)
	assert.Equal(t, "alice", session.User.Username)

	_, err = s.Queries().GetActiveSession(ctx, hash, now.Add(2*time.Hour))
	assert.ErrorIs(t, err, store.ErrNotFound, "an idle-expired session must not authenticate")

	require.NoError(t, s.Queries().TouchSession(ctx, id, now.Add(time.Minute), now.Add(3*time.Hour)))
	_, err = s.Queries().GetActiveSession(ctx, hash, now.Add(2*time.Hour))
	assert.NoError(t, err, "touching extends the idle expiry")

	_, err = s.Queries().GetActiveSession(ctx, hash, now.Add(25*time.Hour))
	assert.ErrorIs(t, err, store.ErrNotFound, "the absolute expiry always wins")

	require.NoError(t, s.Queries().DeleteSession(ctx, id))
	_, err = s.Queries().GetActiveSession(ctx, hash, now.Add(time.Minute))
	assert.ErrorIs(t, err, store.ErrNotFound)
}

func TestSessionsOfDisabledOrDeletedUsersStopWorking(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	newSession := func(userID string, hash []byte) {
		_, err := s.Queries().CreateSession(ctx, store.NewSession{
			UserID: userID, TokenHash: hash, CreatedAt: now,
			IdleExpiresAt: now.Add(time.Hour), AbsoluteExpiresAt: now.Add(time.Hour),
		})
		require.NoError(t, err)
	}
	disabled := createUser(t, s, "alice", "user")
	deleted := createUser(t, s, "bob", "user")
	newSession(disabled.ID, []byte("hash-of-disabled-user-session-01"))
	newSession(deleted.ID, []byte("hash-of-deleted-user-session-002"))

	_, err := s.Queries().DisableUser(ctx, disabled.ID, now)
	require.NoError(t, err)
	require.NoError(t, s.Queries().DeleteUser(ctx, deleted.ID))

	_, err = s.Queries().GetActiveSession(ctx, []byte("hash-of-disabled-user-session-01"), now)
	assert.ErrorIs(t, err, store.ErrNotFound)
	_, err = s.Queries().GetActiveSession(ctx, []byte("hash-of-deleted-user-session-002"), now)
	assert.ErrorIs(t, err, store.ErrNotFound)
}

func TestDeleteUserSessionsAndExpiredCleanup(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	alice := createUser(t, s, "alice", "user")
	bob := createUser(t, s, "bob", "user")
	create := func(userID string, hash string, idle time.Duration) {
		_, err := s.Queries().CreateSession(ctx, store.NewSession{
			UserID: userID, TokenHash: []byte(hash), CreatedAt: now,
			IdleExpiresAt: now.Add(idle), AbsoluteExpiresAt: now.Add(48 * time.Hour),
		})
		require.NoError(t, err)
	}
	create(alice.ID, "alice-session-1", time.Hour)
	create(alice.ID, "alice-session-2", time.Hour)
	create(bob.ID, "bob-session-live", time.Hour)
	create(bob.ID, "bob-session-old", -time.Minute)

	require.NoError(t, s.Queries().DeleteUserSessions(ctx, alice.ID))
	removed, err := s.Queries().DeleteExpiredSessions(ctx, now)
	require.NoError(t, err)

	assert.EqualValues(t, 1, removed)
	_, err = s.Queries().GetActiveSession(ctx, []byte("alice-session-1"), now)
	assert.ErrorIs(t, err, store.ErrNotFound)
	_, err = s.Queries().GetActiveSession(ctx, []byte("bob-session-live"), now)
	assert.NoError(t, err, "other users' sessions must survive")
}

func TestDeleteSessionByTokenHash(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	user := createUser(t, s, "alice", "user")
	hash := []byte("hash-to-revoke-by-token-0123456")
	_, err := s.Queries().CreateSession(ctx, store.NewSession{
		UserID: user.ID, TokenHash: hash, CreatedAt: now,
		IdleExpiresAt: now.Add(time.Hour), AbsoluteExpiresAt: now.Add(time.Hour),
	})
	require.NoError(t, err)

	require.NoError(t, s.Queries().DeleteSessionByTokenHash(ctx, hash))
	require.NoError(t, s.Queries().DeleteSessionByTokenHash(ctx, hash), "revoking twice is harmless")

	_, err = s.Queries().GetActiveSession(ctx, hash, now)
	assert.ErrorIs(t, err, store.ErrNotFound)
}

func TestLockSetupRunsInsideATransaction(t *testing.T) {
	s := newStore(t)

	err := s.InTx(context.Background(), func(q *store.Queries) error {
		return q.LockSetup(context.Background())
	})

	assert.NoError(t, err)
}
