package handlers

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"backend/internal/market"
)

func TestStreamLimiterBoundsStreamsPerUser(t *testing.T) {
	limiter := newStreamLimiter()

	for range maxStreamsPerUser {
		assert.True(t, limiter.acquire("user-a"))
	}
	assert.False(t, limiter.acquire("user-a"), "one user cannot open unlimited streams")
	assert.True(t, limiter.acquire("user-b"), "other users keep their own budget")

	limiter.release("user-a")
	assert.True(t, limiter.acquire("user-a"))
}

func TestStreamLimiterBoundsStreamsInTotal(t *testing.T) {
	limiter := newStreamLimiter()
	for i := range maxStreamsTotal {
		assert.True(t, limiter.acquire(string(rune('A'+i%26))+string(rune('a'+i/26))))
	}

	assert.False(t, limiter.acquire("newcomer"))
}

func TestWriteMarketEventFormatsServerSentEvents(t *testing.T) {
	var out bytes.Buffer

	err := writeMarketEvent(&out, market.Event{Kind: market.EventStatus, Status: market.StatusReconnecting})

	assert.NoError(t, err)
	assert.Equal(t, "event: status\ndata: {\"state\":\"reconnecting\"}\n\n", out.String())
}

// endingTestFeed imitates a stock subscription whose key the provider refused.
type endingTestFeed struct {
	events chan market.Event
	done   chan struct{}
}

func (f endingTestFeed) Events() <-chan market.Event { return f.events }
func (f endingTestFeed) Done() <-chan struct{}       { return f.done }

func TestStreamEndsWhenItsFeedEnds(t *testing.T) {
	handler := &MarketHandler{}
	feed := endingTestFeed{events: make(chan market.Event), done: make(chan struct{})}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/market/stream", nil)
	finished := make(chan error, 1)

	close(feed.done)
	go func() {
		finished <- handler.pump(recorder, request, feed, passThrough, market.Event{Kind: market.EventStatus, Status: market.StatusLive})
	}()

	select {
	case err := <-finished:
		assert.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("the stream did not end with its feed")
	}
	assert.Contains(t, recorder.Body.String(), "event: status", "the browser reconnects after the retry time it was sent")
}
