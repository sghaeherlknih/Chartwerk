package market

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestTTLCacheExpiresEntries(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cache := newTTLCache[int](time.Second, 10)
	cache.now = func() time.Time { return now }

	cache.set("a", 1)
	value, ok := cache.get("a")
	assert.True(t, ok)
	assert.Equal(t, 1, value)

	now = now.Add(time.Second)
	_, ok = cache.get("a")
	assert.False(t, ok)
}

func TestTTLCacheStaysBounded(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cache := newTTLCache[int](time.Minute, 3)
	cache.now = func() time.Time { return now }

	for i := range 10 {
		now = now.Add(time.Millisecond)
		cache.set(fmt.Sprintf("key-%d", i), i)
	}

	assert.Len(t, cache.entries, 3)
	_, newestKept := cache.get("key-9")
	_, oldestKept := cache.get("key-0")
	assert.True(t, newestKept)
	assert.False(t, oldestKept, "the entry closest to expiry is evicted first")
}

func TestBreakerOpensAfterTheThresholdAndRecovers(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b := newBreaker(2, time.Minute)
	b.now = func() time.Time { return now }

	b.failure()
	assert.True(t, b.allow())
	b.failure()
	assert.False(t, b.allow())

	now = now.Add(time.Minute)
	assert.True(t, b.allow())
	b.failure()
	b.success()
	b.failure()
	assert.True(t, b.allow(), "a success resets the failure count")
}

func TestBreakerOpenForKeepsTheLongerPause(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b := newBreaker(5, time.Minute)
	b.now = func() time.Time { return now }

	b.openFor(2 * time.Minute)
	b.openFor(10 * time.Second)

	now = now.Add(time.Minute)
	assert.False(t, b.allow())
	now = now.Add(time.Minute)
	assert.True(t, b.allow())
}

func TestRetryAfter(t *testing.T) {
	assert.Equal(t, 30*time.Second, retryAfter("30"))
	assert.Equal(t, defaultRateLimitWait, retryAfter(""))
	assert.Equal(t, defaultRateLimitWait, retryAfter("soon"))
	assert.Equal(t, defaultRateLimitWait, retryAfter("-5"))
}
