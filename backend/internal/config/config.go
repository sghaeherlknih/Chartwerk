// Package config loads and validates the backend configuration from environment variables.
//
// Every value comes from the process environment (security.md: no secrets in source). Load never
// puts a variable's value into an error, so a mistyped secret cannot leak into the logs.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"backend/internal/push"
	"backend/internal/security"
)

// Names of the environment variables the backend reads.
const (
	EnvPort       = "PORT"
	EnvLogLevel   = "LOG_LEVEL"
	EnvDBHost     = "DB_HOST"
	EnvDBPort     = "DB_PORT"
	EnvDBName     = "DB_NAME"
	EnvDBUser     = "DB_USER"
	EnvDBPassword = "DB_PASSWORD"
	EnvDBSSLMode  = "DB_SSLMODE"

	EnvSetupCode      = "SETUP_CODE"
	EnvClientIPHeader = "CLIENT_IP_HEADER"

	EnvPushPrivateKey = "PUSH_VAPID_PRIVATE_KEY"
	EnvPushSubject    = "PUSH_SUBJECT"

	EnvAlpacaKeyID     = "ALPACA_KEY_ID"
	EnvAlpacaSecretKey = "ALPACA_SECRET_KEY"
	EnvAlpacaExtraKeys = "ALPACA_EXTRA_KEYS"

	EnvOrderBookSymbols  = "ORDERBOOK_SYMBOLS"
	EnvFuturesSymbols    = "FUTURES_SYMBOLS"
	EnvDerivativesAssets = "DERIVATIVES_ASSETS"

	EnvBTCTrackerURL   = "BTCTRACKER_URL"
	EnvBTCTrackerToken = "BTCTRACKER_TOKEN"
	EnvBTCTrackerUser  = "BTCTRACKER_USER"

	EnvPasskeyRPID    = "WEBAUTHN_RP_ID"
	EnvPasskeyOrigins = "WEBAUTHN_RP_ORIGINS"
	EnvPasskeyName    = "WEBAUTHN_RP_NAME"
)

// SSL modes accepted for the database connection. Modes that encrypt without verifying the
// server certificate ("require", "prefer", "allow") are rejected: security.md forbids disabling
// certificate verification. "disable" is meant for the stack's internal Docker network only.
const (
	SSLModeDisable    = "disable"
	SSLModeVerifyFull = "verify-full"
)

