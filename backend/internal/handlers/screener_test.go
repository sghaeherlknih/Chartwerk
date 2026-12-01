package handlers_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type screenerResponse struct {
	Items []struct {
		Symbol        string  `json:"symbol"`
		Quote         string  `json:"quote"`
		ChangePercent float64 `json:"changePercent"`
		QuoteVolume   float64 `json:"quoteVolume"`
		Trades        int64   `json:"trades"`
		RangePosition float64 `json:"rangePosition"`
	} `json:"items"`
	Total     int      `json:"total"`
	Quotes    []string `json:"quotes"`
	UpdatedAt string   `json:"updatedAt"`
	Stale     bool     `json:"stale"`
}

func TestScreenerListsCatalogSymbolsByVolume(t *testing.T) {
	_, client, _ := marketServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/screener", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	var body screenerResponse
	require.NoError(t, json.Unmarshal(response.Body, &body))
	require.Len(t, body.Items, 2, "symbols outside the catalog are left out")
	assert.Equal(t, "BTCUSDT", body.Items[0].Symbol, "largest volume first by default")
	assert.InDelta(t, 5.0, body.Items[0].ChangePercent, 1e-9)
	assert.Equal(t, int64(500), body.Items[0].Trades)
	assert.InDelta(t, 75.0, body.Items[0].RangePosition, 1e-9)
	assert.Equal(t, 2, body.Total)
	assert.Equal(t, []string{"USDT"}, body.Quotes)
	assert.NotEmpty(t, body.UpdatedAt)
	assert.False(t, body.Stale)
}

func TestScreenerAppliesFiltersAndSorting(t *testing.T) {
	_, client, _ := marketServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/screener?quote=usdt&query=eth&maxChange=0&sort=changePercent&order=asc&limit=1", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	var body screenerResponse
	require.NoError(t, json.Unmarshal(response.Body, &body))
	require.Len(t, body.Items, 1)
	assert.Equal(t, "ETHUSDT", body.Items[0].Symbol)
	assert.Equal(t, 1, body.Total)
}

func TestScreenerValidatesItsInput(t *testing.T) {
	_, client, _ := marketServer(t)

	for _, query := range []string{
		"quote=US-DT", "quote=A", "query=%3Cb%3E", "sort=price", "order=up", "limit=0", "limit=201", "offset=-1",
		"minVolume=-1", "minVolume=abc", "minVolume=NaN", "minChange=-101", "maxChange=Inf", "minChange=5&maxChange=1",
	} {
		response := client.Do(http.MethodGet, "/api/v1/market/screener?"+query, nil)

		assert.Equal(t, http.StatusBadRequest, response.Status, query)
		assert.Equal(t, "request.validation_failed", response.ErrorCode(), query)
	}
}

func TestScreenerReportsAnUnavailableProvider(t *testing.T) {
	_, client, provider := marketServer(t)
	provider.FailREST()

	response := client.Do(http.MethodGet, "/api/v1/market/screener", nil)

	assert.Equal(t, http.StatusServiceUnavailable, response.Status)
	assert.Equal(t, "market.unavailable", response.ErrorCode())
}
