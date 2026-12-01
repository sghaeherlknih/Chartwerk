package security_test

import (
	"bytes"
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/security"
)

func TestNewSessionTokenHas256RandomBits(t *testing.T) {
	token := security.NewSessionToken()

	raw, err := base64.RawURLEncoding.DecodeString(token)
	require.NoError(t, err)
	assert.Len(t, raw, 32)
	assert.NotEqual(t, token, security.NewSessionToken())
}

func TestHashSessionTokenIsStableAndHidesTheToken(t *testing.T) {
	token := security.NewSessionToken()

	first := security.HashSessionToken(token)
	second := security.HashSessionToken(token)

	assert.Equal(t, first, second)
	assert.Len(t, first, 32)
	assert.False(t, bytes.Contains(first, []byte(token)))
	assert.NotEqual(t, first, security.HashSessionToken(security.NewSessionToken()))
}

func TestCSRFTokenDiffersFromTheStoredHash(t *testing.T) {
	token := security.NewSessionToken()

	csrf := security.CSRFTokenFor(token)
	storedHash := base64.RawURLEncoding.EncodeToString(security.HashSessionToken(token))

	assert.NotEqual(t, storedHash, csrf, "a database leak must not reveal CSRF tokens")
	assert.NotEqual(t, token, csrf)
	assert.Equal(t, csrf, security.CSRFTokenFor(token))
}

func TestConstantTimeEqual(t *testing.T) {
	assert.True(t, security.ConstantTimeEqual("same-value", "same-value"))
	assert.False(t, security.ConstantTimeEqual("same-value", "same-valuX"))
	assert.False(t, security.ConstantTimeEqual("short", "longer value"))
	assert.False(t, security.ConstantTimeEqual("", "x"))
}
