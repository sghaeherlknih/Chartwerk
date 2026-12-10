package handlers_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/config"
	"backend/internal/testsupport/fakemarket"
	"backend/internal/testsupport/testserver"
)

func TestFundingOfAPerpetualWithItsNextSettlement(t *testing.T) {
	client := liquidityServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/funding?symbol=btcusdt", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	assert.JSONEq(t, `{"symbol":"BTCUSDT","perpetual":"BTCUSDT","points":[
		{"time":1699977600,"rate":0.0001},
		{"time":1700006400,"rate":-0.000025},
		{"time":1700035200,"rate":0.00005}
	],"estimate":{"rate":0.000075,"time":1700064000}}`, string(response.Body))
}

func TestFundingFromATimeOnAndUpToATimeHasNoEstimate(t *testing.T) {
	client := liquidityServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/funding?symbol=BTCUSDT&from=1700000000&to=1700040000", nil)

	// The estimate belongs to the next settlement, which a range that ends in the past does not reach.
	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	assert.JSONEq(t, `{"symbol":"BTCUSDT","perpetual":"BTCUSDT","points":[
		{"time":1700006400,"rate":-0.000025},
		{"time":1700035200,"rate":0.00005}
	],"estimate":null}`, string(response.Body))
}

func TestFundingOfPairsWithoutTheirOwnPerpetualComesFromTheBaseAssetsContract(t *testing.T) {
	provider := fakemarket.New(t)
	provider.ListPerpetual("1000ETHUSDT")
	client := liquidityServerWith(t, provider)

	response := client.Do(http.MethodGet, "/api/v1/market/funding?symbol=ETHUSDT", nil)

	// Rates are shares of the position value, so contracts of 1000 units change nothing.
	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	var answer struct {
		Perpetual string `json:"perpetual"`
		Points    []struct {
			Rate float64 `json:"rate"`
		} `json:"points"`
	}
	response.Decode(t, &answer)
	assert.Equal(t, "1000ETHUSDT", answer.Perpetual)
	require.Len(t, answer.Points, 3)
	assert.InDelta(t, 0.0001, answer.Points[0].Rate, 1e-12)
}

func TestPairsWithoutAPerpetualHaveNoDerivativesData(t *testing.T) {
	client := liquidityServer(t)

	funding := client.Do(http.MethodGet, "/api/v1/market/funding?symbol=ETHUSDT", nil)
	premium := client.Do(http.MethodGet, "/api/v1/market/premium?symbol=ETHUSDT&interval=1h", nil)

	require.Equal(t, http.StatusOK, funding.Status, string(funding.Body))
	assert.JSONEq(t, `{"symbol":"ETHUSDT","perpetual":"","points":[],"estimate":null}`, string(funding.Body))
	require.Equal(t, http.StatusOK, premium.Status, string(premium.Body))
	assert.JSONEq(t, `{"symbol":"ETHUSDT","interval":"1h","perpetual":"","bars":[]}`, string(premium.Body))
}

func TestPremiumBarsOfAPerpetual(t *testing.T) {
	client := liquidityServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/premium?symbol=BTCUSDT&interval=15m", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	assert.JSONEq(t, `{"symbol":"BTCUSDT","interval":"15m","perpetual":"BTCUSDT","bars":[
		{"time":1700006400,"open":0.001,"high":0.002,"low":0.0005,"close":0.0015},
		{"time":1700007300,"open":0.0015,"high":0.003,"low":0.001,"close":0.0012},
		{"time":1700008200,"open":0.0012,"high":0.0014,"low":-0.0004,"close":-0.0002}
	]}`, string(response.Body))
}

func TestPremiumOfCustomTimeframesIsBuiltFromNativeBars(t *testing.T) {
	client := liquidityServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/premium?symbol=BTCUSDT&interval=45m", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	assert.JSONEq(t, `{"symbol":"BTCUSDT","interval":"45m","perpetual":"BTCUSDT","bars":[
		{"time":1700006400,"open":0.001,"high":0.003,"low":-0.0004,"close":-0.0002}
	]}`, string(response.Body))
}

func TestPremiumIsNotOfferedForSecondBars(t *testing.T) {
	client := liquidityServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/premium?symbol=BTCUSDT&interval=1s", nil)

	assert.Equal(t, http.StatusBadRequest, response.Status)
	assert.Equal(t, "market.unsupported_interval", response.ErrorCode())
}

func TestDerivativesDataOnlyForPairsOfTheCatalog(t *testing.T) {
	client := liquidityServer(t)

	for _, path := range []string{"/api/v1/market/funding?symbol=XYZUSDT", "/api/v1/market/premium?symbol=XYZUSDT&interval=1h"} {
		response := client.Do(http.MethodGet, path, nil)

		assert.Equal(t, http.StatusNotFound, response.Status, path)
		assert.Equal(t, "market.unknown_symbol", response.ErrorCode(), path)
	}
}

func TestDerivativesRequestsAreValidated(t *testing.T) {
	client := liquidityServer(t)

	for _, path := range []string{
		"/api/v1/market/funding?symbol=%3Cx%3E",
		"/api/v1/market/funding?symbol=BTCUSDT&from=yesterday",
		"/api/v1/market/funding?symbol=BTCUSDT&to=99999999999",
		"/api/v1/market/premium?symbol=BTCUSDT&interval=7x",
		"/api/v1/market/premium?symbol=BTCUSDT",
		"/api/v1/market/premium?symbol=BTCUSDT&interval=1h&from=1",
	} {
		response := client.Do(http.MethodGet, path, nil)

		assert.Equal(t, http.StatusBadRequest, response.Status, path)
		assert.Equal(t, "request.validation_failed", response.ErrorCode(), path)
	}
}

// venuesServer starts the backend with every venue at the fake provider and BTC recorded.
func venuesServer(t *testing.T) *testserver.Client {
	t.Helper()
	provider := fakemarket.New(t)
	server := testserver.NewServerWith(t, func(cfg *config.Config) {
		cfg.Market.RESTURL = provider.REST.URL
		cfg.Market.StreamURL = provider.StreamURL()
		cfg.Market.FuturesURL = provider.REST.URL
		cfg.Market.BybitURL, cfg.Market.OKXURL = provider.REST.URL, provider.REST.URL
		cfg.Market.HyperliquidURL, cfg.Market.DeribitURL = provider.REST.URL, provider.REST.URL
		cfg.Market.DerivativesAssets = []string{"BTC"}
	})
	return server.AdminClient()
}

type derivativesAnswer struct {
	Recorded bool     `json:"recorded"`
	Asset    string   `json:"asset"`
	Assets   []string `json:"assets"`
	Bars     []struct {
		Time         int64              `json:"time"`
		OpenInterest float64            `json:"openInterest"`
		Venues       map[string]float64 `json:"venues"`
		Funding      *float64           `json:"funding"`
	} `json:"bars"`
}

func TestAllVenuesAreSummedPerBar(t *testing.T) {
	client := venuesServer(t)

	// The recorder reads every venue right after the start.
	var answer derivativesAnswer
	require.Eventually(t, func() bool {
		response := client.Do(http.MethodGet, "/api/v1/market/derivatives?symbol=btcusdt&interval=5m", nil)
		require.Equal(t, http.StatusOK, response.Status, string(response.Body))
		require.NoError(t, json.Unmarshal(response.Body, &answer))
		return len(answer.Bars) > 0
	}, 10*time.Second, 50*time.Millisecond)

	assert.True(t, answer.Recorded)
	assert.Equal(t, "BTC", answer.Asset)
	assert.Equal(t, []string{"BTC"}, answer.Assets)
	bar := answer.Bars[len(answer.Bars)-1]
	assert.Zero(t, bar.Time%300, "five-minute bars")
	// One side, in BTC (see fakemarket/venues.go): 120 + 40 + 30 + 20 + 15.
	assert.InDelta(t, 225, bar.OpenInterest, 1e-9)
	assert.Equal(t, map[string]float64{"binance": 120, "bybit": 40, "okx": 30, "hyperliquid": 20, "deribit": 15}, bar.Venues)
	require.NotNil(t, bar.Funding)
	// Funding per eight hours weighted by open interest: 0.0281 BTC-weighted over 225 BTC.
	assert.InDelta(t, 0.0281/225, *bar.Funding, 1e-12)
}

func TestAssetsThatAreNotRecordedSayWhichAre(t *testing.T) {
	client := venuesServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/derivatives?symbol=ETHUSDT&interval=1h", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	assert.JSONEq(t, `{"recorded":false,"asset":"ETH","assets":["BTC"],"bars":[]}`, string(response.Body))
}

func TestTheDerivativesOfAllVenuesAreValidatedAndOnlyForPairsOfTheCatalog(t *testing.T) {
	client := venuesServer(t)

	for _, path := range []string{
		"/api/v1/market/derivatives?symbol=BTCUSDT",
		"/api/v1/market/derivatives?symbol=BTCUSDT&interval=7x",
		"/api/v1/market/derivatives?symbol=%3Cx%3E&interval=1h",
		"/api/v1/market/derivatives?symbol=BTCUSDT&interval=1h&from=1",
	} {
		response := client.Do(http.MethodGet, path, nil)

		assert.Equal(t, http.StatusBadRequest, response.Status, path)
		assert.Equal(t, "request.validation_failed", response.ErrorCode(), path)
	}
	unknown := client.Do(http.MethodGet, "/api/v1/market/derivatives?symbol=XYZUSDT&interval=1h", nil)
	assert.Equal(t, http.StatusNotFound, unknown.Status)
	assert.Equal(t, "market.unknown_symbol", unknown.ErrorCode())
}

func TestTheBasisOfTheQuarterlyContract(t *testing.T) {
	client := liquidityServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/basis?symbol=btcusdt&interval=1h", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	assert.JSONEq(t, `{"symbol":"BTCUSDT","interval":"1h","pair":"BTCUSDT","periodSeconds":3600,"points":[
		{"time":1699999200,"rate":0.005,"annualized":0.06},
		{"time":1700002800,"rate":-0.0025,"annualized":-0.03}
	]}`, string(response.Body))
}

func TestPairsWithoutAQuarterlyContractHaveNoBasis(t *testing.T) {
	provider := fakemarket.New(t)
	provider.ListPerpetual("ETHUSDT")
	client := liquidityServerWith(t, provider)

	// ETHUSDT has a perpetual at the fake provider, but no quarterly contract.
	response := client.Do(http.MethodGet, "/api/v1/market/basis?symbol=ETHUSDT&interval=15m", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	assert.JSONEq(t, `{"symbol":"ETHUSDT","interval":"15m","pair":"","periodSeconds":900,"points":[]}`, string(response.Body))
}

// coinbaseServer starts the backend with Coinbase at the fake provider too.
func coinbaseServer(t *testing.T) *testserver.Client {
	t.Helper()
	provider := fakemarket.New(t)
	server := testserver.NewServerWith(t, func(cfg *config.Config) {
		cfg.Market.RESTURL = provider.REST.URL
		cfg.Market.StreamURL = provider.StreamURL()
		cfg.Market.CoinbaseURL = provider.REST.URL
	})
	return server.AdminClient()
}

func TestTheCoinbasePremiumNamesBothClosesOfABar(t *testing.T) {
	client := coinbaseServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/coinbase-premium?symbol=btcusdt&interval=1m", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	assert.JSONEq(t, `{"symbol":"BTCUSDT","interval":"1m","product":"BTC-USD","binance":"BTCUSDT","points":[
		{"time":1700000000,"coinbase":104.9,"binance":105}
	]}`, string(response.Body))
}

func TestAssetsThatCoinbaseDoesNotListHaveNoPremium(t *testing.T) {
	client := coinbaseServer(t)

	response := client.Do(http.MethodGet, "/api/v1/market/coinbase-premium?symbol=ETHUSDT&interval=1h", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	assert.JSONEq(t, `{"symbol":"ETHUSDT","interval":"1h","product":"","binance":"","points":[]}`, string(response.Body))
}

func TestBasisAndCoinbasePremiumAreValidatedAndOnlyForPairsOfTheCatalog(t *testing.T) {
	client := coinbaseServer(t)

	for _, route := range []string{"basis", "coinbase-premium"} {
		for _, query := range []string{"symbol=BTCUSDT", "symbol=BTCUSDT&interval=7x", "symbol=%3Cx%3E&interval=1h", "symbol=BTCUSDT&interval=1h&to=abc"} {
			response := client.Do(http.MethodGet, "/api/v1/market/"+route+"?"+query, nil)

			assert.Equal(t, http.StatusBadRequest, response.Status, route+" "+query)
			assert.Equal(t, "request.validation_failed", response.ErrorCode(), route+" "+query)
		}
		unknown := client.Do(http.MethodGet, "/api/v1/market/"+route+"?symbol=XYZUSDT&interval=1h", nil)
		assert.Equal(t, http.StatusNotFound, unknown.Status, route)
		assert.Equal(t, "market.unknown_symbol", unknown.ErrorCode(), route)
	}
	seconds := client.Do(http.MethodGet, "/api/v1/market/coinbase-premium?symbol=BTCUSDT&interval=1s", nil)
	assert.Equal(t, http.StatusBadRequest, seconds.Status)
	assert.Equal(t, "market.unsupported_interval", seconds.ErrorCode())
}
