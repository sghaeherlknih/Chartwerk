package market

import (
	"context"
	"errors"
	"sync"
	"time"
)

// breaker is a circuit breaker for calls to the provider. After `threshold` consecutive failures
// it rejects calls for `cooldown`, so an outage does not pile up slow requests and the provider
// is not hammered while it recovers. A rate-limit response opens it for the time the provider
// asks for.
type breaker struct {
	mu        sync.Mutex
	failures  int
	threshold int
	cooldown  time.Duration
	openUntil time.Time
	now       func() time.Time
}

func newBreaker(threshold int, cooldown time.Duration) *breaker {
	return &breaker{threshold: threshold, cooldown: cooldown, now: time.Now}
}

// allow reports whether a call may be attempted now.
func (b *breaker) allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.now().Before(b.openUntil)
}

// success resets the failure count after a successful call.
func (b *breaker) success() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures = 0
}

// failure records a failed call and opens the breaker once the threshold is reached.
func (b *breaker) failure() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures++
	if b.failures >= b.threshold {
		b.openUntil = b.now().Add(b.cooldown)
		b.failures = 0
	}
}

// failed records a call that got no answer, unless its caller gave up on it: a cancelled context
// (a closed tab, a reload, a switched symbol) says nothing about the provider, and counting it would
// let a few impatient clients cut every user off the provider for the cooldown.
func (b *breaker) failed(ctx context.Context) {
	if errors.Is(ctx.Err(), context.Canceled) {
		return
	}
	b.failure()
}

// openFor rejects calls for d, e.g. when the provider asks the client to back off.
func (b *breaker) openFor(d time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	until := b.now().Add(d)
	if until.After(b.openUntil) {
		b.openUntil = until
	}
}
