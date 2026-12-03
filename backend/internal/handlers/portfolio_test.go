package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/config"
	"backend/internal/testsupport/testserver"
)

// syntheticBridgeToken is a fixed pattern, not a real token.
const syntheticBridgeToken = "synthetic-bridge-token-0123456789abcdef"

const bridgeLots = `{"lots":[{"acquiredAt":"2024-05-10T08:30:00Z","sats":100000,"costCents":50001,"costUsdCents":54001,"estimated":false,"taxFreeFrom":"2025-05-11"}]}`

// fakeBridge stands in for BTCTracker's bridge and answers with status and body.
func fakeBridge(t *testing.T, status int, body string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+syntheticBridgeToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server, &requests
}

// portfolioServer starts the backend with the bridge to the given BTCTracker address, shown to
// the administrator.
func portfolioServer(t *testing.T, bridgeURL, token string) *testserver.Server {
	t.Helper()
	return testserver.NewServerWith(t, func(cfg *config.Config) {
		cfg.Market.RESTURL = "http://127.0.0.1:1"
		cfg.Market.StreamURL = "ws://127.0.0.1:1"
		cfg.Portfolio = config.PortfolioConfig{URL: bridgeURL, Token: token, Username: testserver.AdminUsername, RequestTimeout: 2 * time.Second}
	})
}

func TestTheConfiguredAccountSeesItsPurchases(t *testing.T) {
	bridge, _ := fakeBridge(t, http.StatusOK, bridgeLots)
	server := portfolioServer(t, bridge.URL, syntheticBridgeToken)
	admin := server.AdminClient()

	response := admin.Do(http.MethodGet, "/api/v1/portfolio/lots", nil)

	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	var answer struct {
		Lots []struct {
			AcquiredAt   string `json:"acquiredAt"`
			Sats         int64  `json:"sats"`
			CostCents    int64  `json:"costCents"`
			CostUSDCents *int64 `json:"costUsdCents"`
			Estimated    bool   `json:"estimated"`
			TaxFreeFrom  string `json:"taxFreeFrom"`
		} `json:"lots"`
		FetchedAt string `json:"fetchedAt"`
		Stale     bool   `json:"stale"`
	}
	response.Decode(t, &answer)
	require.Len(t, answer.Lots, 1)
	assert.Equal(t, int64(100000), answer.Lots[0].Sats)
	assert.Equal(t, int64(54001), *answer.Lots[0].CostUSDCents)
	assert.Equal(t, "2025-05-11", answer.Lots[0].TaxFreeFrom)
	assert.NotEmpty(t, answer.FetchedAt)
	assert.False(t, answer.Stale)
	assert.Contains(t, server.Logs(), "portfolio.lots_read")
	assert.NotContains(t, server.Logs(), "100000", "amounts must not be logged")
	assert.NotContains(t, server.Logs(), syntheticBridgeToken, "the token must not be logged")
}

func TestOtherAccountsGetNotFoundAndBTCTrackerIsNotAsked(t *testing.T) {
	bridge, requests := fakeBridge(t, http.StatusOK, bridgeLots)
	server := portfolioServer(t, bridge.URL, syntheticBridgeToken)
	admin := server.AdminClient()
	colleague := colleagueClient(t, server, admin, "colleague")

	response := colleague.Do(http.MethodGet, "/api/v1/portfolio/lots", nil)

	assert.Equal(t, http.StatusNotFound, response.Status)
	assert.Equal(t, "request.not_found", response.ErrorCode())
	assert.Equal(t, int32(0), requests.Load())
}

func TestVisitorsCannotReadThePurchases(t *testing.T) {
	bridge, requests := fakeBridge(t, http.StatusOK, bridgeLots)
	server := portfolioServer(t, bridge.URL, syntheticBridgeToken)

	response := server.NewClient().Do(http.MethodGet, "/api/v1/portfolio/lots", nil)

	assert.Equal(t, http.StatusUnauthorized, response.Status)
	assert.Equal(t, int32(0), requests.Load())
}

func TestWithoutTheBridgeTheRouteLooksUnknown(t *testing.T) {
	server := testserver.NewServer(t)
	admin := server.AdminClient()

	response := admin.Do(http.MethodGet, "/api/v1/portfolio/lots", nil)

	assert.Equal(t, http.StatusNotFound, response.Status)
	assert.Equal(t, "request.not_found", response.ErrorCode())
}

func TestAnUnreachableBTCTrackerIsUnavailable(t *testing.T) {
	server := portfolioServer(t, "http://127.0.0.1:1", syntheticBridgeToken)
	admin := server.AdminClient()

	response := admin.Do(http.MethodGet, "/api/v1/portfolio/lots", nil)

	assert.Equal(t, http.StatusServiceUnavailable, response.Status)
	assert.Equal(t, "portfolio.unavailable", response.ErrorCode())
	assert.Contains(t, server.Logs(), "portfolio.unavailable")
}

func TestARefusedTokenIsLoggedForTheOperator(t *testing.T) {
	bridge, _ := fakeBridge(t, http.StatusOK, bridgeLots)
	wrongToken := strings.Replace(syntheticBridgeToken, "0123", "9999", 1)
	server := portfolioServer(t, bridge.URL, wrongToken)
	admin := server.AdminClient()

	response := admin.Do(http.MethodGet, "/api/v1/portfolio/lots", nil)

	assert.Equal(t, http.StatusServiceUnavailable, response.Status)
	assert.Contains(t, server.Logs(), "portfolio.token_refused")
	assert.NotContains(t, server.Logs(), wrongToken)
}

func TestThePurchasesCannotBeChanged(t *testing.T) {
	bridge, requests := fakeBridge(t, http.StatusOK, bridgeLots)
	server := portfolioServer(t, bridge.URL, syntheticBridgeToken)
	admin := server.AdminClient()

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		response := admin.Do(method, "/api/v1/portfolio/lots", map[string]any{})

		assert.Equal(t, http.StatusMethodNotAllowed, response.Status, method)
	}
	assert.Equal(t, int32(0), requests.Load())
}
