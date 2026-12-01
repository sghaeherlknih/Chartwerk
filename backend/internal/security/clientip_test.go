package security_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"backend/internal/logging"
	"backend/internal/security"
)

func requestFrom(peer string, headers map[string]string) *http.Request {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = peer
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	return request
}

func TestClientIPUsesTheConfiguredHeader(t *testing.T) {
	resolver := security.NewClientIPResolver("X-Real-Ip", logging.New(&bytes.Buffer{}, slog.LevelInfo))

	ip := resolver.ClientIP(requestFrom("10.0.0.2:1234", map[string]string{"X-Real-Ip": "198.51.100.7"}))

	assert.Equal(t, "198.51.100.7", ip)
}

func TestClientIPNormalisesIPv6AndMappedAddresses(t *testing.T) {
	resolver := security.NewClientIPResolver("X-Real-Ip", logging.New(&bytes.Buffer{}, slog.LevelInfo))

	assert.Equal(t, "2001:db8::1",
		resolver.ClientIP(requestFrom("10.0.0.2:1", map[string]string{"X-Real-Ip": "2001:DB8::1"})))
	assert.Equal(t, "192.0.2.5",
		resolver.ClientIP(requestFrom("10.0.0.2:1", map[string]string{"X-Real-Ip": "::ffff:192.0.2.5"})))
}

func TestClientIPNeverTrustsXForwardedFor(t *testing.T) {
	resolver := security.NewClientIPResolver("X-Real-Ip", logging.New(&bytes.Buffer{}, slog.LevelInfo))
	request := requestFrom("10.0.0.2:1234", map[string]string{
		"X-Real-Ip":       "198.51.100.7",
		"X-Forwarded-For": "203.0.113.99",
	})

	assert.Equal(t, "198.51.100.7", resolver.ClientIP(request))
}

func TestClientIPFallsBackToThePeerAndWarnsWithoutTheAddress(t *testing.T) {
	var logs bytes.Buffer
	resolver := security.NewClientIPResolver("X-Real-Ip", logging.New(&logs, slog.LevelInfo))

	ip := resolver.ClientIP(requestFrom("10.0.0.2:1234", map[string]string{"X-Real-Ip": "not-an-ip"}))
	resolver.ClientIP(requestFrom("10.0.0.3:1234", nil))

	assert.Equal(t, "10.0.0.2", ip)
	assert.Equal(t, 1, strings.Count(logs.String(), "security.client_ip_header_invalid"),
		"the warning is rate-limited")
	assert.NotContains(t, logs.String(), "10.0.0.2", "client addresses must never be logged")
	assert.NotContains(t, logs.String(), "not-an-ip")
}

func TestClientIPUsesThePeerWhenNoHeaderIsConfigured(t *testing.T) {
	var logs bytes.Buffer
	resolver := security.NewClientIPResolver("", logging.New(&logs, slog.LevelInfo))

	ip := resolver.ClientIP(requestFrom("192.0.2.10:5555", map[string]string{"X-Real-Ip": "198.51.100.7"}))

	assert.Equal(t, "192.0.2.10", ip, "without a configured proxy header, headers are ignored")
	assert.Empty(t, logs.String())
}

func TestClientIPHandlesUnparseablePeers(t *testing.T) {
	resolver := security.NewClientIPResolver("", logging.New(&bytes.Buffer{}, slog.LevelInfo))

	assert.Equal(t, "unknown", resolver.ClientIP(requestFrom("garbage", nil)))
}
