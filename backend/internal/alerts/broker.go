package alerts

import "sync"

// Notification tells an open app that one of its user's alerts fired.
type Notification struct {
	Event Event `json:"event"`
	Alert Alert `json:"alert"`
}

// notificationBuffer bounds the notifications waiting for one slow listener; further ones are
// dropped (the app reloads the log when it reconnects).
const notificationBuffer = 16

// Broker delivers notifications to the open apps (live streams) of a user.
type Broker struct {
	mu        sync.Mutex
	listeners map[string]map[chan Notification]struct{}
}

// NewBroker returns an empty broker.
func NewBroker() *Broker {
	return &Broker{listeners: make(map[string]map[chan Notification]struct{})}
}

// Subscribe registers a listener for a user. Call the returned function to unsubscribe.
func (b *Broker) Subscribe(userID string) (<-chan Notification, func()) {
	listener := make(chan Notification, notificationBuffer)
	b.mu.Lock()
	if b.listeners[userID] == nil {
		b.listeners[userID] = make(map[chan Notification]struct{})
	}
	b.listeners[userID][listener] = struct{}{}
	b.mu.Unlock()
	var once sync.Once
	return listener, func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			delete(b.listeners[userID], listener)
			if len(b.listeners[userID]) == 0 {
				delete(b.listeners, userID)
			}
		})
	}
}

// Publish hands a notification to every listener of the user without blocking.
func (b *Broker) Publish(userID string, notification Notification) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for listener := range b.listeners[userID] {
		select {
		case listener <- notification:
		default:
		}
	}
}
