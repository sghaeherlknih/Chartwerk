package security

import (
	"sync"
	"time"
)

// RateLimiter allows at most `limit` events per key within a fixed time window.
//
// It protects the sign-in routes against brute force (security.md). Memory is bounded: at most
// maxKeys keys are tracked. When the table is full even after dropping expired windows, new keys
// are refused (fail closed) - per the priority order, an attacker flooding the table must not
// gain unlimited attempts, even if legitimate users are briefly limited as well.
type RateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	maxKeys int
	now     func() time.Time
	windows map[string]*rateWindow
}

type rateWindow struct {
	startedAt time.Time
	count     int
}

// NewRateLimiter returns a limiter allowing `limit` events per key and window.
func NewRateLimiter(limit int, window time.Duration, maxKeys int) *RateLimiter {
	return &RateLimiter{
		limit:   limit,
		window:  window,
		maxKeys: maxKeys,
		now:     time.Now,
		windows: make(map[string]*rateWindow),
	}
}

// Allow records one event for key. It returns whether the event is allowed and, if not, how long
// the caller should wait before trying again.
func (l *RateLimiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	current, tracked := l.windows[key]
	if tracked && now.Sub(current.startedAt) >= l.window {
		current.startedAt, current.count = now, 0
	}
	if !tracked {
		if !l.makeRoom(now) {
			return false, l.window
		}
		current = &rateWindow{startedAt: now}
		l.windows[key] = current
	}
	if current.count >= l.limit {
		return false, current.startedAt.Add(l.window).Sub(now)
	}
	current.count++
	return true, 0
}

// Reset forgets the events recorded for key, for example after a successful sign-in.
func (l *RateLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.windows, key)
}

// makeRoom drops expired windows when the table is full and reports whether a new key fits.
// Callers must hold l.mu.
func (l *RateLimiter) makeRoom(now time.Time) bool {
	if len(l.windows) < l.maxKeys {
		return true
	}
	for key, window := range l.windows {
		if now.Sub(window.startedAt) >= l.window {
			delete(l.windows, key)
		}
	}
	return len(l.windows) < l.maxKeys
}
