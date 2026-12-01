package handlers_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/testsupport/testserver"
)

func TestChartSettingsAreSavedPerUser(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	colleague := colleagueClient(t, server, admin, "colleague")

	empty := admin.Do(http.MethodGet, "/api/v1/settings/chart", nil)
	require.Equal(t, http.StatusOK, empty.Status, string(empty.Body))
	assert.JSONEq(t, `{"data":null,"updatedAt":null}`, string(empty.Body))

	saved := admin.Do(http.MethodPut, "/api/v1/settings/chart", map[string]any{"data": map[string]any{"symbol": "ETHUSDT", "interval": "4h"}})
	require.Equal(t, http.StatusOK, saved.Status, string(saved.Body))
	replaced := admin.Do(http.MethodPut, "/api/v1/settings/chart", map[string]any{"data": map[string]any{"symbol": "SOLUSDT"}})
	require.Equal(t, http.StatusOK, replaced.Status)

	read := admin.Do(http.MethodGet, "/api/v1/settings/chart", nil)
	assert.Contains(t, string(read.Body), `"data":{"symbol":"SOLUSDT"}`, "the last save wins")
	assert.Contains(t, string(colleague.Do(http.MethodGet, "/api/v1/settings/chart", nil).Body), `"data":null`, "settings are per user")
}

func TestChartSettingsMustBeABoundedObject(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()

	for name, body := range map[string]any{
		"array":   map[string]any{"data": []int{1, 2}},
		"string":  map[string]any{"data": "x"},
		"missing": map[string]any{},
		"huge":    map[string]any{"data": map[string]any{"x": strings.Repeat("a", 40*1024)}},
	} {
		response := admin.Do(http.MethodPut, "/api/v1/settings/chart", body)
		assert.Equal(t, http.StatusBadRequest, response.Status, name)
	}
}
