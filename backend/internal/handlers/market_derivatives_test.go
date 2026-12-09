package handlers_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/testsupport/fakemarket"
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
