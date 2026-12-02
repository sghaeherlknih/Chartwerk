package push

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Delivery limits.
const (
	sendTimeout      = 10 * time.Second
	dialTimeout      = 5 * time.Second
	maxResponseBytes = 4 << 10
	maxEndpointLen   = 1024
	// messageTTL is how long a push service keeps a message for a device that is offline.
	messageTTL = 12 * time.Hour
)

// Urgency tells push services how quickly to wake a sleeping phone (RFC 8030).
const (
	UrgencyHigh   = "high"
	UrgencyNormal = "normal"
)

// Push service hosts that receive messages. A subscription's endpoint comes from the browser, so
// it is untrusted input (security.md, SSRF): only these hosts, over https on the default port,
// are ever contacted.
var (
	allowedHosts        = []string{"fcm.googleapis.com", "updates.push.services.mozilla.com", "web.push.apple.com"}
	allowedHostSuffixes = []string{".push.apple.com", ".notify.windows.com"}

	// ErrUnsupportedService means the endpoint belongs to no known push service.
	ErrUnsupportedService = errors.New("unsupported push service")
	errBlockedAddress     = errors.New("push service resolved to a non-public address")
)

// CheckEndpoint accepts only https URLs of the known push services (Google, Apple, Mozilla,
// Microsoft).
func CheckEndpoint(raw string) error {
	if len(raw) > maxEndpointLen {
		return ErrUnsupportedService
	}
	endpoint, err := url.Parse(raw)
	if err != nil || endpoint.Scheme != "https" || endpoint.User != nil || endpoint.Port() != "" || endpoint.Fragment != "" {
		return ErrUnsupportedService
	}
	host := strings.ToLower(endpoint.Hostname())
	if net.ParseIP(host) != nil {
		return ErrUnsupportedService
	}
	for _, allowed := range allowedHosts {
		if host == allowed {
			return nil
		}
	}
	for _, suffix := range allowedHostSuffixes {
		if strings.HasSuffix(host, suffix) && len(host) > len(suffix) {
			return nil
		}
	}
	return ErrUnsupportedService
}

// Subscription is where and how to reach one browser.
type Subscription struct {
	Endpoint string
	// P256DH is the browser's public key (65 bytes), Auth its 16-byte secret.
	P256DH []byte
	Auth   []byte
}

// Result says what became of one message.
type Result int

const (
	// Delivered: the push service accepted the message.
	Delivered Result = iota
	// Gone: the subscription no longer exists (unsubscribed, app removed); delete it.
	Gone
	// Failed: rejected or unreachable this time; the subscription stays.
	Failed
)

// Sender encrypts and posts messages to push services.
type Sender struct {
	keys    *Keys
	subject string
	client  *http.Client
	check   func(string) error
	now     func() time.Time
}

// NewSender returns a sender that only reaches the known push services on public addresses and
// never follows redirects.
func NewSender(keys *Keys, subject string) *Sender {
	dialer := &net.Dialer{Timeout: dialTimeout, Control: rejectNonPublic}
	transport := &http.Transport{
		// Direct connections only: a proxy would hide the target address from the check above.
		Proxy:               nil,
		DialContext:         dialer.DialContext,
		ForceAttemptHTTP2:   true,
		TLSHandshakeTimeout: dialTimeout,
		MaxIdleConns:        20,
		IdleConnTimeout:     90 * time.Second,
	}
	client := &http.Client{
		Timeout:       sendTimeout,
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &Sender{keys: keys, subject: subject, client: client, check: CheckEndpoint, now: time.Now}
}

// rejectNonPublic refuses connections to loopback, private, link-local and similar addresses, in
// case a push service host ever resolved to one.
func rejectNonPublic(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() || sharedAddressSpace.Contains(ip) {
		return errBlockedAddress
	}
	return nil
}

// sharedAddressSpace is 100.64.0.0/10 (carrier-grade NAT), not covered by IsPrivate.
var sharedAddressSpace = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// Send delivers payload to one subscription. The returned status is the push service's HTTP
// status (0 when there was no response).
func (s *Sender) Send(ctx context.Context, sub Subscription, payload []byte, urgency string) (Result, int, error) {
	if err := s.check(sub.Endpoint); err != nil {
		return Failed, 0, err
	}
	endpoint, err := url.Parse(sub.Endpoint)
	if err != nil {
		return Failed, 0, ErrUnsupportedService
	}
	body, err := encrypt(payload, sub.P256DH, sub.Auth)
	if err != nil {
		return Failed, 0, err
	}
	authorization, err := s.keys.authorization(endpoint.Scheme+"://"+endpoint.Host, s.subject, s.now())
	if err != nil {
		return Failed, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return Failed, 0, err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", strconv.Itoa(int(messageTTL.Seconds())))
	req.Header.Set("Urgency", urgency)
	req.Header.Set("Authorization", authorization)
	resp, err := s.client.Do(req)
	if err != nil {
		// The URL holds the subscription's secret token; report only the host.
		return Failed, 0, fmt.Errorf("post to %s: %w", endpoint.Host, unwrapURLError(err))
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseBytes))
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return Delivered, resp.StatusCode, nil
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return Gone, resp.StatusCode, nil
	default:
		return Failed, resp.StatusCode, fmt.Errorf("push service %s answered %d", endpoint.Host, resp.StatusCode)
	}
}

// unwrapURLError drops the *url.Error wrapper, whose message contains the full endpoint URL.
func unwrapURLError(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err
	}
	return err
}
