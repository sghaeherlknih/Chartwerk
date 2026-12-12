package config_test

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/config"
	"backend/internal/push"
)

// syntheticPassword is an obviously fake value used to prove that Load never echoes secrets.
const syntheticPassword = "synthetic-test-value-not-a-real-secret"

// validEnvironment returns the smallest environment that Load accepts.
func validEnvironment() map[string]string {
	return map[string]string{
		config.EnvDBHost:     "database.internal",
		config.EnvDBName:     "appdb",
		config.EnvDBUser:     "appuser",
		config.EnvDBPassword: syntheticPassword,
	}
}

func lookupIn(environment map[string]string) config.LookupFunc {
	return func(name string) string { return environment[name] }
}

func TestLoadAppliesDefaults(t *testing.T) {
	cfg, err := config.Load(lookupIn(validEnvironment()))

	require.NoError(t, err)
	assert.Equal(t, config.DefaultPort, cfg.HTTP.Port)
	assert.Equal(t, config.DefaultDBPort, cfg.Database.Port)
	assert.Equal(t, config.SSLModeVerifyFull, cfg.Database.SSLMode, "TLS with verification is the default")
	assert.Equal(t, slog.LevelInfo, cfg.LogLevel)
	assert.Equal(t, "database.internal", cfg.Database.Host)
	assert.Equal(t, syntheticPassword, cfg.Database.Password)
}

func TestLoadBoundsEveryRequest(t *testing.T) {
	cfg, err := config.Load(lookupIn(validEnvironment()))

	require.NoError(t, err)
	assert.Positive(t, cfg.HTTP.ReadHeaderTimeout)
	assert.Positive(t, cfg.HTTP.ReadTimeout)
	assert.Positive(t, cfg.HTTP.WriteTimeout)
	assert.Positive(t, cfg.HTTP.IdleTimeout)
	assert.Positive(t, cfg.HTTP.MaxBodyBytes)
	assert.Positive(t, cfg.Database.StatementTimeout)
	assert.Positive(t, cfg.Database.ConnectTimeout)
	assert.Positive(t, cfg.Database.MaxConns)
}

func TestLoadReadsOverrides(t *testing.T) {
	environment := validEnvironment()
	environment[config.EnvPort] = "8080"
	environment[config.EnvDBPort] = "55432"
	environment[config.EnvDBSSLMode] = config.SSLModeDisable
	environment[config.EnvLogLevel] = "debug"

	cfg, err := config.Load(lookupIn(environment))

	require.NoError(t, err)
	assert.Equal(t, 8080, cfg.HTTP.Port)
	assert.Equal(t, 55432, cfg.Database.Port)
	assert.Equal(t, config.SSLModeDisable, cfg.Database.SSLMode)
	assert.Equal(t, slog.LevelDebug, cfg.LogLevel)
}

func TestLoadReportsEveryMissingVariable(t *testing.T) {
	_, err := config.Load(lookupIn(map[string]string{}))

	require.Error(t, err)
	for _, name := range []string{config.EnvDBHost, config.EnvDBName, config.EnvDBUser, config.EnvDBPassword} {
		assert.ErrorContains(t, err, name)
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	cases := map[string]struct {
		variable string
		value    string
	}{
		"port is not a number":           {config.EnvPort, "http"},
		"port is out of range":           {config.EnvPort, "70000"},
		"database port is zero":          {config.EnvDBPort, "0"},
		"log level is unknown":           {config.EnvLogLevel, "chatty"},
		"ssl mode skips verification":    {config.EnvDBSSLMode, "require"},
		"host injects a connection key":  {config.EnvDBHost, "db sslmode=disable"},
		"user contains a quote":          {config.EnvDBUser, "app'user"},
		"database name is far too long":  {config.EnvDBName, string(make([]byte, 200))},
		"database name contains a slash": {config.EnvDBName, "app/db"},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			environment := validEnvironment()
			environment[testCase.variable] = testCase.value

			_, err := config.Load(lookupIn(environment))

			require.Error(t, err)
			assert.ErrorContains(t, err, testCase.variable)
		})
	}
}

func TestLoadReadsAuthSettings(t *testing.T) {
	environment := validEnvironment()
	environment[config.EnvSetupCode] = "synthetic-setup-code-for-tests"
	environment[config.EnvClientIPHeader] = "X-Real-Ip"

	cfg, err := config.Load(lookupIn(environment))

	require.NoError(t, err)
	assert.Equal(t, "synthetic-setup-code-for-tests", cfg.Auth.SetupCode)
	assert.Equal(t, "X-Real-Ip", cfg.Auth.ClientIPHeader)
}

