package handlers_test

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/config"
	"backend/internal/testsupport/fakemarket"
	"backend/internal/testsupport/testserver"
)

type alertJSON struct {
	ID           string  `json:"id"`
	Symbol       string  `json:"symbol"`
	Metric       string  `json:"metric"`
	Condition    string  `json:"condition"`
	Price        float64 `json:"price"`
	Frequency    string  `json:"frequency"`
	Message      string  `json:"message"`
	Status       string  `json:"status"`
	TriggerCount int     `json:"triggerCount"`
}

func newAlertBody(price float64) map[string]any {
	return map[string]any{"symbol": "btcusdt", "condition": "crossingUp", "price": price, "frequency": "once", "message": " Ausbruch "}
}

func createAlert(t *testing.T, client *testserver.Client, body map[string]any) alertJSON {
	t.Helper()
	response := client.Do(http.MethodPost, "/api/v1/alerts", body)
	require.Equal(t, http.StatusCreated, response.Status, string(response.Body))
	var alert alertJSON
	response.Decode(t, &alert)
	return alert
}

func listAlerts(t *testing.T, client *testserver.Client) []alertJSON {
	t.Helper()
	response := client.Do(http.MethodGet, "/api/v1/alerts", nil)
	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	var list struct {
		Items []alertJSON `json:"items"`
	}
	response.Decode(t, &list)
	return list.Items
}

func TestAlertsCanBeCreatedPausedResumedAndDeleted(t *testing.T) {
	_, admin, _ := marketServer(t)

	alert := createAlert(t, admin, newAlertBody(106))
	assert.Equal(t, alertJSON{ID: alert.ID, Symbol: "BTCUSDT", Metric: "price", Condition: "crossingUp", Price: 106, Frequency: "once", Message: "Ausbruch", Status: "active"}, alert)
	assert.Equal(t, []alertJSON{alert}, listAlerts(t, admin))

	paused := admin.Do(http.MethodPatch, "/api/v1/alerts/"+alert.ID, map[string]any{"active": false})
	require.Equal(t, http.StatusOK, paused.Status, string(paused.Body))
	assert.Contains(t, string(paused.Body), `"status":"paused"`)
	repriced := admin.Do(http.MethodPatch, "/api/v1/alerts/"+alert.ID, map[string]any{"price": 110, "condition": "crossing"})
	require.Equal(t, http.StatusOK, repriced.Status, string(repriced.Body))
	assert.Contains(t, string(repriced.Body), `"status":"active"`, "changing the level re-arms the alert")
	assert.Contains(t, string(repriced.Body), `"price":110`)

	assert.Equal(t, http.StatusNoContent, admin.Do(http.MethodDelete, "/api/v1/alerts/"+alert.ID, nil).Status)
	assert.Empty(t, listAlerts(t, admin))
	missing := admin.Do(http.MethodDelete, "/api/v1/alerts/"+alert.ID, nil)
	assert.Equal(t, http.StatusNotFound, missing.Status)
	assert.Equal(t, "alerts.not_found", missing.ErrorCode())
}

func TestAlertInputIsValidated(t *testing.T) {
	_, admin, _ := marketServer(t)
	cases := map[string]map[string]any{
		"symbol":    {"symbol": "NOPEUSDT", "condition": "crossing", "price": 1, "frequency": "once"},
		"condition": {"symbol": "BTCUSDT", "condition": "touching", "price": 1, "frequency": "once"},
		"price":     {"symbol": "BTCUSDT", "condition": "crossing", "price": -5, "frequency": "once"},
		"frequency": {"symbol": "BTCUSDT", "condition": "crossing", "price": 1, "frequency": "daily"},
		"message":   {"symbol": "BTCUSDT", "condition": "crossing", "price": 1, "frequency": "once", "message": strings.Repeat("x", 201)},
	}
	for field, body := range cases {
		response := admin.Do(http.MethodPost, "/api/v1/alerts", body)

		assert.Equal(t, http.StatusBadRequest, response.Status, field)
		assert.Contains(t, string(response.Body), `"field":"`+field+`"`, field)
	}
	unknown := admin.Do(http.MethodPost, "/api/v1/alerts", map[string]any{"symbol": "BTCUSDT", "condition": "crossing", "price": 1, "frequency": "once", "extra": true})
	assert.Equal(t, http.StatusBadRequest, unknown.Status, "unknown fields are refused")
	badID := admin.Do(http.MethodPatch, "/api/v1/alerts/not-a-uuid", map[string]any{"active": true})
	assert.Equal(t, http.StatusNotFound, badID.Status)
}

