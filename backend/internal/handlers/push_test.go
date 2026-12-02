package handlers_test

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/config"
	"backend/internal/push"
	"backend/internal/testsupport/testserver"
)

type pushDevice struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Service string `json:"service"`
	Alerts  bool   `json:"alerts"`
	Orders  bool   `json:"orders"`
}

type pushState struct {
	Enabled       bool         `json:"enabled"`
	PublicKey     string       `json:"publicKey"`
	Subscriptions []pushDevice `json:"subscriptions"`
}

// pushServer runs the backend with push configured. No test here sends to a real push service:
// test messages only go out when the user has no device or names an unknown one.
func pushServer(t *testing.T) *testserver.Server {
	t.Helper()
	key, err := push.GenerateKey()
	require.NoError(t, err)
	return testserver.NewServerWith(t, func(cfg *config.Config) {
		cfg.Market.RESTURL = "http://127.0.0.1:1"
		cfg.Market.StreamURL = "ws://127.0.0.1:1"
		cfg.Push = config.PushConfig{PrivateKey: key, Subject: "mailto:ops@example.org"}
	})
}

// browserSubscription is what PushSubscription.toJSON() sends, with fresh synthetic keys.
func browserSubscription(t *testing.T, endpoint, label string) map[string]any {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	require.NoError(t, err)
	auth := make([]byte, 16)
	_, err = rand.Read(auth)
	require.NoError(t, err)
	return map[string]any{
		"endpoint":       endpoint,
		"expirationTime": nil,
		"keys": map[string]string{
			"p256dh": base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
			"auth":   base64.RawURLEncoding.EncodeToString(auth),
		},
		"label": label,
	}
}

func fcmEndpoint(token string) string {
	return "https://fcm.googleapis.com/fcm/send/" + token
}

func pushStateOf(t *testing.T, client *testserver.Client) pushState {
	t.Helper()
	var state pushState
	response := client.Do(http.MethodGet, "/api/v1/push", nil)
	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	response.Decode(t, &state)
	return state
}

func TestPushIsReportedAsOffWithoutAKey(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()

	state := pushStateOf(t, admin)
	assert.False(t, state.Enabled)
	assert.Empty(t, state.PublicKey)

	register := admin.Do(http.MethodPost, "/api/v1/push/subscriptions", browserSubscription(t, fcmEndpoint("a"), "Phone"))
	assert.Equal(t, http.StatusServiceUnavailable, register.Status)
	assert.Equal(t, "push.disabled", register.ErrorCode())
	test := admin.Do(http.MethodPost, "/api/v1/push/test", map[string]any{})
	assert.Equal(t, "push.disabled", test.ErrorCode())
}

func TestDevicesCanBeRegisteredChangedAndRemoved(t *testing.T) {
	server := pushServer(t)
	admin := server.AdminClient()
	state := pushStateOf(t, admin)
	require.True(t, state.Enabled)
	assert.Len(t, state.PublicKey, 87)
	body := browserSubscription(t, fcmEndpoint("device-token"), " Pixel · Chrome ")

	created := admin.Do(http.MethodPost, "/api/v1/push/subscriptions", body)
	require.Equal(t, http.StatusCreated, created.Status, string(created.Body))
	var device pushDevice
	created.Decode(t, &device)
	assert.Equal(t, pushDevice{ID: device.ID, Label: "Pixel · Chrome", Service: "google", Alerts: true, Orders: true}, device)
	assert.NotContains(t, string(created.Body), "device-token", "the endpoint is never returned")
	assert.NotContains(t, string(created.Body), "p256dh")

	changed := admin.Do(http.MethodPatch, "/api/v1/push/subscriptions/"+device.ID, map[string]any{"label": "Mein Handy", "orders": false})
	require.Equal(t, http.StatusOK, changed.Status, string(changed.Body))

	again := admin.Do(http.MethodPost, "/api/v1/push/subscriptions", browserSubscription(t, fcmEndpoint("device-token"), "Other name"))
	require.Equal(t, http.StatusOK, again.Status, "the same browser refreshes its keys")
	var refreshed pushDevice
	again.Decode(t, &refreshed)
	assert.Equal(t, pushDevice{ID: device.ID, Label: "Mein Handy", Service: "google", Alerts: true, Orders: false}, refreshed, "name and choices stay")
	assert.Len(t, pushStateOf(t, admin).Subscriptions, 1)

	assert.Equal(t, http.StatusNoContent, admin.Do(http.MethodDelete, "/api/v1/push/subscriptions/"+device.ID, nil).Status)
	gone := admin.Do(http.MethodDelete, "/api/v1/push/subscriptions/"+device.ID, nil)
	assert.Equal(t, http.StatusNotFound, gone.Status)
	assert.Equal(t, "push.not_found", gone.ErrorCode())
	assert.Empty(t, pushStateOf(t, admin).Subscriptions)
}

