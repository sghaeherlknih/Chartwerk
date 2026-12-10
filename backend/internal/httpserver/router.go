package httpserver

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"backend/internal/apierror"
	"backend/internal/handlers"
	"backend/internal/httpserver/middleware"
	"backend/internal/logging"
	"backend/internal/security"
)

// Operational routes. They stay unversioned at the root (api-versioning.md).
const (
	RouteLiveness  = "/healthz"
	RouteReadiness = "/readyz"
)

// PublicRoutes is the explicit allowlist of routes reachable without a session. Every other route
// requires one: the router denies by default (security.md).
var PublicRoutes = []string{
	"GET " + RouteLiveness,
	"GET " + RouteReadiness,
	"GET /auth/v1/setup",
	"POST /auth/v1/setup",
	"POST /auth/v1/login",
}

// RouterConfig carries everything the router needs to wire the routes.
type RouterConfig struct {
	Logger       *logging.Logger
	MaxBodyBytes int64
	Liveness     http.HandlerFunc
	Readiness    http.HandlerFunc
	Sessions     security.SessionAuthenticator
	Auth         *handlers.AuthHandler
	Users        *handlers.UsersHandler
	Market       *handlers.MarketHandler
	Drawings     *handlers.DrawingsHandler
	Alerts       *handlers.AlertsHandler
	Watchlists   *handlers.WatchlistsHandler
	Settings     *handlers.SettingsHandler
	Paper        *handlers.PaperHandler
	Scripts      *handlers.ScriptsHandler
	Push         *handlers.PushHandler
	Portfolio    *handlers.PortfolioHandler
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

	requireSession := security.RequireSession(cfg.Sessions, cfg.Logger)
	requireCSRF := security.RequireCSRF(cfg.Logger)
	requireSecondFactor := security.RequireSecondFactor(cfg.Logger)

	router.Route("/auth/v1", func(auth chi.Router) {
		auth.Get("/setup", cfg.Auth.SetupStatus)
		auth.Post("/setup", cfg.Auth.Setup)
		auth.Post("/login", cfg.Auth.Login)
		auth.Group(func(signedIn chi.Router) {
			signedIn.Use(requireSession, requireCSRF)
			signedIn.Get("/session", cfg.Auth.Session)
			signedIn.Post("/logout", cfg.Auth.Logout)
			// The second sign-in step: reachable with only the password proven.
			signedIn.Post("/passkeys/enroll/begin", cfg.Auth.PasskeyEnrollBegin)
			signedIn.Post("/passkeys/enroll/finish", cfg.Auth.PasskeyEnrollFinish)
			signedIn.Post("/passkeys/verify/begin", cfg.Auth.PasskeyVerifyBegin)
			signedIn.Post("/passkeys/verify/finish", cfg.Auth.PasskeyVerifyFinish)
			signedIn.Post("/recovery", cfg.Auth.RecoveryCode)
			signedIn.With(requireSecondFactor).Post("/password", cfg.Auth.ChangePassword)
		})
	})

	router.Route("/api/v1", func(api chi.Router) {
		api.Use(requireSession, requireCSRF, requireSecondFactor, security.RequireCurrentPassword(cfg.Logger))
		api.Route("/account", func(account chi.Router) {
			account.Get("/passkeys", cfg.Auth.ListPasskeys)
			account.Post("/passkeys/begin", cfg.Auth.AddPasskeyBegin)
			account.Post("/passkeys/finish", cfg.Auth.AddPasskeyFinish)
			account.Patch("/passkeys/{"+handlers.URLParamPasskeyID+"}", cfg.Auth.RenamePasskey)
			account.Delete("/passkeys/{"+handlers.URLParamPasskeyID+"}", cfg.Auth.DeletePasskey)
			account.Get("/recovery-codes", cfg.Auth.RecoveryCodeStatus)
			account.Post("/recovery-codes", cfg.Auth.RenewRecoveryCodes)
			account.Get("/sessions", cfg.Auth.ListSessions)
			account.Post("/sessions/revoke-others", cfg.Auth.RevokeOtherSessions)
			account.Delete("/sessions/{"+handlers.URLParamSessionID+"}", cfg.Auth.RevokeSession)
		})
		api.Route("/market", func(marketRoutes chi.Router) {
			marketRoutes.Get("/symbols", cfg.Market.Symbols)
			marketRoutes.Get("/candles", cfg.Market.Candles)
			marketRoutes.Get("/tickers", cfg.Market.Tickers)
			marketRoutes.Get("/stream", cfg.Market.Stream)
			marketRoutes.Get("/tickers/stream", cfg.Market.TickerStream)
			marketRoutes.Get("/screener", cfg.Market.Screener)
			marketRoutes.Get("/open-interest", cfg.Market.OpenInterest)
			marketRoutes.Get("/orderbook", cfg.Market.OrderBook)
			marketRoutes.Get("/liquidations", cfg.Market.Liquidations)
			marketRoutes.Get("/funding", cfg.Market.Funding)
			marketRoutes.Get("/premium", cfg.Market.Premium)
			marketRoutes.Get("/derivatives", cfg.Market.Derivatives)
			marketRoutes.Get("/basis", cfg.Market.Basis)
			marketRoutes.Get("/coinbase-premium", cfg.Market.CoinbasePremium)
		})
		api.Get("/drawings", cfg.Drawings.List)
		api.Delete("/drawings", cfg.Drawings.Clear)
		api.Put("/drawings/{"+handlers.URLParamDrawingID+"}", cfg.Drawings.Put)
		api.Delete("/drawings/{"+handlers.URLParamDrawingID+"}", cfg.Drawings.Delete)
		api.Route("/paper", func(paperRoutes chi.Router) {
			paperRoutes.Get("/account", cfg.Paper.Account)
			paperRoutes.Get("/history", cfg.Paper.History)
			paperRoutes.Get("/stream", cfg.Paper.Stream)
			paperRoutes.Post("/orders", cfg.Paper.PlaceOrder)
			paperRoutes.Delete("/orders/{"+handlers.URLParamPaperOrderID+"}", cfg.Paper.CancelOrder)
			paperRoutes.Post("/positions/{"+handlers.URLParamPaperSymbol+"}/close", cfg.Paper.ClosePosition)
			paperRoutes.Put("/positions/{"+handlers.URLParamPaperSymbol+"}/brackets", cfg.Paper.SetBrackets)
			paperRoutes.Post("/reset", cfg.Paper.Reset)
		})
		api.Route("/scripts", func(scriptRoutes chi.Router) {
			scriptRoutes.Get("/", cfg.Scripts.List)
			scriptRoutes.Post("/", cfg.Scripts.Create)
			scriptRoutes.Put("/{"+handlers.URLParamScriptID+"}", cfg.Scripts.Update)
			scriptRoutes.Delete("/{"+handlers.URLParamScriptID+"}", cfg.Scripts.Delete)
		})
		api.Route("/push", func(pushRoutes chi.Router) {
			pushRoutes.Get("/", cfg.Push.Get)
			pushRoutes.Post("/subscriptions", cfg.Push.Subscribe)
			pushRoutes.Patch("/subscriptions/{"+handlers.URLParamPushSubscriptionID+"}", cfg.Push.Update)
			pushRoutes.Delete("/subscriptions/{"+handlers.URLParamPushSubscriptionID+"}", cfg.Push.Delete)
			pushRoutes.Post("/test", cfg.Push.Test)
		})
		api.Get("/portfolio/lots", cfg.Portfolio.Lots)
		api.Get("/settings/chart", cfg.Settings.GetChart)
		api.Put("/settings/chart", cfg.Settings.PutChart)
		api.Route("/watchlists", func(watchlistRoutes chi.Router) {
			watchlistRoutes.Get("/", cfg.Watchlists.List)
			watchlistRoutes.Post("/", cfg.Watchlists.Create)
			watchlistRoutes.Patch("/{"+handlers.URLParamWatchlistID+"}", cfg.Watchlists.Update)
			watchlistRoutes.Delete("/{"+handlers.URLParamWatchlistID+"}", cfg.Watchlists.Delete)
		})
		api.Route("/alerts", func(alertRoutes chi.Router) {
			alertRoutes.Get("/", cfg.Alerts.List)
			alertRoutes.Post("/", cfg.Alerts.Create)
			alertRoutes.Get("/events", cfg.Alerts.Events)
			alertRoutes.Delete("/events", cfg.Alerts.ClearEvents)
			alertRoutes.Post("/events/seen", cfg.Alerts.MarkSeen)
			alertRoutes.Get("/stream", cfg.Alerts.Stream)
			alertRoutes.Patch("/{"+handlers.URLParamAlertID+"}", cfg.Alerts.Update)
			alertRoutes.Delete("/{"+handlers.URLParamAlertID+"}", cfg.Alerts.Delete)
		})
		api.Route("/admin", func(admin chi.Router) {
			admin.Use(security.RequireAdmin(cfg.Logger))
			admin.Get("/users", cfg.Users.List)
			admin.Post("/users", cfg.Users.Create)
			admin.Patch("/users/{"+handlers.URLParamUserID+"}", cfg.Users.Update)
			admin.Post("/users/{"+handlers.URLParamUserID+"}/password", cfg.Users.ResetPassword)
			admin.Delete("/users/{"+handlers.URLParamUserID+"}/passkeys", cfg.Users.ResetPasskeys)
			admin.Delete("/users/{"+handlers.URLParamUserID+"}", cfg.Users.Delete)
		})
	})
	return router
}

func notFound(w http.ResponseWriter, r *http.Request) {
	apierror.Write(w, r, http.StatusNotFound, apierror.CodeNotFound, "The requested route does not exist.")
}

func methodNotAllowed(w http.ResponseWriter, r *http.Request) {
	apierror.Write(w, r, http.StatusMethodNotAllowed, apierror.CodeMethodNotAllowed,
		"The route does not support this HTTP method.")
}
