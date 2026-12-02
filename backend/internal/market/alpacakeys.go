package market

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

// The stock provider's keys form a pool. Each request goes to the key with the most requests left
// in its current minute, so the load of a few heavy users spreads over all keys, and a key its
// owner also uses elsewhere (the provider reports what is left in every answer) is spared. A key
// the provider rate limits waits until its minute ends; a key it refuses is skipped for
// alpacaKeyRejectedPause. Either way the request moves on to the next key.
const (
	// alpacaDefaultRateLimit is the free plan's limit per key, assumed until the provider's
	// X-RateLimit-Limit header says otherwise (a paid plan allows more).
	alpacaDefaultRateLimit = 200
	alpacaMaxRateLimit     = 100000
	alpacaRateWindow       = time.Minute
	// alpacaRateWait is the longest a request waits while every key has used up its minute.
	alpacaRateWait         = 5 * time.Second
	alpacaKeyRejectedPause = 10 * time.Minute

	eventStockKeyRejected    = "market.stock_key_rejected"
	eventStockKeyRateLimited = "market.stock_key_rate_limited"
)

// errRateLimited means the provider (or the pool's own count) has no requests left for now
// (wrapped in ErrUnavailable).
var errRateLimited = errors.New("rate limited")

// alpacaKey is one key of the pool with what is known about its current minute. The fields after
// credentials are guarded by the client's keysMu.
// Data classification: credentials are Confidential; logs name a key by its slot only.
type alpacaKey struct {
	// slot is the key's position in the configuration, starting at 1.
	slot        int
	credentials Credentials

	limit     int
	remaining int
	resetAt   time.Time
	// blockedUntil and blockReason (errRateLimited or errCredentialsRejected) say how long the key
	// is skipped and why.
	blockedUntil time.Time
	blockReason  error
}

func newAlpacaKeys(credentials []Credentials) []*alpacaKey {
	keys := make([]*alpacaKey, 0, len(credentials))
	for i, credential := range credentials {
		keys = append(keys, &alpacaKey{slot: i + 1, credentials: credential, limit: alpacaDefaultRateLimit})
	}
	return keys
}

// reserve returns the key for the next request (see pick), skipping the keys in tried. While
// every usable key has used up its minute it waits for the first to start a new one, at most
// c.rateWait.
func (c *alpacaClient) reserve(ctx context.Context, tried map[*alpacaKey]bool) (*alpacaKey, error) {
	deadline := c.now().Add(c.rateWait)
	for {
		now := c.now()
		key, wake, err := c.pick(now, tried)
		switch {
		case key != nil:
			return key, nil
		case err != nil:
			return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
		case wake.After(deadline):
			return nil, fmt.Errorf("%w: %w", ErrUnavailable, errRateLimited)
		}
		timer := time.NewTimer(wake.Sub(now))
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, fmt.Errorf("%w: %w", ErrUnavailable, ctx.Err())
		case <-timer.C:
		}
	}
}

// pick takes one request off the usable key with the most requests left in its minute. Without
// such a key it returns when the first key may be used again, or errCredentialsRejected when none
// will be soon (all refused or tried).
func (c *alpacaClient) pick(now time.Time, tried map[*alpacaKey]bool) (*alpacaKey, time.Time, error) {
	c.keysMu.Lock()
	defer c.keysMu.Unlock()
	var best *alpacaKey
	var wake time.Time
	earliest := func(t time.Time) {
		if wake.IsZero() || t.Before(wake) {
			wake = t
		}
	}
	for _, key := range c.keys {
		switch {
		case tried[key]:
		case now.Before(key.blockedUntil):
			if errors.Is(key.blockReason, errRateLimited) {
				earliest(key.blockedUntil)
			}
		default:
			if !now.Before(key.resetAt) {
				key.remaining, key.resetAt = key.limit, now.Add(alpacaRateWindow)
			}
			if key.remaining <= 0 {
				earliest(key.resetAt)
			} else if best == nil || key.remaining > best.remaining {
				best = key
			}
		}
	}
	switch {
	case best != nil:
		best.remaining--
		return best, time.Time{}, nil
	case !wake.IsZero():
		return nil, wake, nil
	default:
		return nil, time.Time{}, errCredentialsRejected
	}
}

// observe takes the provider's count of the key's minute from the rate limit headers. Answers of
// the same minute that arrive out of order never raise what is left.
func (c *alpacaClient) observe(key *alpacaKey, header http.Header) {
	limit, limitErr := strconv.Atoi(header.Get("X-RateLimit-Limit"))
	remaining, remainingErr := strconv.Atoi(header.Get("X-RateLimit-Remaining"))
	reset, resetErr := strconv.ParseInt(header.Get("X-RateLimit-Reset"), 10, 64)
	if limitErr != nil || remainingErr != nil || resetErr != nil || limit <= 0 || limit > alpacaMaxRateLimit || remaining < 0 {
		return
	}
	now := c.now()
	resetAt := time.Unix(reset, 0)
	if !resetAt.After(now) || resetAt.Sub(now) > 2*alpacaRateWindow {
		return
	}
	c.keysMu.Lock()
	defer c.keysMu.Unlock()
	remaining = min(remaining, limit)
	if resetAt.Equal(key.resetAt) {
		remaining = min(remaining, key.remaining)
	}
	key.limit, key.remaining, key.resetAt = limit, remaining, resetAt
}

// block skips the key for d. The first block of a period is logged with the key's slot.
func (c *alpacaClient) block(ctx context.Context, key *alpacaKey, d time.Duration, reason error, status int) {
	now := c.now()
	c.keysMu.Lock()
	first := !now.Before(key.blockedUntil)
	if until := now.Add(d); until.After(key.blockedUntil) {
		key.blockedUntil = until
	}
	key.blockReason, key.remaining = reason, 0
	c.keysMu.Unlock()
	if !first {
		return
	}
	attrs := []slog.Attr{slog.Int("key_slot", key.slot), slog.Int("status", status), slog.Duration("pause", d)}
	switch {
	case errors.Is(reason, errRateLimited):
		c.logger.Info(ctx, eventStockKeyRateLimited, "stock provider key is rate limited; the other keys take over", attrs...)
	case c.logRejects:
		c.logger.Warn(ctx, eventStockKeyRejected, "stock provider refused a key; check it in ALPACA_KEY_ID or ALPACA_EXTRA_KEYS", attrs...)
	default:
		// The trading API hosts refuse the keys of the other kind (paper or live) by design.
		c.logger.Debug(ctx, eventStockKeyRejected, "trading API host refused a key", attrs...)
	}
}
