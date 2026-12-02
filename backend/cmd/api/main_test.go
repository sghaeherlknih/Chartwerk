package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/push"
)

func TestGeneratePushKeyPrintsAUsableKey(t *testing.T) {
	var out bytes.Buffer

	require.NoError(t, runCommand([]string{"generate-push-key"}, &out))

	line := strings.TrimSpace(out.String())
	require.True(t, strings.HasPrefix(line, "PUSH_VAPID_PRIVATE_KEY="), "ready to paste into the environment")
	keys, err := push.ParseKeys(strings.TrimPrefix(line, "PUSH_VAPID_PRIVATE_KEY="))
	require.NoError(t, err)
	assert.Len(t, keys.PublicKey, 87, "65-byte public key in base64url")
}

func TestUnknownCommandsAreRefused(t *testing.T) {
	var out bytes.Buffer
	assert.Error(t, runCommand([]string{"migrate"}, &out))
	assert.Error(t, runCommand([]string{"generate-push-key", "extra"}, &out))
	assert.Empty(t, out.String())
}
