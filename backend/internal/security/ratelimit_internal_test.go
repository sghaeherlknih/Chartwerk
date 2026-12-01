package security

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// newTestLimiter returns a limiter whose clock the test controls.
func newTestLimiter(limit int, window time.Duration, maxKeys int) (*RateLimiter, *time.Time) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	limiter := NewRateLimiter(limit, window, maxKeys)
	limiter.now = func() time.Time { return now }
	return limiter, &now
}

func TestRateLimiterAllowsUpToTheLimitPerWindow(t *testing.T) {
	limiter, _ := newTestLimiter(3, time.Minute, 100)

	for attempt := 1; attempt <= 3; attempt++ {
		allowed, _ := limiter.Allow("key")
		assert.True(t, allowed, "attempt %d", attempt)
	}
	allowed, retryAfter := limiter.Allow("key")

	assert.False(t, allowed)
	assert.Equal(t, time.Minute, retryAfter)
}

func TestRateLimiterReportsTheRemainingWait(t *testing.T) {
	limiter, now := newTestLimiter(1, time.Minute, 100)
	limiter.Allow("key")

	*now = now.Add(20 * time.Second)
	allowed, retryAfter := limiter.Allow("key")

	assert.False(t, allowed)
	assert.Equal(t, 40*time.Second, retryAfter)
}

func TestRateLimiterStartsAFreshWindowAfterExpiry(t *testing.T) {
	limiter, now := newTestLimiter(1, time.Minute, 100)
	limiter.Allow("key")

	*now = now.Add(time.Minute)
	allowed, _ := limiter.Allow("key")

	assert.True(t, allowed)
}

func TestRateLimiterKeepsKeysApart(t *testing.T) {
	limiter, _ := newTestLimiter(1, time.Minute, 100)
	limiter.Allow("first")

	allowed, _ := limiter.Allow("second")

	assert.True(t, allowed)
}

func TestRateLimiterResetClearsAKey(t *testing.T) {
	limiter, _ := newTestLimiter(1, time.Minute, 100)
	limiter.Allow("key")

	limiter.Reset("key")
	allowed, _ := limiter.Allow("key")

	assert.True(t, allowed)
}

func TestRateLimiterFailsClosedWhenTheTableIsFull(t *testing.T) {
	limiter, _ := newTestLimiter(5, time.Minute, 3)
	for i := range 3 {
		limiter.Allow(fmt.Sprintf("flood-%d", i))
	}

	allowed, retryAfter := limiter.Allow("newcomer")

	assert.False(t, allowed, "a flooded table must not hand out unlimited attempts")
	assert.Equal(t, time.Minute, retryAfter)
	assert.Len(t, limiter.windows, 3, "memory stays bounded")
}

func TestRateLimiterReclaimsExpiredEntriesWhenFull(t *testing.T) {
	limiter, now := newTestLimiter(5, time.Minute, 3)
	for i := range 3 {
		limiter.Allow(fmt.Sprintf("old-%d", i))
	}

	*now = now.Add(2 * time.Minute)
	allowed, _ := limiter.Allow("newcomer")

	assert.True(t, allowed)
	assert.Len(t, limiter.windows, 1)
}
