package alerts

import (
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/apierror"
	"backend/internal/market"
)

func fields(issues []apierror.FieldIssue) map[string]string {
	result := make(map[string]string, len(issues))
	for _, issue := range issues {
		result[issue.Field] = issue.Code
	}
	return result
}

func TestCreateInputAcceptsAValidAlert(t *testing.T) {
	input := CreateInput{Symbol: " btcusdt ", Condition: ConditionCrossingUp, Price: 65000.5, Frequency: FrequencyOnce, Message: "  Ausbruch  "}

	input.Normalize()

	assert.Equal(t, "BTCUSDT", input.Symbol)
	assert.Equal(t, "Ausbruch", input.Message)
	assert.Empty(t, input.Validate())
}

func TestCreateInputRejectsInvalidValues(t *testing.T) {
	input := CreateInput{Condition: "touching", Price: math.NaN(), Frequency: "hourly", Message: strings.Repeat("x", MaxMessageLength+1)}

	assert.Equal(t, map[string]string{
		"condition": "invalid_value",
		"price":     "invalid_value",
		"frequency": "invalid_value",
		"message":   "too_long",
	}, fields(input.Validate()))

	for _, price := range []float64{0, -1, 1e12, math.Inf(1)} {
		assert.Contains(t, fields(CreateInput{Condition: ConditionAbove, Price: price, Frequency: FrequencyOnce}.Validate()), "price", price)
	}
	assert.Equal(t, "invalid_value", fields(CreateInput{Condition: ConditionAbove, Price: 1, Frequency: FrequencyOnce, Message: "a\nb"}.Validate())["message"])
}

func TestUpdateInputChangesStatusLikeEditingAnAlert(t *testing.T) {
	yes, no := true, false
	price := 70000.0
	message := "  neu  "

	paused := UpdateInput{Active: &no}
	resumed := UpdateInput{Active: &yes}
	repriced := UpdateInput{Price: &price}
	renamed := UpdateInput{Message: &message}
	require.Empty(t, renamed.Validate())

	assert.Equal(t, StatusPaused, *paused.Changes().Status)
	assert.Equal(t, StatusActive, *resumed.Changes().Status)
	assert.Equal(t, StatusActive, *repriced.Changes().Status, "a new level re-arms the alert")
	assert.Nil(t, renamed.Changes().Status, "a new note keeps the status")
	assert.Equal(t, "neu", *renamed.Changes().Message)
	assert.Equal(t, StatusPaused, *(&UpdateInput{Price: &price, Active: &no}).Changes().Status)
}

func bar(minute int64, close, high, low float64) market.Candle {
	return market.Candle{Time: minute, Open: close, High: high, Low: low, Close: close}
}

func TestPriceTrackerReportsThePathBetweenUpdates(t *testing.T) {
	var tracker priceTracker

	_, hasPrev, current := tracker.advance(bar(60, 100, 101, 99))
	assert.False(t, hasPrev)
	assert.True(t, current)

	// Same minute, the high rose to 104 in between although the price is back at 100.5.
	segment, hasPrev, _ := tracker.advance(bar(60, 100.5, 104, 99))
	assert.True(t, hasPrev)
	assert.Equal(t, Segment{Prev: 100, Last: 100.5, Low: 100, High: 104}, segment)

	// Same minute, an old low (99) is not part of the new segment.
	segment, _, _ = tracker.advance(bar(60, 101, 104, 99))
	assert.Equal(t, Segment{Prev: 100.5, Last: 101, Low: 100.5, High: 101}, segment)

	// New minute: its whole range happened since the previous update.
	segment, _, _ = tracker.advance(bar(120, 102, 103, 97))
	assert.Equal(t, Segment{Prev: 101, Last: 102, Low: 97, High: 103}, segment)

	// A late update of an older minute is ignored.
	_, _, current = tracker.advance(bar(60, 50, 50, 50))
	assert.False(t, current)
}

func TestFiresForEachCondition(t *testing.T) {
	spikeUp := Segment{Prev: 99, Last: 99.5, Low: 99, High: 100.2}
	dropDown := Segment{Prev: 101, Last: 100.5, Low: 99.8, High: 101}
	flat := Segment{Prev: 101, Last: 101, Low: 101, High: 101}

	assert.True(t, Fires(ConditionCrossingUp, 100, spikeUp, true), "a spike through the level counts")
	assert.False(t, Fires(ConditionCrossingUp, 100, dropDown, true))
	assert.True(t, Fires(ConditionCrossingDown, 100, dropDown, true))
	assert.True(t, Fires(ConditionCrossing, 100, spikeUp, true))
	assert.True(t, Fires(ConditionCrossing, 100, dropDown, true))
	assert.False(t, Fires(ConditionCrossing, 100, flat, true))
	assert.False(t, Fires(ConditionCrossingUp, 100, spikeUp, false), "crossing needs a previous price")
	assert.True(t, Fires(ConditionAbove, 100, flat, false))
	assert.False(t, Fires(ConditionBelow, 100, flat, false))
	assert.False(t, Fires("unknown", 100, flat, true))
}

func TestBrokerDeliversOnlyToTheUsersListeners(t *testing.T) {
	broker := NewBroker()
	mine, unsubscribe := broker.Subscribe("alice")
	theirs, unsubscribeTheirs := broker.Subscribe("bob")
	defer unsubscribeTheirs()

	broker.Publish("alice", Notification{Event: Event{ID: "1"}})

	assert.Equal(t, "1", (<-mine).Event.ID)
	assert.Empty(t, theirs)

	unsubscribe()
	unsubscribe() // safe to call twice
	broker.Publish("alice", Notification{Event: Event{ID: "2"}})
	assert.Empty(t, mine)
}

func TestBrokerNeverBlocksOnASlowListener(t *testing.T) {
	broker := NewBroker()
	listener, unsubscribe := broker.Subscribe("alice")
	defer unsubscribe()

	for range notificationBuffer + 5 {
		broker.Publish("alice", Notification{})
	}

	assert.Len(t, listener, notificationBuffer)
}
