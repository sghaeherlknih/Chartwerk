package push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/logging"
)

type fakeRepo struct {
	mu        sync.Mutex
	targets   []Target
	topics    []Topic
	delivered []string
	failed    []string
	removed   []string
	failNow   bool
}

func (r *fakeRepo) Targets(_ context.Context, _ string, topic Topic, id string) ([]Target, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.topics = append(r.topics, topic)
	if id == "" {
		return r.targets, nil
	}
	for _, target := range r.targets {
		if target.ID == id {
			return []Target{target}, nil
		}
	}
	return nil, nil
}

func (r *fakeRepo) Delivered(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.delivered = append(r.delivered, id)
	return nil
}

func (r *fakeRepo) Failed(_ context.Context, id string, _ int) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failed = append(r.failed, id)
	return r.failNow, nil
}

func (r *fakeRepo) Remove(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.removed = append(r.removed, id)
	return nil
}

// fakeDeliverer answers per endpoint and remembers the payloads.
type fakeDeliverer struct {
	mu       sync.Mutex
	results  map[string]Result
	payloads [][]byte
	urgency  []string
	sent     chan struct{}
}

func (d *fakeDeliverer) Send(_ context.Context, sub Subscription, payload []byte, urgency string) (Result, int, error) {
	d.mu.Lock()
	d.payloads = append(d.payloads, payload)
	d.urgency = append(d.urgency, urgency)
	result := d.results[sub.Endpoint]
	d.mu.Unlock()
	if d.sent != nil {
		d.sent <- struct{}{}
	}
	if result == Failed {
		return Failed, 500, errors.New("push service answered 500")
	}
	return result, 201, nil
}

func newTestService(repo *fakeRepo, sender *fakeDeliverer) (*Service, *bytes.Buffer) {
	logs := &bytes.Buffer{}
	return newService(repo, sender, "public", logging.New(logs, slog.LevelDebug)), logs
}

func target(id string) Target {
	return Target{ID: id, Subscription: Subscription{Endpoint: "https://fcm.googleapis.com/fcm/send/" + id}}
}

func TestDeliveryResultsUpdateTheSubscriptions(t *testing.T) {
	repo := &fakeRepo{targets: []Target{target("ok"), target("gone"), target("broken")}}
	sender := &fakeDeliverer{results: map[string]Result{
		target("ok").Endpoint: Delivered, target("gone").Endpoint: Gone, target("broken").Endpoint: Failed,
	}}
	service, logs := newTestService(repo, sender)

	summary, err := service.deliver(context.Background(), "user", Message{Topic: TopicAlerts, Kind: KindAlert, Symbol: "BTCUSDT"}, "")

	require.NoError(t, err)
	assert.Equal(t, Summary{Delivered: 1, Failed: 1, Removed: 1}, summary)
	assert.Equal(t, []string{"ok"}, repo.delivered)
	assert.Equal(t, []string{"gone"}, repo.removed)
	assert.Equal(t, []string{"broken"}, repo.failed)
	assert.Equal(t, []string{UrgencyHigh, UrgencyHigh, UrgencyHigh}, sender.urgency)
	assert.Contains(t, logs.String(), "fcm.googleapis.com")
	assert.NotContains(t, logs.String(), "/fcm/send/", "the endpoint token is never logged")
}

func TestRepeatedFailuresCountAsRemoved(t *testing.T) {
	repo := &fakeRepo{targets: []Target{target("broken")}, failNow: true}
	service, _ := newTestService(repo, &fakeDeliverer{results: map[string]Result{target("broken").Endpoint: Failed}})

	summary, err := service.deliver(context.Background(), "user", Message{Topic: TopicOrders, Kind: KindRejected}, "")

	require.NoError(t, err)
	assert.Equal(t, Summary{Failed: 1, Removed: 1}, summary)
}

func TestTestMessagesReachOneOrAllDevices(t *testing.T) {
	repo := &fakeRepo{targets: []Target{target("a"), target("b")}}
	sender := &fakeDeliverer{results: map[string]Result{}}
	service, _ := newTestService(repo, sender)

	all, err := service.SendTest(context.Background(), "user", "")
	require.NoError(t, err)
	one, err := service.SendTest(context.Background(), "user", "b")
	require.NoError(t, err)
	_, err = service.SendTest(context.Background(), "user", "missing")

	assert.Equal(t, 2, all.Delivered)
	assert.Equal(t, 1, one.Delivered)
	assert.ErrorIs(t, err, ErrUnknownSubscription)
	assert.Equal(t, []Topic{TopicTest, TopicTest, TopicTest}, repo.topics)
	assert.Equal(t, []string{UrgencyNormal, UrgencyNormal, UrgencyNormal}, sender.urgency)
}

func TestLongNotesAreShortenedToFitOneRecord(t *testing.T) {
	message := Message{Kind: KindAlert, Symbol: "BTCUSDT", Text: strings.Repeat("Ä", 3000), At: time.Unix(0, 0)}

	payload, err := message.payload()

	require.NoError(t, err)
	assert.LessOrEqual(t, len(payload), MaxPayload)
	var decoded Message
	require.NoError(t, json.Unmarshal(payload, &decoded))
	assert.True(t, utf8.ValidString(decoded.Text))
	assert.True(t, strings.HasSuffix(decoded.Text, "…"))
	assert.Equal(t, "BTCUSDT", decoded.Symbol)
}

func TestQueuedMessagesAreDeliveredInTheBackground(t *testing.T) {
	repo := &fakeRepo{targets: []Target{target("a")}}
	sender := &fakeDeliverer{results: map[string]Result{}, sent: make(chan struct{}, 1)}
	service, _ := newTestService(repo, sender)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { service.Run(ctx); close(done) }()

	pnl := 0.0
	service.Notify("user", Message{Topic: TopicOrders, Kind: KindFill, Symbol: "ETHUSDT", PnL: &pnl})

	select {
	case <-sender.sent:
	case <-time.After(5 * time.Second):
		t.Fatal("message was not delivered")
	}
	cancel()
	<-done
	assert.Contains(t, string(sender.payloads[0]), `"pnl":0`, "a break-even result is still shown")
	assert.Contains(t, string(sender.payloads[0]), `"at":`)
}

func TestAFullQueueDropsInsteadOfBlocking(t *testing.T) {
	service, logs := newTestService(&fakeRepo{}, &fakeDeliverer{})
	for range queueSize + 1 {
		service.Notify("user", Message{Topic: TopicAlerts, Kind: KindAlert})
	}
	assert.Contains(t, logs.String(), eventQueueFull)
}

func TestANilServiceDoesNothing(t *testing.T) {
	var service *Service
	service.Notify("user", Message{Kind: KindAlert})
	service.Run(context.Background())
	assert.Empty(t, service.PublicKey())
	_, err := service.SendTest(context.Background(), "user", "")
	assert.Error(t, err)
}
