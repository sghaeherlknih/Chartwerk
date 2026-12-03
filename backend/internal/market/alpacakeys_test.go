package market

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/logging"
	"backend/internal/testsupport/fakestocks"
)

var (
	testCredentials2 = Credentials{KeyID: fakestocks.KeyID2, SecretKey: fakestocks.SecretKey2}
	testCredentials3 = Credentials{KeyID: fakestocks.KeyID3, SecretKey: fakestocks.SecretKey3}
)

// newPooledStocks returns a stock provider with the given keys, reading from a fake provider that
// accepts the first three test keys.
func newPooledStocks(t *testing.T, keys ...Credentials) (*Stocks, *fakestocks.Provider, *bytes.Buffer) {
	t.Helper()
	provider := fakestocks.New(t)
	provider.AddKey(fakestocks.KeyID2, fakestocks.SecretKey2)
	provider.AddKey(fakestocks.KeyID3, fakestocks.SecretKey3)
	var logs bytes.Buffer
	stocks := NewStocks(provider.REST.URL, []string{provider.Trading.URL}, keys, 5*time.Second, logging.New(&logs, slog.LevelDebug))
	return stocks, provider, &logs
}

// readSnapshots makes n market data requests (snapshots skip the ticker cache this way).
func readSnapshots(t *testing.T, stocks *Stocks, n int) {
	t.Helper()
	for range n {
		_, err := stocks.client.snapshots(context.Background(), []string{"AAPL"})
		require.NoError(t, err)
	}
}

func TestStockRequestsTheCallerCanceledLeaveTheCircuitBreakerClosed(t *testing.T) {
	stocks, provider, _ := newPooledStocks(t, testCredentials)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	for range breakerThreshold + 1 {
		_, err := stocks.client.snapshots(canceled, []string{"AAPL"})
		require.Error(t, err)
	}
	asked := len(provider.Requests())
	_, err := stocks.client.snapshots(context.Background(), []string{"AAPL"})

	require.NoError(t, err)
	assert.Len(t, provider.Requests(), asked+1, "the provider is still asked")
}

func TestStockRequestsAreSpreadOverAllKeys(t *testing.T) {
	stocks, provider, _ := newPooledStocks(t, testCredentials, testCredentials2, testCredentials3)

	readSnapshots(t, stocks, 30)

	assert.Equal(t, map[string]int{fakestocks.KeyID: 10, fakestocks.KeyID2: 10, fakestocks.KeyID3: 10}, provider.RequestsByKey())
}

func TestStockKeysTheirOwnersUseElsewhereAreSpared(t *testing.T) {
	stocks, provider, _ := newPooledStocks(t, testCredentials, testCredentials2)
	provider.RateLimit = 200
	provider.UsedElsewhere[fakestocks.KeyID] = 190

	readSnapshots(t, stocks, 20)

	// The first answer reports 9 requests left on the first key; the second key has far more.
	assert.Equal(t, map[string]int{fakestocks.KeyID: 1, fakestocks.KeyID2: 19}, provider.RequestsByKey())
}

func TestARateLimitedKeyHandsTheRequestToTheNextKey(t *testing.T) {
	stocks, provider, logs := newPooledStocks(t, testCredentials, testCredentials2)
	provider.RateLimit = 200
	provider.UsedElsewhere[fakestocks.KeyID] = 200 // its owner used up this minute

	readSnapshots(t, stocks, 3)

	assert.Equal(t, map[string]int{fakestocks.KeyID: 1, fakestocks.KeyID2: 3}, provider.RequestsByKey(),
		"after the 429 the first key rests until its minute ends")
	assert.Contains(t, logs.String(), eventStockKeyRateLimited)
	assert.Contains(t, logs.String(), `"key_slot":1`)
}

func TestARefusedKeyIsSkippedAndNamedByItsSlot(t *testing.T) {
	revoked := Credentials{KeyID: "PKREVOKEDKEY0001", SecretKey: "revoked-secret-for-tests-only-0000"}
	stocks, provider, logs := newPooledStocks(t, testCredentials, revoked)

	readSnapshots(t, stocks, 4)

	assert.Equal(t, map[string]int{fakestocks.KeyID: 4, revoked.KeyID: 1}, provider.RequestsByKey())
	assert.Contains(t, logs.String(), eventStockKeyRejected)
	assert.Contains(t, logs.String(), `"severity":"WARN"`)
	assert.Contains(t, logs.String(), `"key_slot":2`)
	for _, secret := range []string{revoked.KeyID, revoked.SecretKey, fakestocks.KeyID, fakestocks.SecretKey} {
		assert.NotContains(t, logs.String(), secret)
	}
}

func TestStockRequestsWaitBrieflyWhileEveryKeyIsUsedUp(t *testing.T) {
	stocks, provider, _ := newPooledStocks(t, testCredentials)
	useUp := func(until time.Time) {
		stocks.client.keysMu.Lock()
		defer stocks.client.keysMu.Unlock()
		stocks.client.keys[0].remaining, stocks.client.keys[0].resetAt = 0, until
	}

	useUp(time.Now().Add(time.Minute))
	_, err := stocks.client.snapshots(context.Background(), []string{"AAPL"})
	require.ErrorIs(t, err, ErrUnavailable)
	require.ErrorIs(t, err, errRateLimited)
	assert.Empty(t, provider.Requests(), "nothing is sent while the minute lasts longer than the wait")

	useUp(time.Now().Add(100 * time.Millisecond))
	started := time.Now()
	_, err = stocks.client.snapshots(context.Background(), []string{"AAPL"})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, time.Since(started), 90*time.Millisecond)
}

func TestTheStockCatalogLoadsWithAnyKeyTheHostAccepts(t *testing.T) {
	revoked := Credentials{KeyID: "PKREVOKEDKEY0001", SecretKey: "revoked-secret-for-tests-only-0000"}
	stocks, _, _ := newPooledStocks(t, revoked, testCredentials2)

	_, err := stocks.Symbol(context.Background(), "CRCL")

	require.NoError(t, err)
}
