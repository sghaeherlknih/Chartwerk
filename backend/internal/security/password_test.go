package security_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/security"
)

const syntheticPassword = "correct horse battery staple"

func TestHashProducesArgon2idPHCString(t *testing.T) {
	hasher := security.NewPasswordHasher()

	encoded, err := hasher.Hash(context.Background(), syntheticPassword)

	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(encoded, "$argon2id$v=19$m=19456,t=2,p=1$"), encoded)
	assert.NotContains(t, encoded, syntheticPassword)
}

func TestHashUsesAFreshSaltEveryTime(t *testing.T) {
	hasher := security.NewPasswordHasher()

	first, err := hasher.Hash(context.Background(), syntheticPassword)
	require.NoError(t, err)
	second, err := hasher.Hash(context.Background(), syntheticPassword)
	require.NoError(t, err)

	assert.NotEqual(t, first, second)
}

func TestVerifyAcceptsTheRightPasswordOnly(t *testing.T) {
	hasher := security.NewPasswordHasher()
	encoded, err := hasher.Hash(context.Background(), syntheticPassword)
	require.NoError(t, err)

	matches, err := hasher.Verify(context.Background(), syntheticPassword, encoded)
	require.NoError(t, err)
	assert.True(t, matches)

	matches, err = hasher.Verify(context.Background(), syntheticPassword+"x", encoded)
	require.NoError(t, err)
	assert.False(t, matches)
}

func TestVerifyRejectsMalformedOrHostileHashes(t *testing.T) {
	hasher := security.NewPasswordHasher()
	hostile := map[string]string{
		"empty":                 "",
		"wrong algorithm":       "$argon2i$v=19$m=19456,t=2,p=1$c2FsdHNhbHQ$a2V5a2V5",
		"plain text":            syntheticPassword,
		"missing parts":         "$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHQ",
		"wrong version":         "$argon2id$v=16$m=19456,t=2,p=1$c2FsdHNhbHQ$a2V5a2V5",
		"huge memory cost":      "$argon2id$v=19$m=99999999,t=2,p=1$c2FsdHNhbHQ$a2V5a2V5",
		"huge iteration count":  "$argon2id$v=19$m=19456,t=9999,p=1$c2FsdHNhbHQ$a2V5a2V5",
		"zero lanes":            "$argon2id$v=19$m=19456,t=2,p=0$c2FsdHNhbHQ$a2V5a2V5",
		"salt is not base64":    "$argon2id$v=19$m=19456,t=2,p=1$***$a2V5a2V5",
		"empty key":             "$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHQ$",
		"parameters are broken": "$argon2id$v=19$memory$c2FsdHNhbHQ$a2V5a2V5",
	}
	for name, encoded := range hostile {
		t.Run(name, func(t *testing.T) {
			matches, err := hasher.Verify(context.Background(), syntheticPassword, encoded)

			require.ErrorIs(t, err, security.ErrMalformedHash)
			assert.False(t, matches)
		})
	}
}

func TestVerifyAgainstDummyTakesComparableTime(t *testing.T) {
	hasher := security.NewPasswordHasher()
	encoded, err := hasher.Hash(context.Background(), syntheticPassword)
	require.NoError(t, err)

	startedAt := time.Now()
	_, err = hasher.Verify(context.Background(), "wrong password", encoded)
	require.NoError(t, err)
	realDuration := time.Since(startedAt)

	startedAt = time.Now()
	require.NoError(t, hasher.VerifyAgainstDummy(context.Background(), "wrong password"))
	dummyDuration := time.Since(startedAt)

	// Both run a full argon2id derivation; a dummy check that returned early would be far faster.
	assert.Greater(t, dummyDuration, realDuration/4)
}