func TestLoadLeavesSetupDisabledByDefault(t *testing.T) {
	cfg, err := config.Load(lookupIn(validEnvironment()))

	require.NoError(t, err)
	assert.Empty(t, cfg.Auth.SetupCode, "setup must be off unless a code is configured")
	assert.Empty(t, cfg.Auth.ClientIPHeader)
}

func TestLoadRejectsWeakSetupCodesAndOddHeaders(t *testing.T) {
	cases := map[string]struct {
		variable string
		value    string
	}{
		"setup code too short":      {config.EnvSetupCode, "short-code"},
		"setup code far too long":   {config.EnvSetupCode, string(make([]byte, 300))},
		"header with a colon":       {config.EnvClientIPHeader, "X-Real-Ip: 1.2.3.4"},
		"header with a line break":  {config.EnvClientIPHeader, "X-Real\nIp"},
		"header with an underscore": {config.EnvClientIPHeader, "X_Real_Ip"},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			environment := validEnvironment()
			environment[testCase.variable] = testCase.value

			_, err := config.Load(lookupIn(environment))

			require.Error(t, err)
			assert.ErrorContains(t, err, testCase.variable)
			assert.NotContains(t, err.Error(), "short-code", "the code itself must not be echoed")
		})
	}
}

func TestLoadUsesTheFixedMarketDataProvider(t *testing.T) {
	cfg, err := config.Load(lookupIn(validEnvironment()))

	require.NoError(t, err)
	assert.Equal(t, "https://data-api.binance.vision", cfg.Market.RESTURL, "market data only over TLS")
	assert.Equal(t, "wss://data-stream.binance.vision/stream", cfg.Market.StreamURL)
	assert.Equal(t, "https://fapi.binance.com", cfg.Market.FuturesURL)
	assert.Equal(t, "wss://fstream.binance.com/market/stream", cfg.Market.LiquidationStreamURL)
	assert.Equal(t, "wss://fstream.binance.com/market/stream", cfg.Market.CommodityStreamURL)
	assert.Positive(t, cfg.Market.RequestTimeout)
}

func TestOrderBooksOfBitcoinAndEtherAreRecordedByDefault(t *testing.T) {
	cfg, err := config.Load(lookupIn(validEnvironment()))

	require.NoError(t, err)
	assert.Equal(t, []string{"BTCUSDT", "ETHUSDT"}, cfg.Market.OrderBookSymbols)
}

func TestOrderBookRecordingFollowsTheConfiguredPairs(t *testing.T) {
	for raw, want := range map[string][]string{
		"solusdt, BTCUSDT,solusdt": {"SOLUSDT", "BTCUSDT"},
		"OFF":                      nil,
	} {
		environment := validEnvironment()
		environment[config.EnvOrderBookSymbols] = raw

		cfg, err := config.Load(lookupIn(environment))

		require.NoError(t, err, raw)
		assert.Equal(t, want, cfg.Market.OrderBookSymbols, raw)
	}
}

func TestOpenInterestOfBitcoinAndEtherIsRecordedByDefault(t *testing.T) {
	cfg, err := config.Load(lookupIn(validEnvironment()))

	require.NoError(t, err)
	assert.Equal(t, []string{"BTCUSDT", "ETHUSDT"}, cfg.Market.FuturesSymbols)
}

func TestOpenInterestRecordingFollowsTheConfiguredContracts(t *testing.T) {
	for raw, want := range map[string][]string{
		"solusdt 1000pepeusdt": {"SOLUSDT", "1000PEPEUSDT"},
		"off":                  nil,
	} {
		environment := validEnvironment()
		environment[config.EnvFuturesSymbols] = raw

		cfg, err := config.Load(lookupIn(environment))

		require.NoError(t, err, raw)
		assert.Equal(t, want, cfg.Market.FuturesSymbols, raw)
		assert.Equal(t, []string{"BTCUSDT", "ETHUSDT"}, cfg.Market.OrderBookSymbols, "the order books keep their own list")
	}
}

