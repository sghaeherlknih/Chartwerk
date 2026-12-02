package push

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOnlyKnownPushServicesAreAccepted(t *testing.T) {
	for endpoint, allowed := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/abc":                 true,
		"https://updates.push.services.mozilla.com/wpush/v2/abc":  true,
		"https://web.push.apple.com/QGx":                          true,
		"https://api.push.apple.com/3/device/x":                   true,
		"https://wns2-db5p.notify.windows.com/w/?token=abc":       true,
		"http://fcm.googleapis.com/fcm/send/abc":                  false,
		"https://fcm.googleapis.com:8443/fcm/send/abc":            false,
		"https://user:pw@fcm.googleapis.com/fcm/send/abc":         false,
		"https://fcm.googleapis.com.evil.example/x":               false,
		"https://evilpush.apple.com.example/x":                    false,
		"https://push.apple.com/x":                                false,
		"https://.notify.windows.com/x":                           false,
		"https://127.0.0.1/x":                                     false,
		"https://[::1]/x":                                         false,
		"https://localhost/x":                                     false,
		"https://fcm.googleapis.com/" + strings.Repeat("a", 1100): false,
		"": false,
	} {
		err := CheckEndpoint(endpoint)
		if allowed {
			assert.NoError(t, err, endpoint)
		} else {
			assert.ErrorIs(t, err, ErrUnsupportedService, endpoint)
		}
	}
}

func TestConnectionsToNonPublicAddressesAreRefused(t *testing.T) {
	for address, blocked := range map[string]bool{
		"127.0.0.1:443":                  true,
		"10.1.2.3:443":                   true,
		"192.168.1.1:443":                true,
		"169.254.169.254:443":            true,
		"100.64.0.1:443":                 true,
		"[::1]:443":                      true,
		"[fe80::1]:443":                  true,
		"0.0.0.0:443":                    true,
		"142.250.185.74:443":             false,
		"[2a00:1450:4001:82b::200a]:443": false,
	} {
		err := rejectNonPublic("tcp", address, nil)
		if blocked {
			assert.ErrorIs(t, err, errBlockedAddress, address)
		} else {
			assert.NoError(t, err, address)
		}
	}
}

type recordedRequest struct {
	header http.Header
	body   []byte
}

// testSender posts to a local TLS server instead of a real push service.
func testSender(t *testing.T, status int, location string) (*Sender, *Subscription, *ecdh.PrivateKey, chan recordedRequest) {
	t.Helper()
	requests := make(chan recordedRequest, 4)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests <- recordedRequest{header: r.Header.Clone(), body: body}
		if location != "" {
			w.Header().Set("Location", location)
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)

	encoded, err := GenerateKey()
	require.NoError(t, err)
	keys, err := ParseKeys(encoded)
	require.NoError(t, err)
	sender := NewSender(keys, "mailto:ops@example.org")
	sender.client = server.Client()
	sender.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	sender.check = func(string) error { return nil }
	sender.now = func() time.Time { return time.Unix(1_800_000_000, 0) }

	uaKey, err := ecdh.P256().GenerateKey(rand.Reader)
	require.NoError(t, err)
	sub := &Subscription{Endpoint: server.URL + "/send/secret-token", P256DH: uaKey.PublicKey().Bytes(), Auth: []byte("0123456789abcdef")}
	return sender, sub, uaKey, requests
}

func TestSendPostsAnEncryptedSignedMessage(t *testing.T) {
	sender, sub, uaKey, requests := testSender(t, http.StatusCreated, "")

	result, status, err := sender.Send(context.Background(), *sub, []byte(`{"kind":"test"}`), UrgencyHigh)

	require.NoError(t, err)
	assert.Equal(t, Delivered, result)
	assert.Equal(t, http.StatusCreated, status)
	request := <-requests
	assert.Equal(t, "aes128gcm", request.header.Get("Content-Encoding"))
	assert.Equal(t, "43200", request.header.Get("TTL"))
	assert.Equal(t, "high", request.header.Get("Urgency"))
	assert.True(t, strings.HasPrefix(request.header.Get("Authorization"), "vapid t="))
	opened, err := decrypt(request.body, uaKey, sub.Auth)
	require.NoError(t, err)
	assert.JSONEq(t, `{"kind":"test"}`, string(opened))
}

func TestSendMapsPushServiceAnswers(t *testing.T) {
	for status, expected := range map[int]Result{
		http.StatusOK:                  Delivered,
		http.StatusNotFound:            Gone,
		http.StatusGone:                Gone,
		http.StatusTooManyRequests:     Failed,
		http.StatusInternalServerError: Failed,
		http.StatusBadRequest:          Failed,
	} {
		sender, sub, _, _ := testSender(t, status, "")
		result, got, _ := sender.Send(context.Background(), *sub, []byte("{}"), UrgencyNormal)
		assert.Equal(t, expected, result, status)
		assert.Equal(t, status, got)
	}
}

func TestSendNeverFollowsRedirects(t *testing.T) {
	sender, sub, _, requests := testSender(t, http.StatusFound, "http://169.254.169.254/latest/meta-data")

	result, status, err := sender.Send(context.Background(), *sub, []byte("{}"), UrgencyNormal)

	assert.Equal(t, Failed, result)
	assert.Equal(t, http.StatusFound, status)
	assert.Error(t, err)
	assert.Len(t, requests, 1, "only the push service itself was contacted")
}

func TestSendErrorsDoNotRevealTheEndpointToken(t *testing.T) {
	sender, sub, _, _ := testSender(t, http.StatusOK, "")
	sub.Endpoint = "https://127.0.0.1:1/send/secret-token"

	result, _, err := sender.Send(context.Background(), *sub, []byte("{}"), UrgencyNormal)

	assert.Equal(t, Failed, result)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "secret-token")
}

func TestSendRefusesUnknownServicesBeforeConnecting(t *testing.T) {
	sender, sub, _, requests := testSender(t, http.StatusOK, "")
	sender.check = CheckEndpoint

	result, _, err := sender.Send(context.Background(), *sub, []byte("{}"), UrgencyNormal)

	assert.Equal(t, Failed, result)
	assert.ErrorIs(t, err, ErrUnsupportedService)
	assert.Empty(t, requests)
}
