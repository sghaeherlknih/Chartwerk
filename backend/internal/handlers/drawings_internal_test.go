package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/logging"
	"backend/internal/security"
	"backend/internal/store"
	"backend/internal/testsupport"
)

// putDrawing calls the handler directly with an authenticated principal.
func putDrawing(t *testing.T, handler *DrawingsHandler, userID, id, symbol string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"symbol": symbol,
		"kind":   "horizontalLine",
		"points": []map[string]float64{{"time": 1_764_000_000, "price": 100}},
		"style":  map[string]any{"color": "#38bdf8", "width": 1, "lineStyle": "dashed"},
	})
	require.NoError(t, err)
	request := httptest.NewRequest(http.MethodPut, "/api/v1/drawings/"+id, bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	routeContext := chi.NewRouteContext()
	routeContext.URLParams.Add(URLParamDrawingID, id)
	ctx := context.WithValue(request.Context(), chi.RouteCtxKey, routeContext)
	request = request.WithContext(security.ContextWithPrincipal(ctx, security.Principal{UserID: userID}))
	recorder := httptest.NewRecorder()
	handler.Put(recorder, request)
	return recorder
}

func TestDrawingLimitsApplyToNewDrawingsOnly(t *testing.T) {
	pool, _ := testsupport.NewMigratedPool(t)
	st := store.New(pool)
	user, err := st.Queries().CreateUser(context.Background(), store.NewUser{Username: "limited", PasswordHash: "x", Role: "user"})
	require.NoError(t, err)
	handler := NewDrawingsHandler(st, logging.New(&bytes.Buffer{}, slog.LevelInfo))
	handler.perSymbol = 2
	handler.perUser = 3

	first := "10000000-0000-4000-8000-000000000001"
	assert.Equal(t, http.StatusOK, putDrawing(t, handler, user.ID, first, "BTCUSDT").Code)
	assert.Equal(t, http.StatusOK, putDrawing(t, handler, user.ID, "10000000-0000-4000-8000-000000000002", "BTCUSDT").Code)

	perSymbol := putDrawing(t, handler, user.ID, "10000000-0000-4000-8000-000000000003", "BTCUSDT")
	assert.Equal(t, http.StatusConflict, perSymbol.Code)
	assert.Contains(t, perSymbol.Body.String(), "drawings.limit_reached")
	assert.Equal(t, http.StatusOK, putDrawing(t, handler, user.ID, first, "BTCUSDT").Code, "replacing stays possible at the limit")

	assert.Equal(t, http.StatusOK, putDrawing(t, handler, user.ID, "10000000-0000-4000-8000-000000000004", "ETHUSDT").Code)
	assert.Equal(t, http.StatusConflict, putDrawing(t, handler, user.ID, "10000000-0000-4000-8000-000000000005", "SOLUSDT").Code,
		"the per-user total applies across symbols")
}