func TestOpenInterestRecordingRejectsOddNamesAndTooManyOfThem(t *testing.T) {
	var contracts []string
	for i := range 21 {
		contracts = append(contracts, fmt.Sprintf("A%02dUSDT", i))
	}
	for _, raw := range []string{"BTC-PERP", strings.Join(contracts, ",")} {
		environment := validEnvironment()
		environment[config.EnvFuturesSymbols] = raw

		_, err := config.Load(lookupIn(environment))

		require.Error(t, err, raw)
		assert.Contains(t, err.Error(), config.EnvFuturesSymbols, raw)
	}
}

func TestBitcoinAndEtherAreRecordedOnAllVenuesByDefault(t *testing.T) {
	cfg, err := config.Load(lookupIn(validEnvironment()))

	require.NoError(t, err)
	assert.Equal(t, []string{"BTC", "ETH"}, cfg.Market.DerivativesAssets)
	assert.Equal(t, "https://api.bybit.com", cfg.Market.BybitURL)
	assert.Equal(t, "https://www.okx.com", cfg.Market.OKXURL)
	assert.Equal(t, "https://api.hyperliquid.xyz", cfg.Market.HyperliquidURL)
	assert.Equal(t, "https://www.deribit.com", cfg.Market.DeribitURL)
	assert.Equal(t, "https://api.exchange.coinbase.com", cfg.Market.CoinbaseURL)
}

func TestTheRecordingOnAllVenuesFollowsTheConfiguredAssets(t *testing.T) {
	for raw, want := range map[string][]string{"sol, eth": {"SOL", "ETH"}, "OFF": nil} {
		environment := validEnvironment()
		environment[config.EnvDerivativesAssets] = raw

		cfg, err := config.Load(lookupIn(environment))

		require.NoError(t, err, raw)
		assert.Equal(t, want, cfg.Market.DerivativesAssets, raw)
	}
	for _, raw := range []string{"BTC-PERP", "AA,BB,CC,DD,EE,FF"} {
		environment := validEnvironment()
		environment[config.EnvDerivativesAssets] = raw

		_, err := config.Load(lookupIn(environment))

		require.Error(t, err, raw)
		assert.Contains(t, err.Error(), config.EnvDerivativesAssets, raw)
	}
}

func TestOrderBookRecordingRejectsOddPairsAndTooManyOfThem(t *testing.T) {
	for _, raw := range []string{"BTC/USDT", "AAUSDT,BBUSDT,CCUSDT,DDUSDT,EEUSDT,FFUSDT"} {
		environment := validEnvironment()
		environment[config.EnvOrderBookSymbols] = raw

		_, err := config.Load(lookupIn(environment))

		require.Error(t, err, raw)
		assert.Contains(t, err.Error(), config.EnvOrderBookSymbols, raw)
	}
}

func TestLoadNeverEchoesSecretValues(t *testing.T) {
	environment := validEnvironment()
	environment[config.EnvPort] = "not-a-port"

	_, err := config.Load(lookupIn(environment))

	require.Error(t, err)
	assert.NotContains(t, err.Error(), syntheticPassword)
}

func TestPushIsOffUntilAKeyIsSet(t *testing.T) {
	cfg, err := config.Load(lookupIn(validEnvironment()))

	require.NoError(t, err)
	assert.False(t, cfg.Push.Enabled())
}

func TestPushNeedsAValidKeyAndContact(t *testing.T) {
	key, err := push.GenerateKey()
	require.NoError(t, err)

	environment := validEnvironment()
	environment[config.EnvPushPrivateKey] = key
	environment[config.EnvPushSubject] = "mailto:ops@example.org"
	cfg, err := config.Load(lookupIn(environment))
	require.NoError(t, err)
	assert.True(t, cfg.Push.Enabled())
	assert.Equal(t, "mailto:ops@example.org", cfg.Push.Subject)

	environment[config.EnvPushSubject] = ""
	_, err = config.Load(lookupIn(environment))
	assert.ErrorContains(t, err, config.EnvPushSubject)

	const brokenKey = "synthetic-broken-push-key"
	environment[config.EnvPushSubject] = "https://chart.example.org"
	environment[config.EnvPushPrivateKey] = brokenKey
	_, err = config.Load(lookupIn(environment))
	require.ErrorContains(t, err, config.EnvPushPrivateKey)
	assert.NotContains(t, err.Error(), brokenKey, "the key itself must not be echoed")
}

