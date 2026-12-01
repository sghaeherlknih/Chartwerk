package logging_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/logging"
)

// decodeSingleEvent asserts the buffer holds exactly one JSON line and returns it decoded.
func decodeSingleEvent(t *testing.T, buffer *bytes.Buffer) map[string]any {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(buffer.String()), "\n")
	require.Len(t, lines, 1, "every event must be exactly one line")
	var event map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &event))
	return event
}

func TestLoggerWritesRequiredFields(t *testing.T) {
	var buffer bytes.Buffer
	logger := logging.New(&buffer, slog.LevelInfo)
	ctx := logging.ContextWithRequestID(context.Background(), "REQ123")

	logger.Info(ctx, "test.event", "something happened", slog.Int("count", 3))

	event := decodeSingleEvent(t, &buffer)
	assert.Equal(t, "INFO", event["severity"])
	assert.Equal(t, "something happened", event["message"])
	assert.Equal(t, "test.event", event["event"])
	assert.Equal(t, "REQ123", event["request_id"])
	assert.EqualValues(t, 3, event["count"])

	timestamp, ok := event["timestamp"].(string)
	require.True(t, ok, "timestamp must be a string")
	parsed, err := time.Parse(time.RFC3339Nano, timestamp)
	require.NoError(t, err, "timestamp must be ISO 8601")
	assert.Equal(t, time.UTC, parsed.Location())
}

func TestLoggerUsesRenamedKeysOnly(t *testing.T) {
	var buffer bytes.Buffer
	logger := logging.New(&buffer, slog.LevelInfo)

	logger.Warn(context.Background(), "test.event", "careful")

	event := decodeSingleEvent(t, &buffer)
	for _, defaultKey := range []string{"time", "level", "msg"} {
		assert.NotContains(t, event, defaultKey)
	}
	assert.Equal(t, "WARN", event["severity"])
}

func TestLoggerOmitsRequestIDWhenContextHasNone(t *testing.T) {
	var buffer bytes.Buffer
	logger := logging.New(&buffer, slog.LevelInfo)

	logger.Error(context.Background(), "test.event", "failed")

	event := decodeSingleEvent(t, &buffer)
	assert.NotContains(t, event, "request_id")
	assert.Equal(t, "ERROR", event["severity"])
}

func TestLoggerDropsEventsBelowLevel(t *testing.T) {
	var buffer bytes.Buffer
	logger := logging.New(&buffer, slog.LevelWarn)

	logger.Debug(context.Background(), "test.event", "noise")
	logger.Info(context.Background(), "test.event", "noise")

	assert.Empty(t, buffer.String())
}

func TestRequestIDFromContextWithoutValue(t *testing.T) {
	assert.Empty(t, logging.RequestIDFromContext(context.Background()))
}
