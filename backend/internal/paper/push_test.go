package paper

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/push"
)

func TestFillsBecomePushMessagesWithTheirResult(t *testing.T) {
	at := time.Date(2026, 12, 2, 9, 30, 0, 0, time.UTC)

	opened := FillPushMessage(Fill{ID: "f1", Symbol: "ETHUSDT", Side: SideBuy, Quantity: 2, Price: 3000, Reason: ReasonOrder, CreatedAt: at})
	stopped := FillPushMessage(Fill{ID: "f2", Symbol: "ETHUSDT", Side: SideSell, Quantity: 2, Price: 2900, RealizedPnL: -200, Reason: ReasonStopLoss, CreatedAt: at})

	assert.Equal(t, push.Message{Topic: push.TopicOrders, Kind: push.KindFill, ID: "f1", Symbol: "ETHUSDT", Side: SideBuy, Quantity: 2, Price: 3000,
		Reason: ReasonOrder, At: at}, opened, "an opening fill has no result yet")
	require.NotNil(t, stopped.PnL)
	assert.InDelta(t, -200, *stopped.PnL, 1e-9)
	assert.Equal(t, ReasonStopLoss, stopped.Reason)
}

func TestRejectedOrdersBecomePushMessages(t *testing.T) {
	created := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	closed := created.Add(time.Hour)

	message := RejectedPushMessage(Order{ID: "o1", Symbol: "BTCUSDT", Side: SideBuy, Type: "limit", Quantity: 1, Reason: "insufficient_funds", CreatedAt: created, ClosedAt: &closed})

	assert.Equal(t, push.Message{Topic: push.TopicOrders, Kind: push.KindRejected, ID: "o1", Symbol: "BTCUSDT", Side: SideBuy, OrderType: "limit",
		Quantity: 1, Reason: "insufficient_funds", At: closed}, message)
}