// Synthetic stock provider keys: shaped like real ones, valid nowhere.
const (
	syntheticAlpacaKeyID  = "PKSYNTHETIC00000001"
	syntheticAlpacaSecret = "synthetic-alpaca-secret-not-real-000000"
)

func TestStocksAreOffUntilKeysAreSet(t *testing.T) {
	cfg, err := config.Load(lookupIn(validEnvironment()))

	require.NoError(t, err)
	assert.False(t, cfg.Market.Stocks.Enabled())
}

func TestStocksUseTheFixedProviderWithTheGivenKeys(t *testing.T) {
	environment := validEnvironment()
	environment[config.EnvAlpacaKeyID] = syntheticAlpacaKeyID
	environment[config.EnvAlpacaSecretKey] = syntheticAlpacaSecret

	cfg, err := config.Load(lookupIn(environment))

	require.NoError(t, err)
	assert.True(t, cfg.Market.Stocks.Enabled())
	assert.Equal(t, "https://data.alpaca.markets", cfg.Market.Stocks.RESTURL)
	assert.Equal(t, "wss://stream.data.alpaca.markets/v2/iex", cfg.Market.Stocks.StreamURL)
	assert.Equal(t, []string{"https://paper-api.alpaca.markets", "https://api.alpaca.markets"}, cfg.Market.Stocks.TradingURLs)
	assert.Equal(t, []config.AlpacaKey{{KeyID: syntheticAlpacaKeyID, SecretKey: syntheticAlpacaSecret}}, cfg.Market.Stocks.Keys)
}

func TestStocksTakeFurtherKeysThatShareTheLoad(t *testing.T) {
	environment := validEnvironment()
	environment[config.EnvAlpacaKeyID] = syntheticAlpacaKeyID
	environment[config.EnvAlpacaSecretKey] = syntheticAlpacaSecret
	environment[config.EnvAlpacaExtraKeys] = " PKSYNTHETIC00000002:second-secret-not-real-0000,\n PKSYNTHETIC00000003:third/secret+not=real_000 "

	cfg, err := config.Load(lookupIn(environment))

	require.NoError(t, err)
	assert.Equal(t, []config.AlpacaKey{
		{KeyID: syntheticAlpacaKeyID, SecretKey: syntheticAlpacaSecret},
		{KeyID: "PKSYNTHETIC00000002", SecretKey: "second-secret-not-real-0000"},
		{KeyID: "PKSYNTHETIC00000003", SecretKey: "third/secret+not=real_000"},
	}, cfg.Market.Stocks.Keys)

	// The further keys work without the first pair, too.
	delete(environment, config.EnvAlpacaKeyID)
	delete(environment, config.EnvAlpacaSecretKey)
	cfg, err = config.Load(lookupIn(environment))
	require.NoError(t, err)
	assert.Len(t, cfg.Market.Stocks.Keys, 2)
}

func TestFurtherStockKeysAreCheckedWithoutEchoingThem(t *testing.T) {
	many := make([]string, 0, 21)
	for i := range 21 {
		many = append(many, fmt.Sprintf("PKSYNTHETIC%08d:synthetic-secret-%08d", i, i))
	}
	cases := map[string]string{
		"no separator":   "PKSYNTHETIC00000002" + syntheticAlpacaSecret,
		"empty secret":   "PKSYNTHETIC00000002:",
		"quoted entry":   `"PKSYNTHETIC00000002:` + syntheticAlpacaSecret + `"`,
		"repeated key":   "PKSYNTHETIC00000002:" + syntheticAlpacaSecret + ",PKSYNTHETIC00000002:" + syntheticAlpacaSecret,
		"same as first":  syntheticAlpacaKeyID + ":" + syntheticAlpacaSecret,
		"too many keys":  strings.Join(many, ","),
		"semicolon list": "PKSYNTHETIC00000002:" + syntheticAlpacaSecret + ";PKSYNTHETIC00000003:" + syntheticAlpacaSecret,
	}
	for name, extra := range cases {
		environment := validEnvironment()
		environment[config.EnvAlpacaKeyID] = syntheticAlpacaKeyID
		environment[config.EnvAlpacaSecretKey] = syntheticAlpacaSecret
		environment[config.EnvAlpacaExtraKeys] = extra

		_, err := config.Load(lookupIn(environment))

		require.Error(t, err, name)
		assert.Contains(t, err.Error(), config.EnvAlpacaExtraKeys, name)
		assert.NotContains(t, err.Error(), syntheticAlpacaSecret, name)
		assert.NotContains(t, err.Error(), "PKSYNTHETIC0000000", name)
		assert.NotContains(t, err.Error(), "synthetic-secret", name)
	}
}

