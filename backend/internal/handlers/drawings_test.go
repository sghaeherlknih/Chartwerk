package handlers_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/testsupport/testserver"
)

const (
	drawingA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	drawingB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

func trendLine(symbol string, price float64) map[string]any {
	return map[string]any{
		"symbol":  symbol,
		"kind":    "trendLine",
		"points":  []map[string]float64{{"time": 1_764_000_000, "price": price}, {"time": 1_764_003_600, "price": price + 100}},
		"style":   map[string]any{"color": "#f9ad2b", "width": 2, "lineStyle": "solid"},
		"text":    "",
		"locked":  false,
		"visible": true,
	}
}

type drawingList struct {
	Items []struct {
		ID     string `json:"id"`
		Symbol string `json:"symbol"`
		Points []struct {
			Price float64 `json:"price"`
		} `json:"points"`
	} `json:"items"`
}

func listDrawings(t *testing.T, client *testserver.Client, symbol string) drawingList {
	t.Helper()
	response := client.Do(http.MethodGet, "/api/v1/drawings?symbol="+symbol, nil)
	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	var list drawingList
	response.Decode(t, &list)
	return list
}

func TestDrawingsCanBeCreatedListedReplacedAndDeleted(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()

	created := admin.Do(http.MethodPut, "/api/v1/drawings/"+drawingA, trendLine("btcusdt", 60000))
	require.Equal(t, http.StatusOK, created.Status, string(created.Body))
	assert.Contains(t, string(created.Body), `"symbol":"BTCUSDT"`, "symbols are normalised")

	list := listDrawings(t, admin, "BTCUSDT")
	require.Len(t, list.Items, 1)
	assert.Equal(t, drawingA, list.Items[0].ID)

	require.Equal(t, http.StatusOK, admin.Do(http.MethodPut, "/api/v1/drawings/"+drawingA, trendLine("BTCUSDT", 65000)).Status)
	list = listDrawings(t, admin, "BTCUSDT")
	require.Len(t, list.Items, 1, "saving the same id replaces the drawing")
	assert.Equal(t, 65000.0, list.Items[0].Points[0].Price)
	assert.Empty(t, listDrawings(t, admin, "ETHUSDT").Items, "drawings belong to their symbol")

	assert.Equal(t, http.StatusNoContent, admin.Do(http.MethodDelete, "/api/v1/drawings/"+drawingA, nil).Status)
	assert.Empty(t, listDrawings(t, admin, "BTCUSDT").Items)
	assert.Equal(t, http.StatusNotFound, admin.Do(http.MethodDelete, "/api/v1/drawings/"+drawingA, nil).Status)
}

func TestFibonacciLevelsAreStoredWithTheDrawing(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	fib := trendLine("BTCUSDT", 60000)
	fib["kind"] = "fibRetracement"
	fib["levels"] = []map[string]any{{"value": 0.5, "visible": true}, {"value": 1.618, "visible": false, "color": "#26a69a"}}

	require.Equal(t, http.StatusOK, admin.Do(http.MethodPut, "/api/v1/drawings/"+drawingA, fib).Status)
	response := admin.Do(http.MethodGet, "/api/v1/drawings?symbol=BTCUSDT", nil)

	require.Equal(t, http.StatusOK, response.Status)
	var list struct {
		Items []struct {
			Levels []map[string]any `json:"levels"`
		} `json:"items"`
	}
	response.Decode(t, &list)
	require.Len(t, list.Items, 1)
	assert.Equal(t, []map[string]any{{"value": 0.5, "visible": true}, {"value": 1.618, "visible": false, "color": "#26a69a"}}, list.Items[0].Levels)
	line := trendLine("BTCUSDT", 60000)
	line["levels"] = fib["levels"]
	invalid := admin.Do(http.MethodPut, "/api/v1/drawings/"+drawingB, line)
	assert.Equal(t, http.StatusBadRequest, invalid.Status, "levels belong to Fibonacci tools only")
}

func TestClearRemovesAllDrawingsOfOneSymbol(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	admin.Do(http.MethodPut, "/api/v1/drawings/"+drawingA, trendLine("BTCUSDT", 1))
	admin.Do(http.MethodPut, "/api/v1/drawings/"+drawingB, trendLine("ETHUSDT", 1))

	response := admin.Do(http.MethodDelete, "/api/v1/drawings?symbol=BTCUSDT", nil)

	require.Equal(t, http.StatusOK, response.Status)
	assert.JSONEq(t, `{"deleted":1}`, string(response.Body))
	assert.Len(t, listDrawings(t, admin, "ETHUSDT").Items, 1)
}

func TestOtherUsersCanNeitherSeeNorChangeADrawing(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	colleague := colleagueClient(t, server, admin, "colleague")
	require.Equal(t, http.StatusOK, admin.Do(http.MethodPut, "/api/v1/drawings/"+drawingA, trendLine("BTCUSDT", 60000)).Status)

	assert.Empty(t, listDrawings(t, colleague, "BTCUSDT").Items)

	overwrite := colleague.Do(http.MethodPut, "/api/v1/drawings/"+drawingA, trendLine("BTCUSDT", 1))
	assert.Equal(t, http.StatusNotFound, overwrite.Status, "a foreign id must look like a missing one")
	assert.Equal(t, "drawings.not_found", overwrite.ErrorCode())
	assert.Equal(t, http.StatusNotFound, colleague.Do(http.MethodDelete, "/api/v1/drawings/"+drawingA, nil).Status)
	colleague.Do(http.MethodDelete, "/api/v1/drawings?symbol=BTCUSDT", nil)

	list := listDrawings(t, admin, "BTCUSDT")
	require.Len(t, list.Items, 1, "the owner's drawing survives")
	assert.Equal(t, 60000.0, list.Items[0].Points[0].Price)
}

func TestDrawingInputIsValidated(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()

	badKind := trendLine("BTCUSDT", 1)
	badKind["kind"] = "virus"
	badSymbol := trendLine("BTC/USDT", 1)
	extraField := trendLine("BTCUSDT", 1)
	extraField["userId"] = "someone-else"

	assert.Equal(t, map[string]string{"kind": "invalid_value"}, fieldIssues(t, admin.Do(http.MethodPut, "/api/v1/drawings/"+drawingA, badKind)))
	assert.Equal(t, map[string]string{"symbol": "invalid_value"}, fieldIssues(t, admin.Do(http.MethodPut, "/api/v1/drawings/"+drawingA, badSymbol)))
	assert.Equal(t, http.StatusBadRequest, admin.Do(http.MethodPut, "/api/v1/drawings/"+drawingA, extraField).Status, "unknown fields are rejected")
	assert.Equal(t, http.StatusNotFound, admin.Do(http.MethodPut, "/api/v1/drawings/not-a-uuid", trendLine("BTCUSDT", 1)).Status)
	assert.Equal(t, http.StatusBadRequest, admin.Do(http.MethodGet, "/api/v1/drawings?symbol=../etc", nil).Status)
}