func TestAlertsOnDerivativesFiguresNeedARecordedBaseAsset(t *testing.T) {
	provider := fakemarket.New(t)
	server := testserver.NewServerWith(t, func(cfg *config.Config) {
		cfg.Market.RESTURL = provider.REST.URL
		cfg.Market.StreamURL = provider.StreamURL()
		cfg.Market.DerivativesAssets = []string{"BTC"}
	})
	admin := server.AdminClient()

	funding := createAlert(t, admin, map[string]any{"symbol": "BTCUSDT", "metric": "funding", "condition": "crossingUp", "price": 0.01, "frequency": "once"})
	assert.Equal(t, "funding", funding.Metric)
	falling := createAlert(t, admin, map[string]any{"symbol": "BTCUSDT", "metric": "openInterestChange1h", "condition": "below", "price": -5, "frequency": "everyTime"})
	assert.Equal(t, -5.0, falling.Price, "a figure's level may be negative")

	cases := map[string]map[string]any{
		"an asset that is not recorded": {"symbol": "ETHUSDT", "metric": "funding", "condition": "above", "price": 0.01, "frequency": "once"},
		"an unknown metric":             {"symbol": "BTCUSDT", "metric": "volume", "condition": "above", "price": 1, "frequency": "once"},
	}
	for name, body := range cases {
		response := admin.Do(http.MethodPost, "/api/v1/alerts", body)
		assert.Equal(t, http.StatusBadRequest, response.Status, name)
		assert.Contains(t, string(response.Body), `"field":"metric"`, name)
	}
	tooHigh := admin.Do(http.MethodPost, "/api/v1/alerts", map[string]any{"symbol": "BTCUSDT", "metric": "funding", "condition": "above", "price": 1000, "frequency": "once"})
	assert.Contains(t, string(tooHigh.Body), `"field":"price"`)

	moved := admin.Do(http.MethodPatch, "/api/v1/alerts/"+funding.ID, map[string]any{"price": -0.02})
	require.Equal(t, http.StatusOK, moved.Status, string(moved.Body))
	assert.Contains(t, string(moved.Body), `"price":-0.02`)
	price := createAlert(t, admin, newAlertBody(106))
	negative := admin.Do(http.MethodPatch, "/api/v1/alerts/"+price.ID, map[string]any{"price": -0.02})
	assert.Equal(t, http.StatusBadRequest, negative.Status, "a price stays above zero")
	assert.Contains(t, string(negative.Body), `"field":"price"`)
}

func TestAlertsOnDerivativesFiguresAreRefusedWhileNothingIsRecorded(t *testing.T) {
	_, admin, _ := marketServer(t)

	response := admin.Do(http.MethodPost, "/api/v1/alerts", map[string]any{"symbol": "BTCUSDT", "metric": "funding", "condition": "above", "price": 0.01, "frequency": "once"})

	assert.Equal(t, http.StatusBadRequest, response.Status)
	assert.Contains(t, string(response.Body), `"field":"metric"`)
}

func TestOtherUsersCanNeitherSeeNorChangeAnAlert(t *testing.T) {
	server, admin, _ := marketServer(t)
	colleague := colleagueClient(t, server, admin, "colleague")
	alert := createAlert(t, admin, newAlertBody(106))

	assert.Empty(t, listAlerts(t, colleague))
	update := colleague.Do(http.MethodPatch, "/api/v1/alerts/"+alert.ID, map[string]any{"active": false})
	assert.Equal(t, http.StatusNotFound, update.Status)
	assert.Equal(t, http.StatusNotFound, colleague.Do(http.MethodDelete, "/api/v1/alerts/"+alert.ID, nil).Status)
	assert.Equal(t, "active", listAlerts(t, admin)[0].Status)
}

// kline is a one-minute bar update of BTCUSDT as the provider streams it.
func kline(openMillis int64, closePrice, high, low float64) string {
	return fmt.Sprintf(`{"e":"kline","E":%d,"s":"BTCUSDT","k":{"t":%d,"T":%d,"s":"BTCUSDT","i":"1m",`+
		`"f":1,"L":2,"o":"105","c":"%g","h":"%g","l":"%g","v":"2","n":2,"x":false,"q":"1","V":"1","Q":"1","B":"0"}}`,
		openMillis+1000, openMillis, openMillis+59999, closePrice, high, low)
}

func TestFiredAlertsReachTheOpenAppAndTheLog(t *testing.T) {
	_, admin, provider := marketServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	stream := admin.OpenStream(ctx, "/api/v1/alerts/stream")
	defer func() { _ = stream.Body.Close() }()
	require.Equal(t, http.StatusOK, stream.StatusCode)
	assert.Equal(t, "text/event-stream", stream.Header.Get("Content-Type"))
	reader := bufio.NewReader(stream.Body)

	alert := createAlert(t, admin, newAlertBody(106))
	assert.Contains(t, provider.WaitForSubscribe(t), "btcusdt@kline_1m", "the engine watches the symbol")

	// The price moves from 105 to 107 within the minute: the alert at 106 fires once.
	provider.Push(t, "btcusdt@kline_1m", kline(1_700_000_040_000, 105, 105.5, 104.5))
	provider.Push(t, "btcusdt@kline_1m", kline(1_700_000_040_000, 107, 107.2, 104.5))

	name, data := readEvent(t, reader)
	for name != "alert" {
		name, data = readEvent(t, reader)
	}
	assert.Contains(t, data, `"level":106`)
	assert.Contains(t, data, `"price":107`)
	assert.Contains(t, data, `"message":"Ausbruch"`)
	assert.Contains(t, data, `"id":"`+alert.ID+`"`)
	assert.Contains(t, data, `"status":"triggered"`)

	log := admin.Do(http.MethodGet, "/api/v1/alerts/events", nil)
	require.Equal(t, http.StatusOK, log.Status, string(log.Body))
	assert.Contains(t, string(log.Body), `"unseen":1`)
	assert.Contains(t, string(log.Body), `"symbol":"BTCUSDT"`)
	assert.Equal(t, "triggered", listAlerts(t, admin)[0].Status)

	assert.Equal(t, http.StatusNoContent, admin.Do(http.MethodPost, "/api/v1/alerts/events/seen", map[string]any{}).Status)
	assert.Contains(t, string(admin.Do(http.MethodGet, "/api/v1/alerts/events", nil).Body), `"unseen":0`)
	cleared := admin.Do(http.MethodDelete, "/api/v1/alerts/events", nil)
	assert.JSONEq(t, `{"deleted":1}`, string(cleared.Body))
}
