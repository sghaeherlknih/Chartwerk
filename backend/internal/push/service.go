// Package push sends Web Push notifications (RFC 8030, 8291, 8292) to the phones and browsers a
// user registered, so fired alerts and executed paper orders arrive while Chartwerk is closed.
//
// Messages are encrypted for each browser; the push services of Google, Apple, Mozilla and
// Microsoft only relay ciphertext. The backend does not localize: the service worker turns the
// message fields into text in the user's language.
package push

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"backend/internal/logging"
)

// Topics decide which devices receive a message: each device chooses alerts and orders.
type Topic string

const (
	TopicAlerts Topic = "alerts"
	TopicOrders Topic = "orders"
	// TopicTest reaches every device regardless of its choices.
	TopicTest Topic = "test"
)

// Message kinds, read by the service worker.
const (
	KindAlert    = "alert"
	KindFill     = "fill"
	KindRejected = "rejected"
	KindTest     = "test"
)

// Service tuning.
const (
	queueSize = 512
	workers   = 4
	// RemoveAfterFailures deletes a subscription after this many failed deliveries in a row
	// (a device that was wiped or a push service that keeps refusing).
	RemoveAfterFailures = 20
	// MaxTargets bounds the devices one message goes to; registration allows fewer.
	MaxTargets = 20
	jobTimeout = time.Minute

	eventQueueFull     = "push.queue_full"
	eventDeliveryError = "push.delivery_failed"
	eventSubscriptions = "push.subscriptions_failed"
	eventRemoved       = "push.subscription_removed"
)