// Defaults and limits for values that are not secrets.
const (
	DefaultPort      = 3100
	DefaultDBPort    = 5432
	DefaultLogLevel  = "info"
	DefaultDBSSLMode = SSLModeVerifyFull

	minPort = 1
	maxPort = 65535

	defaultReadHeaderTimeout = 5 * time.Second
	defaultReadTimeout       = 15 * time.Second
	defaultWriteTimeout      = 30 * time.Second
	defaultIdleTimeout       = 60 * time.Second
	defaultShutdownTimeout   = 15 * time.Second
	defaultMaxBodyBytes      = 1 << 20 // 1 MiB caps every request body

	defaultDBMaxConns         = 10
	defaultDBConnectTimeout   = 5 * time.Second
	defaultDBStatementTimeout = 5 * time.Second
	defaultDBMigrationTimeout = 5 * time.Minute

	// Market data provider (Binance public market data). The hosts are fixed in code on purpose:
	// the backend calls no other external service, and changing the provider needs a review.
	defaultMarketRESTURL       = "https://data-api.binance.vision"
	defaultMarketStreamURL     = "wss://data-stream.binance.vision/stream"
	defaultMarketRequestTimout = 10 * time.Second
	// Open interest of perpetual futures for the liquidation heatmap (public, no key).
	defaultMarketFuturesURL = "https://fapi.binance.com"
	// Forced liquidations of the perpetuals in FUTURES_SYMBOLS for the liquidation markers, and the
	// live bars of the commodity contracts (public market stream, no key).
	defaultMarketFuturesStreamURL = "wss://fstream.binance.com/market/stream"
	// Open interest and funding of the perpetuals of DERIVATIVES_ASSETS on further venues, for the
	// derivatives indicators that sum all venues (public market data, no key).
	defaultMarketBybitURL       = "https://api.bybit.com"
	defaultMarketOKXURL         = "https://www.okx.com"
	defaultMarketHyperliquidURL = "https://api.hyperliquid.xyz"
	defaultMarketDeribitURL     = "https://www.deribit.com"
	// Spot prices in US dollars for the Coinbase premium indicator (public market data, no key);
	// asked only while someone has the indicator on a chart.
	defaultMarketCoinbaseURL = "https://api.exchange.coinbase.com"

	// Pairs whose order books are recorded for the order book heatmap when ORDERBOOK_SYMBOLS is
	// empty; "off" records none. Each pair costs 250 of the provider's 6000 request weight a
	// minute, so at most maxOrderBookSymbols are allowed.
	DefaultOrderBookSymbols = "BTCUSDT,ETHUSDT"
	maxOrderBookSymbols     = 5
	// Perpetual contracts whose open interest and liquidations are recorded for the liquidation
	// heatmap and markers when FUTURES_SYMBOLS is empty; "off" records none. Each contract costs
	// one request an hour and one stream of the liquidation connection.
	DefaultFuturesSymbols = "BTCUSDT,ETHUSDT"
	maxFuturesSymbols     = 20
	// Base assets whose perpetuals are recorded on all venues when DERIVATIVES_ASSETS is empty;
	// "off" records none. Each asset costs about a dozen requests every five minutes.
	DefaultDerivativesAssets = "BTC,ETH"
	maxDerivativesAssets     = 5
	// symbolListOff in place of a list of symbols turns that recording off.
	symbolListOff = "off"

	// US stock data (Alpaca Market Data API, free IEX feed). Used only when its keys are set;
	// the hosts are fixed for the same reason as above.
	defaultStocksRESTURL   = "https://data.alpaca.markets"
	defaultStocksStreamURL = "wss://stream.data.alpaca.markets/v2/iex"
	// The list of US stocks comes from the trading API (read only, no orders): paper trading keys
	// work on the first host, live trading keys on the second.
	defaultStocksPaperTradingURL = "https://paper-api.alpaca.markets"
	defaultStocksLiveTradingURL  = "https://api.alpaca.markets"
	minAlpacaKeyLength           = 8
	maxAlpacaKeyLength           = 128
	// The keys of several accounts share the load (ALPACA_EXTRA_KEYS); each adds 200 requests a
	// minute and 30 live symbols on the free plan.
	maxAlpacaKeys = 20

	// A setup code protects the creation of the first administrator; short codes are guessable.
	minSetupCodeLength = 16
	maxSetupCodeBytes  = 256

	// Passkeys are bound to the address the browser shows. The defaults fit a local run on
	// http://localhost:3000; Compose sets the real address (README, "Passkeys").
	DefaultPasskeyRPID    = "localhost"
	DefaultPasskeyOrigins = "http://localhost:3000"
	DefaultPasskeyName    = "Chartwerk"
	maxHostnameLength     = 253
	maxPasskeyOrigins     = 5
	maxPasskeyNameLength  = 64
	localHostname         = "localhost"

	// The bridge to BTCTracker (README, "Brücke zu BTCTracker"). The token is BTCTracker's
	// BRIDGE_TOKEN; its length bounds match the ones BTCTracker accepts.
	minBTCTrackerTokenLength = 32
	maxBTCTrackerTokenLength = 256
	defaultPortfolioTimeout  = 5 * time.Second
)

