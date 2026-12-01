package security

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"backend/internal/logging"
)

const (
	eventClientIPHeaderInvalid = "security.client_ip_header_invalid"
	clientIPWarningInterval    = time.Minute
	unknownClientIP            = "unknown"
)

// ClientIPResolver determines the address of the browser behind the reverse proxy.
//
// It reads only the one header named in configuration (CLIENT_IP_HEADER), which the trusted
// proxy sets and overwrites. X-Forwarded-For is never consulted because clients can prepend
// arbitrary values to it (security.md). This is the single place that decides a client's IP.
type ClientIPResolver struct {
	header     string
	logger     *logging.Logger
	mu         sync.Mutex
	lastWarned time.Time
}

// NewClientIPResolver returns a resolver for the given header. An empty header means "no proxy":
// the TCP peer address is used, as during `go run` and in tests.
func NewClientIPResolver(header string, logger *logging.Logger) *ClientIPResolver {
	return &ClientIPResolver{header: header, logger: logger}
}

// ClientIP returns the client address for r. When the configured header is missing or invalid,
// it falls back to the TCP peer and logs a rate-limited warning that never contains the address.
func (c *ClientIPResolver) ClientIP(r *http.Request) string {
	if c.header == "" {
		return peerAddress(r)
	}
	if address, ok := parseAddress(r.Header.Get(c.header)); ok {
		return address
	}
	c.warnAboutHeader(r.Context())
	return peerAddress(r)
}

// parseAddress accepts a single IP address, or the first entry of a comma-separated list.
func parseAddress(raw string) (string, bool) {
	first, _, _ := strings.Cut(raw, ",")
	address, err := netip.ParseAddr(strings.TrimSpace(first))
	if err != nil {
		return "", false
	}
	return address.Unmap().String(), true
}

func peerAddress(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if address, ok := parseAddress(host); ok {
		return address
	}
	return unknownClientIP
}

func (c *ClientIPResolver) warnAboutHeader(ctx context.Context) {
	c.mu.Lock()
	now := time.Now()
	shouldWarn := now.Sub(c.lastWarned) >= clientIPWarningInterval
	if shouldWarn {
		c.lastWarned = now
	}
	c.mu.Unlock()
	if shouldWarn {
		c.logger.Warn(ctx, eventClientIPHeaderInvalid,
			"configured client IP header is missing or invalid; falling back to the peer address")
	}
}
