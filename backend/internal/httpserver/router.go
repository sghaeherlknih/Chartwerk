package httpserver

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"backend/internal/apierror"
	"backend/internal/httpserver/middleware"
	"backend/internal/logging"
)

// Operational routes. They stay unversioned at the root (api-versioning.md).
const (
	RouteLiveness  = "/healthz"
	RouteReadiness = "/readyz"
)

// RouterConfig carries everything the router needs to wire the routes.
type RouterConfig struct {
	Logger       *logging.Logger
	MaxBodyBytes int64
	Liveness     http.HandlerFunc
	Readiness    http.HandlerFunc
}

// NewRouter returns the backend router with the shared middleware chain and all routes.
//
// Middleware order matters: the request ID comes first so every later log line carries it, the
// access log wraps the panic recovery so a recovered panic is still logged with its 500 status,
// and the body limit applies before any handler reads the body.
func NewRouter(cfg RouterConfig) *chi.Mux {
	router := chi.NewRouter()
	router.Use(middleware.RequestID)
	router.Use(middleware.AccessLog(cfg.Logger, RouteLiveness, RouteReadiness))
	router.Use(middleware.Recover(cfg.Logger))
	router.Use(middleware.BodyLimit(cfg.MaxBodyBytes))

	router.NotFound(notFound)
	router.MethodNotAllowed(methodNotAllowed)

	router.Get(RouteLiveness, cfg.Liveness)
	router.Get(RouteReadiness, cfg.Readiness)
	return router
}

func notFound(w http.ResponseWriter, r *http.Request) {
	apierror.Write(w, r, http.StatusNotFound, apierror.CodeNotFound, "The requested route does not exist.")
}

func methodNotAllowed(w http.ResponseWriter, r *http.Request) {
	apierror.Write(w, r, http.StatusMethodNotAllowed, apierror.CodeMethodNotAllowed,
		"The route does not support this HTTP method.")
}