func TestStocksNeedBothKeysInAPlainShape(t *testing.T) {
	cases := map[string]map[string]string{
		"key only":     {config.EnvAlpacaKeyID: syntheticAlpacaKeyID},
		"secret only":  {config.EnvAlpacaSecretKey: syntheticAlpacaSecret},
		"line break":   {config.EnvAlpacaKeyID: syntheticAlpacaKeyID, config.EnvAlpacaSecretKey: syntheticAlpacaSecret + "\nX"},
		"quoted value": {config.EnvAlpacaKeyID: `"` + syntheticAlpacaKeyID + `"`, config.EnvAlpacaSecretKey: syntheticAlpacaSecret},
	}
	for name, extra := range cases {
		environment := validEnvironment()
		for key, value := range extra {
			environment[key] = value
		}

		_, err := config.Load(lookupIn(environment))

		require.Error(t, err, name)
		assert.Contains(t, err.Error(), "ALPACA_", name)
		assert.NotContains(t, err.Error(), syntheticAlpacaSecret, name)
		assert.NotContains(t, err.Error(), syntheticAlpacaKeyID, name)
	}
}

func TestPasskeysDefaultToTheLocalDevelopmentAddress(t *testing.T) {
	cfg, err := config.Load(lookupIn(validEnvironment()))

	require.NoError(t, err)
	assert.Equal(t, config.PasskeyConfig{
		RelyingPartyID: "localhost", Origins: []string{"http://localhost:3000"}, DisplayName: "Chartwerk",
	}, cfg.Auth.Passkeys)
}

func TestPasskeysFollowTheConfiguredAddress(t *testing.T) {
	environment := validEnvironment()
	environment[config.EnvPasskeyRPID] = "Charts.Example.org"
	environment[config.EnvPasskeyOrigins] = "https://charts.example.org, https://m.charts.example.org"
	environment[config.EnvPasskeyName] = "Unsere Charts"

	cfg, err := config.Load(lookupIn(environment))

	require.NoError(t, err)
	assert.Equal(t, "charts.example.org", cfg.Auth.Passkeys.RelyingPartyID)
	assert.Equal(t, []string{"https://charts.example.org", "https://m.charts.example.org"}, cfg.Auth.Passkeys.Origins)
	assert.Equal(t, "Unsere Charts", cfg.Auth.Passkeys.DisplayName)
}

func TestPasskeysRefuseAddressesTheBrowserWouldReject(t *testing.T) {
	cases := map[string]map[string]string{
		"ip address":       {config.EnvPasskeyRPID: "127.0.0.1", config.EnvPasskeyOrigins: "http://127.0.0.1:3010"},
		"scheme in id":     {config.EnvPasskeyRPID: "https://charts.example.org"},
		"port in id":       {config.EnvPasskeyRPID: "charts.example.org:443"},
		"plain http":       {config.EnvPasskeyRPID: "charts.example.org", config.EnvPasskeyOrigins: "http://charts.example.org"},
		"foreign origin":   {config.EnvPasskeyRPID: "charts.example.org", config.EnvPasskeyOrigins: "https://evil.example"},
		"lookalike origin": {config.EnvPasskeyRPID: "example.org", config.EnvPasskeyOrigins: "https://notexample.org"},
		"origin with path": {config.EnvPasskeyOrigins: "http://localhost:3000/login"},
		"too many origins": {config.EnvPasskeyOrigins: "http://localhost:1,http://localhost:2,http://localhost:3,http://localhost:4,http://localhost:5,http://localhost:6"},
		"no origin":        {config.EnvPasskeyOrigins: " , "},
		"overlong display": {config.EnvPasskeyName: string(make([]rune, 65))},
	}
	for name, extra := range cases {
		environment := validEnvironment()
		for key, value := range extra {
			environment[key] = value
		}

		_, err := config.Load(lookupIn(environment))

		require.Error(t, err, name)
		assert.Contains(t, err.Error(), "WEBAUTHN_", name)
	}
}

// syntheticBridgeToken is a fixed pattern, not a real token.
const syntheticBridgeToken = "synthetic-bridge-token-0123456789abcdef"