func TestSubscriptionsAreValidated(t *testing.T) {
	server := pushServer(t)
	admin := server.AdminClient()
	valid := func() map[string]any { return browserSubscription(t, fcmEndpoint("x"), "Phone") }
	offCurve := make([]byte, 65)
	offCurve[0] = 4

	cases := map[string]func(map[string]any){
		"endpoint": func(b map[string]any) { b["endpoint"] = "https://169.254.169.254/latest/meta-data" },
		"keys.p256dh": func(b map[string]any) {
			b["keys"].(map[string]string)["p256dh"] = base64.RawURLEncoding.EncodeToString(offCurve)
		},
		"keys.auth": func(b map[string]any) {
			b["keys"].(map[string]string)["auth"] = base64.RawURLEncoding.EncodeToString([]byte("short"))
		},
		"label": func(b map[string]any) { b["label"] = "  " },
	}
	for field, change := range cases {
		body := valid()
		change(body)
		response := admin.Do(http.MethodPost, "/api/v1/push/subscriptions", body)
		assert.Equal(t, http.StatusBadRequest, response.Status, field)
		assert.Contains(t, string(response.Body), `"field":"`+field+`"`, field)
	}
	plainHTTP := valid()
	plainHTTP["endpoint"] = "http://fcm.googleapis.com/fcm/send/x"
	assert.Equal(t, http.StatusBadRequest, admin.Do(http.MethodPost, "/api/v1/push/subscriptions", plainHTTP).Status)
	empty := admin.Do(http.MethodPatch, "/api/v1/push/subscriptions/00000000-0000-0000-0000-000000000000", map[string]any{})
	assert.Equal(t, http.StatusBadRequest, empty.Status, "a change needs at least one field")
}

func TestDevicesPerUserAreLimited(t *testing.T) {
	server := pushServer(t)
	admin := server.AdminClient()
	for i := range 10 {
		response := admin.Do(http.MethodPost, "/api/v1/push/subscriptions", browserSubscription(t, fcmEndpoint(fmt.Sprint(i)), "Device"))
		require.Equal(t, http.StatusCreated, response.Status, string(response.Body))
	}

	tooMany := admin.Do(http.MethodPost, "/api/v1/push/subscriptions", browserSubscription(t, fcmEndpoint("11"), "Device"))
	assert.Equal(t, http.StatusConflict, tooMany.Status)
	assert.Equal(t, "push.limit_reached", tooMany.ErrorCode())
	known := admin.Do(http.MethodPost, "/api/v1/push/subscriptions", browserSubscription(t, fcmEndpoint("3"), "Device"))
	assert.Equal(t, http.StatusOK, known.Status, "a known browser can still refresh its keys")
}

func TestOtherUsersCanNeitherSeeNorChangeADevice(t *testing.T) {
	server := pushServer(t)
	admin := server.AdminClient()
	colleague := colleagueClient(t, server, admin, "colleague")
	var device pushDevice
	admin.Do(http.MethodPost, "/api/v1/push/subscriptions", browserSubscription(t, fcmEndpoint("admin-phone"), "Phone")).Decode(t, &device)

	assert.Empty(t, pushStateOf(t, colleague).Subscriptions)
	assert.Equal(t, http.StatusNotFound, colleague.Do(http.MethodPatch, "/api/v1/push/subscriptions/"+device.ID, map[string]any{"alerts": false}).Status)
	assert.Equal(t, http.StatusNotFound, colleague.Do(http.MethodDelete, "/api/v1/push/subscriptions/"+device.ID, nil).Status)
	assert.Equal(t, http.StatusNotFound, colleague.Do(http.MethodPost, "/api/v1/push/test", map[string]any{"subscriptionId": device.ID}).Status)
	assert.Len(t, pushStateOf(t, admin).Subscriptions, 1)
}

func TestABrowserBelongsToTheAccountThatRegisteredItLast(t *testing.T) {
	server := pushServer(t)
	admin := server.AdminClient()
	colleague := colleagueClient(t, server, admin, "colleague")
	require.Equal(t, http.StatusCreated, admin.Do(http.MethodPost, "/api/v1/push/subscriptions", browserSubscription(t, fcmEndpoint("shared"), "Tablet")).Status)

	require.Equal(t, http.StatusCreated, colleague.Do(http.MethodPost, "/api/v1/push/subscriptions", browserSubscription(t, fcmEndpoint("shared"), "Tablet")).Status)

	assert.Empty(t, pushStateOf(t, admin).Subscriptions, "the previous account no longer reaches the shared tablet")
	assert.Len(t, pushStateOf(t, colleague).Subscriptions, 1)
}

func TestTestMessagesAreLimited(t *testing.T) {
	server := pushServer(t)
	admin := server.AdminClient()

	first := admin.Do(http.MethodPost, "/api/v1/push/test", map[string]any{})
	require.Equal(t, http.StatusOK, first.Status, string(first.Body))
	assert.JSONEq(t, `{"delivered":0,"failed":0,"removed":0}`, string(first.Body), "no device, nothing sent")
	unknown := admin.Do(http.MethodPost, "/api/v1/push/test", map[string]any{"subscriptionId": "00000000-0000-0000-0000-000000000000"})
	assert.Equal(t, http.StatusNotFound, unknown.Status)
	for range 3 {
		admin.Do(http.MethodPost, "/api/v1/push/test", map[string]any{})
	}

	limited := admin.Do(http.MethodPost, "/api/v1/push/test", map[string]any{})
	assert.Equal(t, http.StatusTooManyRequests, limited.Status)
	assert.NotEmpty(t, limited.Header.Get("Retry-After"))
}
