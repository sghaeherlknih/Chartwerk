package alerts

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"backend/internal/push"
)

func TestFiredAlertsBecomeHighPriorityPushMessages(t *testing.T) {
	at := time.Date(2026, 12, 2, 9, 30, 0, 0, time.UTC)

	message := PushMessage(Event{ID: "e1", Symbol: "BTCUSDT", Condition: ConditionCrossing, Level: 65000, Price: 65010.5, Message: "Ausbruch", TriggeredAt: at})

	assert.Equal(t, push.Message{Topic: push.TopicAlerts, Kind: push.KindAlert, ID: "e1", Symbol: "BTCUSDT", Condition: ConditionCrossing,
		Level: 65000, Price: 65010.5, Text: "Ausbruch", At: at}, message)
}
