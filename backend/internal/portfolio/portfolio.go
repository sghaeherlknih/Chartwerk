// Package portfolio reads the owner's bitcoin purchases from BTCTracker, the owner's tax and
// holdings tool on the same server, so the BTC charts can mark them and show the gain or loss at
// the current price.
//
// BTCTracker serves them on a listener of its own that only a Docker network shared by the two
// backends reaches (README, "Brücke zu BTCTracker"). The request carries a bearer token and
// nothing else; the answer holds only the lots still held: when each was bought, how many
// satoshis, what they cost in euros and dollars, whether that is estimated, and from when they
// are free of tax.
//
// Data classification: the lots are Confidential (the owner's financial data). They are kept in
// memory only, never stored or logged.
package portfolio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	lotsPath = "/bridge/v1/lots"
	// Purchases change rarely; one read a minute is plenty and spares BTCTracker the work of
	// computing the holdings on every chart load.
	cacheTTL = time.Minute
	// An earlier answer is shown while BTCTracker is down, but not forever.
	maxStaleness = 24 * time.Hour
	// Thousands of lots stay far below; a larger answer is not BTCTracker's.
	maxResponseBytes = 4 << 20
	maxLots          = 20_000
	// All bitcoin that will ever exist, in satoshis.
	maxSats  = 21_000_000 * 100_000_000
	dayShape = "2006-01-02"
)

var (
	// ErrUnavailable means BTCTracker could not be reached or refused the request.
	ErrUnavailable = errors.New("portfolio: BTCTracker is unavailable")
	// ErrInvalidResponse means BTCTracker answered with something that is not a list of lots.
	ErrInvalidResponse = errors.New("portfolio: BTCTracker sent an invalid response")
	// ErrUnauthorized means BTCTracker refused the token: BTCTRACKER_TOKEN and BRIDGE_TOKEN differ.
	ErrUnauthorized = errors.New("portfolio: BTCTracker refused the token")
)

// Lot is one purchase that is still held.
type Lot struct {
	AcquiredAt time.Time `json:"acquiredAt"`
	Sats       int64     `json:"sats"`
	// CostCents is what the lot cost in euro cents, CostUSDCents in dollar cents at the dollar
	// rate of the day of purchase; null when BTCTracker knows no rate for that day.
	CostCents    int64  `json:"costCents"`
	CostUSDCents *int64 `json:"costUsdCents"`
	// Estimated is true when the date or the cost is assumed, not proven.
	Estimated bool `json:"estimated"`
	// TaxFreeFrom is the first day (YYYY-MM-DD) the lot is free of tax.
	TaxFreeFrom string `json:"taxFreeFrom"`
}

// Snapshot is the list of lots as BTCTracker gave it at FetchedAt. Stale is true when BTCTracker
// did not answer just now and an earlier answer is returned.
type Snapshot struct {
	Lots      []Lot
	FetchedAt time.Time
	Stale     bool
}

// Client reads the lots from BTCTracker's bridge and keeps the last answer for a minute.
type Client struct {
	baseURL string
	// Data classification: Confidential; sent only to baseURL, never logged.
	token string
	http  *http.Client
	now   func() time.Time

	// mu also serialises the reads, so concurrent chart loads cause one request.
	mu   sync.Mutex
	last *Snapshot
}

// New returns a client of the bridge at baseURL (e.g. http://btctracker-backend:3200). Every
// request is bounded by timeout. Redirects are not followed, so the token goes nowhere else.
func New(baseURL, token string, timeout time.Duration) *Client {
	return &Client{
		baseURL: baseURL,
		token:   token,
		http: &http.Client{
			Timeout: timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		now: time.Now,
	}
}

// Lots returns the lots still held, oldest first. When BTCTracker fails, the last answer of the
// past day is returned as stale together with the error; without one, only the error.
func (c *Client) Lots(ctx context.Context) (Snapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if c.last != nil && now.Sub(c.last.FetchedAt) < cacheTTL {
		return *c.last, nil
	}
	lots, err := c.fetch(ctx)
	if err != nil {
		if c.last != nil && now.Sub(c.last.FetchedAt) < maxStaleness {
			stale := *c.last
			stale.Stale = true
			return stale, err
		}
		return Snapshot{}, err
	}
	c.last = &Snapshot{Lots: lots, FetchedAt: now}
	return *c.last, nil
}

func (c *Client) fetch(ctx context.Context) ([]Lot, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+lotsPath, nil)
	if err != nil {
		return nil, fmt.Errorf("build bridge request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+c.token)
	response, err := c.http.Do(request)
	if err != nil {
		// The error names the address, never the token (it is a header).
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer func() { _ = response.Body.Close() }()
	switch {
	case response.StatusCode == http.StatusUnauthorized:
		return nil, ErrUnauthorized
	case response.StatusCode != http.StatusOK:
		// The body is not read: it is BTCTracker's, and the status says enough.
		return nil, fmt.Errorf("%w: status %d", ErrUnavailable, response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read body: %v", ErrUnavailable, err)
	}
	if len(body) > maxResponseBytes {
		return nil, fmt.Errorf("%w: more than %d bytes", ErrInvalidResponse, maxResponseBytes)
	}
	var answer struct {
		Lots *[]Lot `json:"lots"`
	}
	if err := json.Unmarshal(body, &answer); err != nil || answer.Lots == nil {
		// The decoder's message could quote the body, which holds amounts.
		return nil, fmt.Errorf("%w: not a list of lots", ErrInvalidResponse)
	}
	lots := *answer.Lots
	if len(lots) > maxLots {
		return nil, fmt.Errorf("%w: more than %d lots", ErrInvalidResponse, maxLots)
	}
	for i, lot := range lots {
		if !valid(lot) {
			return nil, fmt.Errorf("%w: lot %d is out of range", ErrInvalidResponse, i+1)
		}
		lots[i].AcquiredAt = lot.AcquiredAt.UTC()
	}
	return lots, nil
}

// valid checks the ranges of one lot, so a broken answer cannot draw nonsense into the charts.
func valid(lot Lot) bool {
	if lot.AcquiredAt.IsZero() || lot.Sats <= 0 || lot.Sats > maxSats || lot.CostCents < 0 {
		return false
	}
	if lot.CostUSDCents != nil && *lot.CostUSDCents < 0 {
		return false
	}
	_, err := time.Parse(dayShape, lot.TaxFreeFrom)
	return err == nil
}
