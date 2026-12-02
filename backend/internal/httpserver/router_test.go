package httpserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/handlers"
	"backend/internal/health"
	"backend/internal/httpserver"
	"backend/internal/httpserver/middleware"
	"backend/internal/logging"
	"backend/internal/security"
)

// routeContractPath is the route list shared with the frontend's contract test. Both sides are
// checked against it, so a route renamed on one side fails a test instead of breaking the
// build-time-baked Next.js rewrite in production (testing.md).
const routeContractPath = "../../../contracts/routes.json"

type contractRoute struct {
	Method string `json:"method"`
	Path   string `json:"path"`
}

// newTestRouter wires the router without a database. Handlers that would need one are never
// reached in these tests: the session middleware rejects the requests first.
func newTestRouter(t *testing.T) *chi.Mux {
	t.Helper()
	logger := logging.New(&bytes.Buffer{}, slog.LevelInfo)
	return httpserver.NewRouter(httpserver.RouterConfig{
		Logger:       logger,
		MaxBodyBytes: 1024,
		Liveness:     health.Liveness(),
		Readiness:    health.Liveness(),
		Sessions:     rejectingSessions{},
		Auth:         handlers.NewAuthHandler(nil, security.NewClientIPResolver("", logger), logger),
		Users:        handlers.NewUsersHandler(nil, logger),
		Market:       handlers.NewMarketHandler(nil, nil, nil, nil, logger),
		Drawings:     handlers.NewDrawingsHandler(nil, logger),
		Alerts:       handlers.NewAlertsHandler(nil, nil, nil, nil, logger),
		Watchlists:   handlers.NewWatchlistsHandler(nil, nil, logger),
		Settings:     handlers.NewSettingsHandler(nil, logger),
		Paper:        handlers.NewPaperHandler(nil, nil, logger),
		Scripts:      handlers.NewScriptsHandler(nil, logger),
		Push:         handlers.NewPushHandler(nil, nil, logger),
	})
}

// rejectingSessions knows no session at all.
type rejectingSessions struct{}

func (rejectingSessions) Authenticate(_ context.Context, _ string) (security.Principal, error) {
	return security.Principal{}, security.ErrSessionNotFound
}

func request(router http.Handler, method, path string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(method, path, nil))
	return recorder
}

func TestRouterServesProbesWithoutAuthentication(t *testing.T) {
	router := newTestRouter(t)

	for _, path := range []string{httpserver.RouteLiveness, httpserver.RouteReadiness} {
		recorder := request(router, http.MethodGet, path)

		assert.Equal(t, http.StatusOK, recorder.Code, path)
		assert.NotEmpty(t, recorder.Header().Get(middleware.HeaderRequestID), path)
	}
}

func TestRouterDeniesEveryNonPublicRouteWithoutASession(t *testing.T) {
	router := newTestRouter(t)
	protected := 0

	walk := func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		route = strings.TrimSuffix(route, "/")
		if slices.Contains(httpserver.PublicRoutes, method+" "+route) {
			return nil
		}
		protected++
		path := strings.ReplaceAll(route, "{"+handlers.URLParamUserID+"}", "00000000-0000-4000-8000-000000000000")
		path = strings.ReplaceAll(path, "{"+handlers.URLParamDrawingID+"}", "00000000-0000-4000-8000-000000000000")
		recorder := request(router, method, path)
		assert.Equal(t, http.StatusUnauthorized, recorder.Code, "%s %s must require a session", method, route)
		assert.Contains(t, recorder.Body.String(), `"code":"auth.unauthenticated"`)
		return nil
	}
	require.NoError(t, chi.Walk(router, walk))
	assert.Positive(t, protected, "the walk must have checked protected routes")
}

func TestRouterAnswersUnknownRoutesWithTheErrorEnvelope(t *testing.T) {
	recorder := request(newTestRouter(t), http.MethodGet, "/does-not-exist")

	assert.Equal(t, http.StatusNotFound, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"code":"request.not_found"`)
	assert.Contains(t, recorder.Body.String(), `"requestId"`)
}

func TestRouterRejectsUnsupportedMethods(t *testing.T) {
	recorder := request(newTestRouter(t), http.MethodDelete, httpserver.RouteLiveness)

	assert.Equal(t, http.StatusMethodNotAllowed, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"code":"request.method_not_allowed"`)
}

func TestRouterMatchesTheSharedRouteContract(t *testing.T) {
	raw, err := os.ReadFile(routeContractPath)
	require.NoError(t, err)
	var contract []contractRoute
	require.NoError(t, json.Unmarshal(raw, &contract))

	assert.Equal(t, sortedRouteKeys(contract), registeredRouteKeys(t, newTestRouter(t)),
		"contracts/routes.json and the router must list exactly the same routes")
}

func sortedRouteKeys(routes []contractRoute) []string {
	keys := make([]string, 0, len(routes))
	for _, route := range routes {
		keys = append(keys, route.Method+" "+route.Path)
	}
	sort.Strings(keys)
	return keys
}

func registeredRouteKeys(t *testing.T, router chi.Routes) []string {
	t.Helper()
	var keys []string
	walk := func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		// chi reports mounted sub-routers with a trailing slash; the contract lists the bare path.
		if len(route) > 1 {
			route = strings.TrimSuffix(route, "/")
		}
		keys = append(keys, method+" "+route)
		return nil
	}
	require.NoError(t, chi.Walk(router, walk))
	sort.Strings(keys)
	return keys
}
