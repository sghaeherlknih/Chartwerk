package portfolio

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// syntheticToken is a fixed pattern, not a real token.
const syntheticToken = "synthetic-bridge-token-0123456789abcdef"

const twoLots = `{"lots":[
	{"acquiredAt":"2023-01-02T12:00:00Z","sats":50000,"costCents":7777,"costUsdCents":8283,"estimated":true,"taxFreeFrom":"2024-01-03"},
	{"acquiredAt":"2024-05-10T08:30:00+02:00","sats":100000,"costCents":50001,"costUsdCents":null,"estimated":false,"taxFreeFrom":"2025-05-11"}
]}`

// bridge is a fake BTCTracker bridge that counts its requests.
type bridge struct {
	server   *httptest.Server
	requests atomic.Int32
	status   atomic.Int32
	body     atomic.Value
	auth     atomic.Value
}

func newBridge(t *testing.T, body string) *bridge {
	t.Helper()
	b := &bridge{}
	b.status.Store(http.StatusOK)
	b.body.Store(body)
	b.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.requests.Add(1)
		b.auth.Store(r.Header.Get("Authorization"))
		if r.URL.Path != lotsPath || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(int(b.status.Load()))
		_, _ = w.Write([]byte(b.body.Load().(string)))
	}))
	t.Cleanup(b.server.Close)
	return b
}

func clientAt(baseURL string, now *time.Time) *Client {
	client := New(baseURL, syntheticToken, time.Second)
	client.now = func() time.Time { return *now }
	return client
}

func TestTheLotsAreReadWithTheToken(t *testing.T) {
	b := newBridge(t, twoLots)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

	snapshot, err := clientAt(b.server.URL, &now).Lots(context.Background())

	require.NoError(t, err)
	assert.Equal(t, "Bearer "+syntheticToken, b.auth.Load())
	require.Len(t, snapshot.Lots, 2)
	assert.Equal(t, int64(50000), snapshot.Lots[0].Sats)
	assert.Equal(t, int64(8283), *snapshot.Lots[0].CostUSDCents)
	assert.True(t, snapshot.Lots[0].Estimated)
	assert.Nil(t, snapshot.Lots[1].CostUSDCents)
	assert.Equal(t, time.Date(2024, 5, 10, 6, 30, 0, 0, time.UTC), snapshot.Lots[1].AcquiredAt, "times are kept in UTC")
	assert.Equal(t, now, snapshot.FetchedAt)
	assert.False(t, snapshot.Stale)
}

func TestTheAnswerIsKeptForAMinute(t *testing.T) {
	b := newBridge(t, twoLots)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	client := clientAt(b.server.URL, &now)

	_, err := client.Lots(context.Background())
	require.NoError(t, err)
	now = now.Add(59 * time.Second)
	_, err = client.Lots(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int32(1), b.requests.Load())

	now = now.Add(2 * time.Second)
	_, err = client.Lots(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int32(2), b.requests.Load())
}

func TestAnEarlierAnswerIsShownWhileBTCTrackerIsDown(t *testing.T) {
	b := newBridge(t, twoLots)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	client := clientAt(b.server.URL, &now)
	first, err := client.Lots(context.Background())
	require.NoError(t, err)

	b.status.Store(http.StatusInternalServerError)
	now = now.Add(time.Hour)
	stale, err := client.Lots(context.Background())

	require.ErrorIs(t, err, ErrUnavailable)
	assert.True(t, stale.Stale)
	assert.Equal(t, first.FetchedAt, stale.FetchedAt)
	assert.Len(t, stale.Lots, 2)

	now = now.Add(24 * time.Hour)
	gone, err := client.Lots(context.Background())
	require.ErrorIs(t, err, ErrUnavailable)
	assert.True(t, gone.FetchedAt.IsZero(), "an answer older than a day is not shown")
}

func TestARefusedTokenIsNamed(t *testing.T) {
	b := newBridge(t, `{"error":{"code":"unauthorized"}}`)
	b.status.Store(http.StatusUnauthorized)
	now := time.Now()

	_, err := clientAt(b.server.URL, &now).Lots(context.Background())

	assert.ErrorIs(t, err, ErrUnauthorized)
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	var followed atomic.Bool
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed.Store(true) }))
	t.Cleanup(elsewhere.Close)
	redirecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+lotsPath, http.StatusFound)
	}))
	t.Cleanup(redirecting.Close)
	now := time.Now()

	_, err := clientAt(redirecting.URL, &now).Lots(context.Background())

	assert.ErrorIs(t, err, ErrUnavailable)
	assert.False(t, followed.Load(), "the token must not travel to another address")
}

func TestAnUnreachableBridgeIsUnavailable(t *testing.T) {
	now := time.Now()

	_, err := clientAt("http://127.0.0.1:1", &now).Lots(context.Background())

	assert.ErrorIs(t, err, ErrUnavailable)
	assert.NotContains(t, err.Error(), syntheticToken)
}

func TestBrokenAnswersAreRefusedWithoutQuotingThem(t *testing.T) {
	answers := map[string]string{
		"not json":          `synthetic 12345 not json`,
		"no list":           `{"items":[]}`,
		"null list":         `{"lots":null}`,
		"no date":           `{"lots":[{"sats":1,"costCents":1,"taxFreeFrom":"2024-01-01"}]}`,
		"no satoshis":       `{"lots":[{"acquiredAt":"2023-01-02T12:00:00Z","sats":0,"costCents":1,"taxFreeFrom":"2024-01-01"}]}`,
		"too many satoshis": `{"lots":[{"acquiredAt":"2023-01-02T12:00:00Z","sats":2100000000000001,"costCents":1,"taxFreeFrom":"2024-01-01"}]}`,
		"negative cost":     `{"lots":[{"acquiredAt":"2023-01-02T12:00:00Z","sats":5,"costCents":-1,"taxFreeFrom":"2024-01-01"}]}`,
		"negative dollars":  `{"lots":[{"acquiredAt":"2023-01-02T12:00:00Z","sats":5,"costCents":1,"costUsdCents":-1,"taxFreeFrom":"2024-01-01"}]}`,
		"bad tax-free day":  `{"lots":[{"acquiredAt":"2023-01-02T12:00:00Z","sats":5,"costCents":1,"taxFreeFrom":"soon"}]}`,
		"too large":         `{"lots":[` + strings.Repeat(" ", maxResponseBytes) + `]}`,
	}
	for name, answer := range answers {
		t.Run(name, func(t *testing.T) {
			b := newBridge(t, answer)
			now := time.Now()

			_, err := clientAt(b.server.URL, &now).Lots(context.Background())

			require.ErrorIs(t, err, ErrInvalidResponse)
			assert.NotContains(t, err.Error(), "12345")
		})
	}
}

func TestAnEmptyListIsAnAnswer(t *testing.T) {
	b := newBridge(t, `{"lots":[]}`)
	now := time.Now()

	snapshot, err := clientAt(b.server.URL, &now).Lots(context.Background())

	require.NoError(t, err)
	assert.NotNil(t, snapshot.Lots)
	assert.Empty(t, snapshot.Lots)
}

func TestErrorsAreDistinct(t *testing.T) {
	assert.False(t, errors.Is(ErrUnauthorized, ErrUnavailable))
	assert.False(t, errors.Is(ErrInvalidResponse, ErrUnavailable))
}