// identifierPattern restricts host, database and user names to characters that cannot break out
// of the key/value connection string (prevents connection-string injection).
var identifierPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,63}$`)

// cryptoPairPattern accepts crypto pairs such as BTCUSDT.
var cryptoPairPattern = regexp.MustCompile(`^[A-Z0-9]{2,20}$`)

// headerNamePattern accepts plain HTTP header names such as "X-Real-Ip".
var headerNamePattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// LookupFunc returns the value of an environment variable, or "" when it is unset.
type LookupFunc func(name string) string

// Config is the complete, validated backend configuration.
type Config struct {
	LogLevel slog.Level
	HTTP     HTTPConfig
	Database DatabaseConfig
	Auth     AuthConfig
	Market   MarketConfig
	Push     PushConfig
	// Portfolio is the bridge to BTCTracker; off while its URL is empty.
	Portfolio PortfolioConfig
}

// PortfolioConfig connects to BTCTracker on the same server, which hands out the bitcoin
// purchases one Chartwerk account may see in its BTC charts. Off while URL is empty.
// Data classification: Token is Confidential and must never be logged or returned.
type PortfolioConfig struct {
	// URL is the root of BTCTracker's bridge, e.g. http://btctracker-backend:3200.
	URL   string
	Token string
	// Username is the Chartwerk account that sees the purchases; every other account gets 404.
	Username       string
	RequestTimeout time.Duration
}

// Enabled reports whether the bridge to BTCTracker is configured.
func (c PortfolioConfig) Enabled() bool {
	return c.URL != ""
}

// PushConfig holds the Web Push settings. Push is off while PrivateKey is empty.
// Data classification: PrivateKey is Confidential and must never be logged or returned.
type PushConfig struct {
	// PrivateKey is the VAPID private key (32 bytes, base64url), generated with
	// "api generate-push-key".
	PrivateKey string
	// Subject is the operator contact the push services may use: "mailto:" or an https URL.
	Subject string
}

// Enabled reports whether push notifications are configured.
func (c PushConfig) Enabled() bool {
	return c.PrivateKey != ""
}

// MarketConfig holds the market data provider endpoints.
type MarketConfig struct {
	RESTURL    string
	StreamURL  string
	FuturesURL string
	// LiquidationStreamURL is the futures market stream endpoint the liquidations come from.
	LiquidationStreamURL string
	// CommodityStreamURL is the futures market stream endpoint of the commodity contracts' live
	// bars; their bars and statistics come from FuturesURL.
	CommodityStreamURL string
	RequestTimeout     time.Duration
	// OrderBookSymbols are the crypto pairs whose order books are recorded; empty records none.
	OrderBookSymbols []string
	// FuturesSymbols are the perpetual contracts whose open interest and liquidations are
	// recorded; empty records none.
	FuturesSymbols []string
	// The further venues of the derivatives indicators; Binance's is FuturesURL.
	BybitURL, OKXURL, HyperliquidURL, DeribitURL string
	// DerivativesAssets are the base assets whose perpetuals are recorded on all venues; empty
	// records none.
	DerivativesAssets []string
	// CoinbaseURL is Coinbase's market data API, for the Coinbase premium.
	CoinbaseURL string
	Stocks      StocksConfig
}

// StocksConfig holds the US stock data provider settings. Stocks are off while Keys is empty.
type StocksConfig struct {
	RESTURL   string
	StreamURL string
	// TradingURLs serve the asset list, tried in order.
	TradingURLs []string
	// Keys are the provider keys in configuration order: ALPACA_KEY_ID first, then the entries of
	// ALPACA_EXTRA_KEYS. The backend spreads requests and live symbols over all of them.
	Keys []AlpacaKey
}

// AlpacaKey is one key pair of the stock provider.
// Data classification: KeyID and SecretKey are Confidential and must never be logged or returned.
type AlpacaKey struct {
	KeyID     string
	SecretKey string
}

// Enabled reports whether stock data is configured.
func (c StocksConfig) Enabled() bool {
	return len(c.Keys) > 0
}

// AuthConfig holds the sign-in settings.
// Data classification: SetupCode is Confidential and must never be logged or returned.
type AuthConfig struct {
	// SetupCode allows creating the first administrator while no account exists. Empty disables setup.
	SetupCode string
	// ClientIPHeader names the header the trusted reverse proxy sets to the client address.
	// Empty means requests arrive without a proxy and the TCP peer address is used.
	ClientIPHeader string
	// Passkeys binds the second sign-in step to the public address of the app.
	Passkeys PasskeyConfig
}

// PasskeyConfig binds passkeys (WebAuthn) to the address of the app. A passkey works only on the
// hostname it was created for, so changing RelyingPartyID later makes every passkey unusable.
type PasskeyConfig struct {
	// RelyingPartyID is the public hostname without scheme or port, e.g. chartwerk.example.org.
	RelyingPartyID string
	// Origins are the full addresses a browser may use, e.g. https://chartwerk.example.org.
	Origins []string
	// DisplayName is the name the device shows in its passkey prompt.
	DisplayName string
}

// HTTPConfig holds the listener port and the limits that bound every request.
type HTTPConfig struct {
	Port              int
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration
	MaxBodyBytes      int64
}

// DatabaseConfig holds the PostgreSQL connection settings.
// Data classification: Password is Confidential and must never be logged or returned.
type DatabaseConfig struct {
	Host             string
	Port             int
	Name             string
	User             string
	Password         string
	SSLMode          string
	MaxConns         int32
	ConnectTimeout   time.Duration
	StatementTimeout time.Duration
	MigrationTimeout time.Duration
}

// Load reads the configuration through lookup and validates it.
// It returns an error naming every invalid or missing variable (never their values).
func Load(lookup LookupFunc) (Config, error) {
	reader := &envReader{lookup: lookup}
	cfg := Config{
		LogLevel:  reader.logLevel(),
		HTTP:      reader.httpConfig(),
		Database:  reader.databaseConfig(),
		Auth:      reader.authConfig(),
		Push:      reader.pushConfig(),
		Portfolio: reader.portfolioConfig(),
		Market: MarketConfig{
			RESTURL:              defaultMarketRESTURL,
			StreamURL:            defaultMarketStreamURL,
			FuturesURL:           defaultMarketFuturesURL,
			LiquidationStreamURL: defaultMarketFuturesStreamURL,
			CommodityStreamURL:   defaultMarketFuturesStreamURL,
			RequestTimeout:       defaultMarketRequestTimout,
			OrderBookSymbols:     reader.symbolList(EnvOrderBookSymbols, DefaultOrderBookSymbols, maxOrderBookSymbols, "BTCUSDT"),
			FuturesSymbols:       reader.symbolList(EnvFuturesSymbols, DefaultFuturesSymbols, maxFuturesSymbols, "BTCUSDT"),
			BybitURL:             defaultMarketBybitURL,
			OKXURL:               defaultMarketOKXURL,
			HyperliquidURL:       defaultMarketHyperliquidURL,
			DeribitURL:           defaultMarketDeribitURL,
			CoinbaseURL:          defaultMarketCoinbaseURL,
			DerivativesAssets:    reader.symbolList(EnvDerivativesAssets, DefaultDerivativesAssets, maxDerivativesAssets, "BTC"),
			Stocks:               reader.stocksConfig(),
		},
	}
	if err := errors.Join(reader.problems...); err != nil {
		return Config{}, fmt.Errorf("invalid configuration: %w", err)
	}
	return cfg, nil
}

// envReader reads variables and collects every problem instead of stopping at the first one.
type envReader struct {
	lookup   LookupFunc
	problems []error
}

func (r *envReader) fail(name, reason string) {
	r.problems = append(r.problems, fmt.Errorf("%s %s", name, reason))
}

func (r *envReader) optional(name, fallback string) string {
	value := strings.TrimSpace(r.lookup(name))
	if value == "" {
		return fallback
	}
	return value
}

func (r *envReader) required(name string) string {
	value := r.lookup(name)
	if value == "" {
		r.fail(name, "is required")
	}
	return value
}

func (r *envReader) identifier(name string) string {
	value := r.required(name)
	if value != "" && !identifierPattern.MatchString(value) {
		r.fail(name, "may only contain letters, digits, '_', '.', '-' (max 63 characters)")
	}
	return value
}

func (r *envReader) port(name string, fallback int) int {
	raw := r.optional(name, strconv.Itoa(fallback))
	value, err := strconv.Atoi(raw)
	if err != nil || value < minPort || value > maxPort {
		r.fail(name, fmt.Sprintf("must be a port number between %d and %d", minPort, maxPort))
		return fallback
	}
	return value
}

func (r *envReader) logLevel() slog.Level {
	var level slog.Level
	raw := r.optional(EnvLogLevel, DefaultLogLevel)
	if err := level.UnmarshalText([]byte(raw)); err != nil {
		r.fail(EnvLogLevel, "must be one of debug, info, warn, error")
		return slog.LevelInfo
	}
	return level
}

func (r *envReader) sslMode() string {
	mode := r.optional(EnvDBSSLMode, DefaultDBSSLMode)
	if mode != SSLModeDisable && mode != SSLModeVerifyFull {
		r.fail(EnvDBSSLMode, fmt.Sprintf("must be %q or %q", SSLModeDisable, SSLModeVerifyFull))
	}
	return mode
}

func (r *envReader) httpConfig() HTTPConfig {
	return HTTPConfig{
		Port:              r.port(EnvPort, DefaultPort),
		ReadHeaderTimeout: defaultReadHeaderTimeout,
		ReadTimeout:       defaultReadTimeout,
		WriteTimeout:      defaultWriteTimeout,
		IdleTimeout:       defaultIdleTimeout,
		ShutdownTimeout:   defaultShutdownTimeout,
		MaxBodyBytes:      defaultMaxBodyBytes,
	}
}

func (r *envReader) databaseConfig() DatabaseConfig {
	return DatabaseConfig{
		Host:             r.identifier(EnvDBHost),
		Port:             r.port(EnvDBPort, DefaultDBPort),
		Name:             r.identifier(EnvDBName),
		User:             r.identifier(EnvDBUser),
		Password:         r.required(EnvDBPassword),
		SSLMode:          r.sslMode(),
		MaxConns:         defaultDBMaxConns,
		ConnectTimeout:   defaultDBConnectTimeout,
		StatementTimeout: defaultDBStatementTimeout,
		MigrationTimeout: defaultDBMigrationTimeout,
	}
}

func (r *envReader) authConfig() AuthConfig {
	return AuthConfig{
		SetupCode:      r.setupCode(),
		ClientIPHeader: r.clientIPHeader(),
		Passkeys:       r.passkeyConfig(),
	}
}

// passkeyConfig reads the passkey address. Origins must be https on the hostname or one of its
// subdomains; plain http is accepted for localhost only, because passkeys need a secure context
// and an http origin on a real host would be a misconfiguration worth stopping on.
func (r *envReader) passkeyConfig() PasskeyConfig {
	cfg := PasskeyConfig{
		RelyingPartyID: strings.ToLower(r.optional(EnvPasskeyRPID, DefaultPasskeyRPID)),
		DisplayName:    r.optional(EnvPasskeyName, DefaultPasskeyName),
	}
	for _, origin := range strings.Split(r.optional(EnvPasskeyOrigins, DefaultPasskeyOrigins), ",") {
		if trimmed := strings.TrimSpace(origin); trimmed != "" {
			cfg.Origins = append(cfg.Origins, trimmed)
		}
	}
	if !isHostname(cfg.RelyingPartyID) {
		r.fail(EnvPasskeyRPID, "must be the hostname the browser shows, without scheme, port or path (no IP address)")
	}
	if len(cfg.Origins) == 0 || len(cfg.Origins) > maxPasskeyOrigins {
		r.fail(EnvPasskeyOrigins, fmt.Sprintf("must list 1 to %d addresses such as https://host", maxPasskeyOrigins))
	}
	for _, origin := range cfg.Origins {
		if !isOriginOf(origin, cfg.RelyingPartyID) {
			r.fail(EnvPasskeyOrigins, "must contain only https addresses on "+EnvPasskeyRPID+" or its subdomains (http only for localhost)")
			break
		}
	}
	if len([]rune(cfg.DisplayName)) > maxPasskeyNameLength {
		r.fail(EnvPasskeyName, fmt.Sprintf("must be at most %d characters", maxPasskeyNameLength))
	}
	return cfg
}

// isHostname accepts a DNS hostname (letters, digits, '-', dots) and rejects IP addresses, which
// browsers do not allow as a passkey relying party.
func isHostname(host string) bool {
	if host == "" || len(host) > maxHostnameLength || net.ParseIP(host) != nil {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

// isOriginOf reports whether origin is exactly scheme://host[:port] for hostname or one of its
// subdomains, with https (or http on localhost).
func isOriginOf(origin, hostname string) bool {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host != hostname && !strings.HasSuffix(host, "."+hostname) {
		return false
	}
	if port := parsed.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < minPort || number > maxPort {
			return false
		}
	}
	switch parsed.Scheme {
	case "https":
		return true
	case "http":
		return host == localHostname
	default:
		return false
	}
}

func (r *envReader) setupCode() string {
	code := r.lookup(EnvSetupCode)
	if code == "" {
		return ""
	}
	if len([]rune(code)) < minSetupCodeLength || len(code) > maxSetupCodeBytes {
		r.fail(EnvSetupCode, fmt.Sprintf("must be between %d characters and %d bytes long", minSetupCodeLength, maxSetupCodeBytes))
	}
	return code
}

func (r *envReader) clientIPHeader() string {
	header := strings.TrimSpace(r.lookup(EnvClientIPHeader))
	if header != "" && !headerNamePattern.MatchString(header) {
		r.fail(EnvClientIPHeader, "must be a plain HTTP header name such as X-Real-Ip")
	}
	return header
}

// symbolList reads a list of crypto symbols such as BTCUSDT (or base assets such as BTC, as
// example names them), separated by commas or spaces: at most `most` of them, empty for the
// fallback list, or "off" for none.
func (r *envReader) symbolList(name, fallback string, most int, example string) []string {
	raw := strings.TrimSpace(r.lookup(name))
	if strings.EqualFold(raw, symbolListOff) {
		return nil
	}
	if raw == "" {
		raw = fallback
	}
	var symbols []string
	for _, entry := range strings.FieldsFunc(raw, func(c rune) bool { return c == ',' || c == ' ' || c == '\n' }) {
		symbol := strings.ToUpper(entry)
		if !cryptoPairPattern.MatchString(symbol) {
			r.fail(name, fmt.Sprintf("entry %d must be a symbol such as %s", len(symbols)+1, example))
			return nil
		}
		if !slices.Contains(symbols, symbol) {
			symbols = append(symbols, symbol)
		}
	}
	if len(symbols) > most {
		r.fail(name, fmt.Sprintf("may list at most %d symbols", most))
		return nil
	}
	return symbols
}

// stocksConfig reads the stock provider keys: ALPACA_KEY_ID with ALPACA_SECRET_KEY (both or
// neither) and the pairs of ALPACA_EXTRA_KEYS. Values are checked for shape only and never appear
// in an error.
func (r *envReader) stocksConfig() StocksConfig {
	var keys []AlpacaKey
	keyID := strings.TrimSpace(r.lookup(EnvAlpacaKeyID))
	secret := strings.TrimSpace(r.lookup(EnvAlpacaSecretKey))
	if keyID != "" || secret != "" {
		valid := true
		for _, entry := range []struct{ name, value string }{{EnvAlpacaKeyID, keyID}, {EnvAlpacaSecretKey, secret}} {
			if entry.value == "" {
				r.fail(entry.name, "is required when "+EnvAlpacaKeyID+" or "+EnvAlpacaSecretKey+" is set")
				valid = false
				continue
			}
			if !validAlpacaKey(entry.value) {
				r.fail(entry.name, fmt.Sprintf("must be %d to %d letters, digits or '-', '_', '/', '+', '='", minAlpacaKeyLength, maxAlpacaKeyLength))
				valid = false
			}
		}
		if valid {
			keys = append(keys, AlpacaKey{KeyID: keyID, SecretKey: secret})
		}
	}
	keys = r.extraAlpacaKeys(keys)
	if len(keys) == 0 {
		return StocksConfig{}
	}
	return StocksConfig{
		RESTURL: defaultStocksRESTURL, StreamURL: defaultStocksStreamURL,
		TradingURLs: []string{defaultStocksPaperTradingURL, defaultStocksLiveTradingURL}, Keys: keys,
	}
}

// extraAlpacaKeys appends the pairs of ALPACA_EXTRA_KEYS to keys: "KEY_ID:SECRET" entries
// separated by commas, spaces or line breaks (neither ':' nor ',' occurs in a key). Errors name an
// entry by its position only.
func (r *envReader) extraAlpacaKeys(keys []AlpacaKey) []AlpacaKey {
	entries := strings.FieldsFunc(r.lookup(EnvAlpacaExtraKeys), func(c rune) bool {
		return c == ',' || c == ' ' || c == '\t' || c == '\n' || c == '\r'
	})
	seen := make(map[string]bool, len(keys)+len(entries))
	for _, key := range keys {
		seen[key.KeyID] = true
	}
	for i, entry := range entries {
		keyID, secret, ok := strings.Cut(entry, ":")
		switch {
		case !ok || !validAlpacaKey(keyID) || !validAlpacaKey(secret):
			r.fail(EnvAlpacaExtraKeys, fmt.Sprintf("entry %d must be KEY_ID:SECRET, each %d to %d letters, digits or '-', '_', '/', '+', '='",
				i+1, minAlpacaKeyLength, maxAlpacaKeyLength))
		case seen[keyID]:
			r.fail(EnvAlpacaExtraKeys, fmt.Sprintf("entry %d repeats a key ID that is already configured", i+1))
		default:
			seen[keyID] = true
			keys = append(keys, AlpacaKey{KeyID: keyID, SecretKey: secret})
		}
	}
	if len(keys) > maxAlpacaKeys {
		r.fail(EnvAlpacaExtraKeys, fmt.Sprintf("holds too many keys: at most %d in total", maxAlpacaKeys))
		keys = keys[:maxAlpacaKeys]
	}
	return keys
}

// validAlpacaKey accepts the characters of API keys, so a pasted line break or quote is caught.
func validAlpacaKey(value string) bool {
	if len(value) < minAlpacaKeyLength || len(value) > maxAlpacaKeyLength {
		return false
	}
	for _, r := range value {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("-_/+=", r)) {
			return false
		}
	}
	return true
}

// portfolioConfig reads the bridge to BTCTracker: URL, token and user all three or none. Values
// are checked for shape only and never appear in an error.
func (r *envReader) portfolioConfig() PortfolioConfig {
	cfg := PortfolioConfig{
		URL:            strings.TrimRight(strings.TrimSpace(r.lookup(EnvBTCTrackerURL)), "/"),
		Token:          strings.TrimSpace(r.lookup(EnvBTCTrackerToken)),
		Username:       security.NormalizeUsername(r.lookup(EnvBTCTrackerUser)),
		RequestTimeout: defaultPortfolioTimeout,
	}
	if cfg.URL == "" && cfg.Token == "" && cfg.Username == "" {
		return PortfolioConfig{}
	}
	valid := true
	for _, entry := range []struct{ name, value string }{{EnvBTCTrackerURL, cfg.URL}, {EnvBTCTrackerToken, cfg.Token}, {EnvBTCTrackerUser, cfg.Username}} {
		if entry.value == "" {
			r.fail(entry.name, "is required when "+EnvBTCTrackerURL+", "+EnvBTCTrackerToken+" or "+EnvBTCTrackerUser+" is set")
			valid = false
		}
	}
	if cfg.URL != "" && !isBridgeURL(cfg.URL) {
		r.fail(EnvBTCTrackerURL, "must be the address of BTCTracker's bridge such as http://btctracker-backend:3200 (plain http only for Docker service names, localhost and private addresses)")
		valid = false
	}
	if cfg.Token != "" && !validBridgeToken(cfg.Token) {
		r.fail(EnvBTCTrackerToken, fmt.Sprintf("must be %d to %d letters, digits or '-', '_', '.', '~', '+', '/', '='", minBTCTrackerTokenLength, maxBTCTrackerTokenLength))
		valid = false
	}
	if cfg.Username != "" && len(security.ValidateUsername(cfg.Username)) > 0 {
		r.fail(EnvBTCTrackerUser, "must be the username of a Chartwerk account")
		valid = false
	}
	if !valid {
		return PortfolioConfig{}
	}
	return cfg
}

// isBridgeURL accepts scheme://host[:port] without path, query or credentials. Plain http is
// accepted only where the token cannot leave the server: a Docker service name (no dot),
// localhost, or a loopback or private address.
func isBridgeURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	ip := net.ParseIP(host)
	if ip == nil && !isHostname(host) {
		return false
	}
	if port := parsed.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < minPort || number > maxPort {
			return false
		}
	}
	switch parsed.Scheme {
	case "https":
		return true
	case "http":
		if ip != nil {
			return ip.IsLoopback() || ip.IsPrivate()
		}
		return host == localHostname || !strings.Contains(host, ".")
	default:
		return false
	}
}

// validBridgeToken accepts a long random string as hex or base64 tools print it.
func validBridgeToken(value string) bool {
	if len(value) < minBTCTrackerTokenLength || len(value) > maxBTCTrackerTokenLength {
		return false
	}
	for _, r := range value {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("-_.~+/=", r)) {
			return false
		}
	}
	return true
}

func (r *envReader) pushConfig() PushConfig {
	cfg := PushConfig{PrivateKey: strings.TrimSpace(r.lookup(EnvPushPrivateKey)), Subject: strings.TrimSpace(r.lookup(EnvPushSubject))}
	if cfg.PrivateKey == "" {
		return PushConfig{}
	}
	if _, err := push.ParseKeys(cfg.PrivateKey); err != nil {
		r.fail(EnvPushPrivateKey, "must be a key created with \"api generate-push-key\"")
	}
	if !push.ValidSubject(cfg.Subject) {
		r.fail(EnvPushSubject, "is required with "+EnvPushPrivateKey+" and must be a mailto: address or an https URL")
	}
	return cfg
}
