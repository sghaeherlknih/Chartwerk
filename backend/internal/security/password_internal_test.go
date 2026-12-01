package security

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// occupyAllSlots simulates maxConcurrentHashes hashes in progress and frees them at test end.
func occupyAllSlots(t *testing.T, hasher *PasswordHasher) {
	t.Helper()
	for range maxConcurrentHashes {
		hasher.slots <- struct{}{}
	}
	t.Cleanup(func() {
		for range maxConcurrentHashes {
			<-hasher.slots
		}
	})
}

func TestHashWaitsForASlotAndGivesUpWhenTheContextEnds(t *testing.T) {
	hasher := NewPasswordHasher()
	occupyAllSlots(t, hasher)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	startedAt := time.Now()
	_, err := hasher.Hash(ctx, "any password value")

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(startedAt), 2*time.Second, "a full hasher must not block forever")
}

func TestVerifyGivesUpWhenTheContextEnds(t *testing.T) {
	hasher := NewPasswordHasher()
	encoded, err := hasher.Hash(context.Background(), "any password value")
	require.NoError(t, err)
	occupyAllSlots(t, hasher)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	matches, err := hasher.Verify(ctx, "any password value", encoded)

	require.ErrorIs(t, err, context.Canceled)
	assert.False(t, matches)
}
