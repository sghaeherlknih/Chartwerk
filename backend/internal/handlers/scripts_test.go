package handlers_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/testsupport/testserver"
)

type scriptResponse struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Source string `json:"source"`
}

func TestScriptsCanBeCreatedChangedAndDeleted(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	source := "fast = ema(close, 9)\nplot(fast)"

	created := admin.Do(http.MethodPost, "/api/v1/scripts", map[string]any{"name": " Mein EMA ", "source": source})
	require.Equal(t, http.StatusCreated, created.Status, string(created.Body))
	var script scriptResponse
	created.Decode(t, &script)
	assert.Equal(t, "Mein EMA", script.Name)
	assert.Equal(t, source, script.Source)

	updated := admin.Do(http.MethodPut, "/api/v1/scripts/"+script.ID, map[string]any{"name": "EMA 20", "source": "plot(ema(close, 20))"})
	require.Equal(t, http.StatusOK, updated.Status, string(updated.Body))
	assert.Contains(t, string(updated.Body), `"name":"EMA 20"`)
	listed := admin.Do(http.MethodGet, "/api/v1/scripts", nil)
	assert.Contains(t, string(listed.Body), `"source":"plot(ema(close, 20))"`)

	assert.Equal(t, http.StatusNoContent, admin.Do(http.MethodDelete, "/api/v1/scripts/"+script.ID, nil).Status)
	gone := admin.Do(http.MethodDelete, "/api/v1/scripts/"+script.ID, nil)
	assert.Equal(t, http.StatusNotFound, gone.Status)
	assert.Equal(t, "scripts.not_found", gone.ErrorCode())
}

func TestScriptInputIsValidated(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	cases := map[string]map[string]any{
		"name":   {"name": "  ", "source": "plot(close)"},
		"source": {"name": "x", "source": strings.Repeat("a", 20001)},
	}
	for field, body := range cases {
		response := admin.Do(http.MethodPost, "/api/v1/scripts", body)
		assert.Equal(t, http.StatusBadRequest, response.Status, field)
		assert.Contains(t, string(response.Body), `"field":"`+field+`"`, field)
	}
	control := admin.Do(http.MethodPost, "/api/v1/scripts", map[string]any{"name": "x", "source": "plot(close)\u0000"})
	assert.Equal(t, http.StatusBadRequest, control.Status)
	multiline := admin.Do(http.MethodPost, "/api/v1/scripts", map[string]any{"name": "x", "source": "a = 1\r\n\tplot(a)"})
	assert.Equal(t, http.StatusCreated, multiline.Status, "line breaks and tabs are fine")
}

func TestOtherUsersCanNeitherSeeNorChangeAScript(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()
	colleague := colleagueClient(t, server, admin, "colleague")
	created := admin.Do(http.MethodPost, "/api/v1/scripts", map[string]any{"name": "Privat", "source": "plot(close)"})
	var script scriptResponse
	created.Decode(t, &script)

	assert.JSONEq(t, `{"items":[]}`, string(colleague.Do(http.MethodGet, "/api/v1/scripts", nil).Body))
	assert.Equal(t, http.StatusNotFound, colleague.Do(http.MethodPut, "/api/v1/scripts/"+script.ID, map[string]any{"name": "x", "source": ""}).Status)
	assert.Equal(t, http.StatusNotFound, colleague.Do(http.MethodDelete, "/api/v1/scripts/"+script.ID, nil).Status)
}