func TestTheBridgeToBTCTrackerIsOffByDefault(t *testing.T) {
	cfg, err := config.Load(lookupIn(validEnvironment()))

	require.NoError(t, err)
	assert.False(t, cfg.Portfolio.Enabled())
}

func TestTheBridgeToBTCTrackerIsRead(t *testing.T) {
	environment := validEnvironment()
	environment[config.EnvBTCTrackerURL] = "http://btctracker-backend:3200/"
	environment[config.EnvBTCTrackerToken] = syntheticBridgeToken
	environment[config.EnvBTCTrackerUser] = " Timo "

	cfg, err := config.Load(lookupIn(environment))

	require.NoError(t, err)
	assert.True(t, cfg.Portfolio.Enabled())
	assert.Equal(t, "http://btctracker-backend:3200", cfg.Portfolio.URL)
	assert.Equal(t, syntheticBridgeToken, cfg.Portfolio.Token)
	assert.Equal(t, "timo", cfg.Portfolio.Username, "the username is normalised like at sign-in")
	assert.Positive(t, cfg.Portfolio.RequestTimeout)
}

func TestTheBridgeAcceptsPlainHTTPOnlyInsideTheServer(t *testing.T) {
	accepted := []string{"http://btctracker-backend:3200", "http://localhost:3200", "http://127.0.0.1:3200", "http://172.18.0.5:3200", "https://btctracker.example.org"}
	refused := []string{"http://btctracker.example.org:3200", "http://203.0.113.7:3200", "ftp://btctracker-backend", "http://btctracker-backend:3200/bridge", "http://user:pw@btctracker-backend:3200", "http://btctracker-backend:3200?x=1", "btctracker-backend:3200", "http://btctracker-backend:99999"}
	for _, address := range accepted {
		environment := validEnvironment()
		environment[config.EnvBTCTrackerURL] = address
		environment[config.EnvBTCTrackerToken] = syntheticBridgeToken
		environment[config.EnvBTCTrackerUser] = "timo"

		_, err := config.Load(lookupIn(environment))

		assert.NoError(t, err, address)
	}
	for _, address := range refused {
		environment := validEnvironment()
		environment[config.EnvBTCTrackerURL] = address
		environment[config.EnvBTCTrackerToken] = syntheticBridgeToken
		environment[config.EnvBTCTrackerUser] = "timo"

		_, err := config.Load(lookupIn(environment))

		require.Error(t, err, address)
		assert.Contains(t, err.Error(), config.EnvBTCTrackerURL, address)
	}
}

func TestTheBridgeNeedsAllThreeValuesWithoutEchoingTheToken(t *testing.T) {
	cases := map[string]struct {
		values map[string]string
		names  []string
	}{
		"token only": {map[string]string{config.EnvBTCTrackerToken: syntheticBridgeToken}, []string{config.EnvBTCTrackerURL, config.EnvBTCTrackerUser}},
		"no user":    {map[string]string{config.EnvBTCTrackerURL: "http://btctracker-backend:3200", config.EnvBTCTrackerToken: syntheticBridgeToken}, []string{config.EnvBTCTrackerUser}},
		"short token": {map[string]string{config.EnvBTCTrackerURL: "http://btctracker-backend:3200", config.EnvBTCTrackerToken: "synthetic-short", config.EnvBTCTrackerUser: "timo"},
			[]string{config.EnvBTCTrackerToken}},
		"token with a quote": {map[string]string{config.EnvBTCTrackerURL: "http://btctracker-backend:3200", config.EnvBTCTrackerToken: `"` + syntheticBridgeToken + `"`, config.EnvBTCTrackerUser: "timo"},
			[]string{config.EnvBTCTrackerToken}},
		"invalid user": {map[string]string{config.EnvBTCTrackerURL: "http://btctracker-backend:3200", config.EnvBTCTrackerToken: syntheticBridgeToken, config.EnvBTCTrackerUser: "timo rosen"},
			[]string{config.EnvBTCTrackerUser}},
	}
	for name, testCase := range cases {
		environment := validEnvironment()
		for key, value := range testCase.values {
			environment[key] = value
		}

		_, err := config.Load(lookupIn(environment))

		require.Error(t, err, name)
		for _, variable := range testCase.names {
			assert.Contains(t, err.Error(), variable, name)
		}
		assert.NotContains(t, err.Error(), "synthetic-bridge-token", name)
		assert.NotContains(t, err.Error(), "synthetic-short", name)
	}
}
