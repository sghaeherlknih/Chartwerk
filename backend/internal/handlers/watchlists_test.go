package handlers_test

import (
	"bufio"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type watchlistJSON struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Symbols []string `json:"symbols"`
}

func TestWatchlistsCanBeCreatedRenamedReorderedAndDeleted(t *testing.T) {
	_, admin, _ := marketServer(t)

	created := admin.Do(http.MethodPost, "/api/v1/watchlists", map[string]any{"name": " Krypto ", "symbols": []string{"ethusdt", "BTCUSDT", "ETHUSDT"}})
	require.Equal(t, http.StatusCreated, created.Status, string(created.Body))
	var list watchlistJSON
	created.Decode(t, &list)
	assert.Equal(t, "Krypto", list.Name)
	assert.Equal(t, []string{"ETHUSDT", "BTCUSDT"}, list.Symbols, "normalised, duplicates dropped, order kept")

	updated := admin.Do(http.MethodPatch, "/api/v1/watchlists/"+list.ID, map[string]any{"name": "Majors", "symbols": []string{"BTCUSDT", "ETHUSDT"}})
	require.Equal(t, http.StatusOK, updated.Status, string(updated.Body))
	assert.JSONEq(t, `{"id":"`+list.ID+`","name":"Majors","symbols":["BTCUSDT","ETHUSDT"]}`, string(updated.Body))

	all := admin.Do(http.MethodGet, "/api/v1/watchlists", nil)
	require.Equal(t, http.StatusOK, all.Status)
	assert.JSONEq(t, `{"items":[{"id":"`+list.ID+`","name":"Majors","symbols":["BTCUSDT","ETHUSDT"]}]}`, string(all.Body))

	assert.Equal(t, http.StatusNoContent, admin.Do(http.MethodDelete, "/api/v1/watchlists/"+list.ID, nil).Status)
	gone := admin.Do(http.MethodDelete, "/api/v1/watchlists/"+list.ID, nil)
	assert.Equal(t, http.StatusNotFound, gone.Status)
	assert.Equal(t, "watchlists.not_found", gone.ErrorCode())
}

func TestWatchlistInputIsValidated(t *testing.T) {
	_, admin, _ := marketServer(t)
	cases := map[string]map[string]any{
		"name":    {"name": strings.Repeat("x", 41)},
		"symbols": {"name": "x", "symbols": []string{"NOPEUSDT"}},
	}
	for field, body := range cases {
		response := admin.Do(http.MethodPost, "/api/v1/watchlists", body)
		assert.Equal(t, http.StatusBadRequest, response.Status, field)
		assert.Contains(t, string(response.Body), `"field":"`+field+`"`, field)
	}
	blank := admin.Do(http.MethodPost, "/api/v1/watchlists", map[string]any{"name": "   "})
	assert.Equal(t, http.StatusBadRequest, blank.Status)
	malformed := admin.Do(http.MethodPost, "/api/v1/watchlists", map[string]any{"name": "x", "symbols": []string{"BTC/USDT"}})
	assert.Equal(t, http.StatusBadRequest, malformed.Status)
}

func TestOtherUsersCanNeitherSeeNorChangeAWatchlist(t *testing.T) {
	server, admin, _ := marketServer(t)
	colleague := colleagueClient(t, server, admin, "colleague")
	created := admin.Do(http.MethodPost, "/api/v1/watchlists", map[string]any{"name": "Privat", "symbols": []string{"BTCUSDT"}})
	var list watchlistJSON
	created.Decode(t, &list)

	assert.JSONEq(t, `{"items":[]}`, string(colleague.Do(http.MethodGet, "/api/v1/watchlists", nil).Body))
	assert.Equal(t, http.StatusNotFound, colleague.Do(http.MethodPatch, "/api/v1/watchlists/"+list.ID, map[string]any{"name": "Meins"}).Status)
	assert.Equal(t, http.StatusNotFound, colleague.Do(http.MethodDelete, "/api/v1/watchlists/"+list.ID, nil).Status)
}

func TestTickerStreamSendsLiveStatisticsOfSeveralSymbols(t *testing.T) {
	_, admin, provider := marketServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	response := admin.OpenStream(ctx, "/api/v1/market/tickers/stream?symbols=btcusdt,ETHUSDT")
	defer func() { _ = response.Body.Close() }()
	require.Equal(t, http.StatusOK, response.StatusCode)
	reader := bufio.NewReader(response.Body)

	assert.ElementsMatch(t, []string{"btcusdt@miniTicker", "ethusdt@miniTicker"}, provider.WaitForSubscribe(t))
	provider.Push(t, "ethusdt@miniTicker", `{"e":"24hrMiniTicker","E":1700000000000,"s":"ETHUSDT","c":"2050","o":"2000","h":"2100","l":"1990","v":"10","q":"20500"}`)

	for {
		name, data := readEvent(t, reader)
		if name != "ticker" {
			continue
		}
		assert.Contains(t, data, `"symbol":"ETHUSDT"`)
		assert.Contains(t, data, `"lastPrice":2050`)
		assert.Contains(t, data, `"changePercent":2.5`)
		return
	}
}

func TestTickerStreamValidatesSymbols(t *testing.T) {
	_, admin, _ := marketServer(t)

	malformed := admin.Do(http.MethodGet, "/api/v1/market/tickers/stream?symbols=BTC/USDT", nil)
	assert.Equal(t, http.StatusBadRequest, malformed.Status)
	unknown := admin.Do(http.MethodGet, "/api/v1/market/tickers/stream?symbols=NOPEUSDT", nil)
	assert.Equal(t, http.StatusNotFound, unknown.Status)
	tooMany := admin.Do(http.MethodGet, "/api/v1/market/tickers/stream?symbols="+strings.TrimSuffix(strings.Repeat("BTCUSDT,", 51), ","), nil)
	assert.Equal(t, http.StatusBadRequest, tooMany.Status)
}