// Message is what the service worker receives (JSON). Text is user content (an alert's note).
type Message struct {
	Topic     Topic     `json:"-"`
	Kind      string    `json:"kind"`
	ID        string    `json:"id,omitempty"`
	Symbol    string    `json:"symbol,omitempty"`
	Metric    string    `json:"metric,omitempty"`
	Condition string    `json:"condition,omitempty"`
	Level     float64   `json:"level,omitempty"`
	Price     float64   `json:"price,omitempty"`
	Side      string    `json:"side,omitempty"`
	OrderType string    `json:"orderType,omitempty"`
	Quantity  float64   `json:"quantity,omitempty"`
	PnL       *float64  `json:"pnl,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	Text      string    `json:"text,omitempty"`
	At        time.Time `json:"at"`
}

// ellipsis marks a shortened note.
const ellipsis = "…"

// urgency wakes phones immediately for alerts and fills.
func (m Message) urgency() string {
	if m.Kind == KindAlert || m.Kind == KindFill {
		return UrgencyHigh
	}
	return UrgencyNormal
}

// payload encodes the message, shortening the note when it would not fit one push record.
func (m Message) payload() ([]byte, error) {
	for {
		data, err := json.Marshal(m)
		if err != nil {
			return nil, err
		}
		if len(data) <= MaxPayload {
			return data, nil
		}
		if m.Text == "" {
			return nil, errPayloadTooLarge
		}
		runes := []rune(strings.TrimSuffix(m.Text, ellipsis))
		if len(runes) < 2 {
			m.Text = ""
			continue
		}
		m.Text = string(runes[:len(runes)*3/4]) + ellipsis
	}
}

// Target is one registered device.
type Target struct {
	ID string
	Subscription
}

// Repository is the storage the service needs.
type Repository interface {
	// Targets returns the user's devices that want topic (all when subscriptionID is set and
	// matches, which is used for test messages). Disabled users have none.
	Targets(ctx context.Context, userID string, topic Topic, subscriptionID string) ([]Target, error)
	Delivered(ctx context.Context, subscriptionID string) error
	// Failed counts a failed delivery and deletes the subscription once it failed too often;
	// it reports whether the subscription was deleted.
	Failed(ctx context.Context, subscriptionID string, removeAfter int) (bool, error)
	Remove(ctx context.Context, subscriptionID string) error
}

type deliverer interface {
	Send(ctx context.Context, sub Subscription, payload []byte, urgency string) (Result, int, error)
}

// Summary counts what happened to one message.
type Summary struct {
	Delivered int `json:"delivered"`
	Failed    int `json:"failed"`
	Removed   int `json:"removed"`
}

type job struct {
	userID  string
	message Message
}

// Service queues notifications and delivers them in the background. A nil *Service is valid and
// does nothing, which is how the backend runs when push is not configured.
type Service struct {
	repo      Repository
	sender    deliverer
	logger    *logging.Logger
	queue     chan job
	now       func() time.Time
	publicKey string
}

// NewService returns a service that signs with keys and names subject as the contact.
func NewService(repo Repository, keys *Keys, subject string, logger *logging.Logger) *Service {
	return newService(repo, NewSender(keys, subject), keys.PublicKey, logger)
}

func newService(repo Repository, sender deliverer, publicKey string, logger *logging.Logger) *Service {
	return &Service{repo: repo, sender: sender, logger: logger, queue: make(chan job, queueSize), now: time.Now, publicKey: publicKey}
}

// PublicKey is the VAPID key browsers subscribe with; "" when push is off.
func (s *Service) PublicKey() string {
	if s == nil {
		return ""
	}
	return s.publicKey
}

// Notify queues message for the user's devices without blocking. When the queue is full the
// message is dropped: the app still shows it in its log.
func (s *Service) Notify(userID string, message Message) {
	if s == nil {
		return
	}
	if message.At.IsZero() {
		message.At = s.now()
	}
	select {
	case s.queue <- job{userID: userID, message: message}:
	default:
		s.logger.Warn(context.Background(), eventQueueFull, "push queue is full; notification dropped", slog.String("kind", message.Kind))
	}
}

// Run delivers queued messages until ctx ends.
func (s *Service) Run(ctx context.Context) {
	if s == nil {
		return
	}
	done := make(chan struct{})
	for range workers {
		go func() {
			defer func() { done <- struct{}{} }()
			for {
				select {
				case <-ctx.Done():
					return
				case next := <-s.queue:
					jobCtx, cancel := context.WithTimeout(ctx, jobTimeout)
					if _, err := s.deliver(jobCtx, next.userID, next.message, ""); err != nil && ctx.Err() == nil {
						s.logger.Warn(jobCtx, eventSubscriptions, "push devices could not be loaded", slog.String("error", err.Error()))
					}
					cancel()
				}
			}
		}()
	}
	for range workers {
		<-done
	}
}

// ErrUnknownSubscription means the test target is not one of the user's devices.
var ErrUnknownSubscription = errors.New("unknown push subscription")

// SendTest delivers a test message right away, to one device or to all of the user's devices.
func (s *Service) SendTest(ctx context.Context, userID, subscriptionID string) (Summary, error) {
	if s == nil {
		return Summary{}, errors.New("push is not configured")
	}
	summary, err := s.deliver(ctx, userID, Message{Topic: TopicTest, Kind: KindTest, At: s.now()}, subscriptionID)
	if err != nil {
		return Summary{}, err
	}
	return summary, nil
}

func (s *Service) deliver(ctx context.Context, userID string, message Message, subscriptionID string) (Summary, error) {
	targets, err := s.repo.Targets(ctx, userID, message.Topic, subscriptionID)
	if err != nil {
		return Summary{}, err
	}
	if subscriptionID != "" && len(targets) == 0 {
		return Summary{}, ErrUnknownSubscription
	}
	if len(targets) == 0 {
		return Summary{}, nil
	}
	payload, err := message.payload()
	if err != nil {
		return Summary{}, fmt.Errorf("encode push message: %w", err)
	}
	var summary Summary
	for _, target := range targets {
		result, status, sendErr := s.sender.Send(ctx, target.Subscription, payload, message.urgency())
		switch result {
		case Delivered:
			summary.Delivered++
			s.record(ctx, s.repo.Delivered(ctx, target.ID))
		case Gone:
			summary.Removed++
			s.logger.Info(ctx, eventRemoved, "push subscription expired and was removed", slog.String("service", serviceHost(target.Endpoint)), slog.Int("status", status))
			s.record(ctx, s.repo.Remove(ctx, target.ID))
		default:
			summary.Failed++
			s.logger.Warn(ctx, eventDeliveryError, "push message was not delivered",
				slog.String("service", serviceHost(target.Endpoint)), slog.Int("status", status), slog.String("error", errorText(sendErr)))
			removed, err := s.repo.Failed(ctx, target.ID, RemoveAfterFailures)
			s.record(ctx, err)
			if removed {
				summary.Removed++
			}
		}
	}
	return summary, nil
}

func (s *Service) record(ctx context.Context, err error) {
	if err != nil && ctx.Err() == nil {
		s.logger.Warn(ctx, eventSubscriptions, "push subscription state could not be saved", slog.String("error", err.Error()))
	}
}

// serviceHost names the push service for logs; the endpoint path is a secret token.
func serviceHost(endpoint string) string {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return "unknown"
	}
	return parsed.Hostname()
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
