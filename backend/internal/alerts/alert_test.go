package alerts

import (
	"math"
	"strings"
	"testing"
	"time"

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

func TestCreateInputTakesTheLevelOfADerivativesFigureInPercent(t *testing.T) {
	input := CreateInput{Symbol: "btcusdt", Condition: ConditionBelow, Price: -0.01, Frequency: FrequencyOnce}
	input.Normalize()
	assert.Equal(t, MetricPrice, input.Metric, "absent means the price")
	assert.Contains(t, fields(input.Validate()), "price", "a price is above zero")

	for _, metric := range []string{MetricFunding, MetricOpenInterestChange1h, MetricOpenInterestChange4h, MetricOpenInterestChange24h} {
		for _, level := range []float64{-0.01, 0, 999.9, -999.9} {
			assert.Empty(t, CreateInput{Metric: metric, Condition: ConditionAbove, Price: level, Frequency: FrequencyOnce}.Validate(), metric, level)
		}
		for _, level := range []float64{1000, -1000, math.NaN(), math.Inf(-1)} {
			assert.Contains(t, fields(CreateInput{Metric: metric, Condition: ConditionAbove, Price: level, Frequency: FrequencyOnce}.Validate()), "price", metric, level)
		}
	}
	assert.Equal(t, "invalid_value", fields(CreateInput{Metric: "volume", Condition: ConditionAbove, Price: 1, Frequency: FrequencyOnce}.Validate())["metric"])
}

func TestUpdateInputChecksTheLevelForWhatTheAlertWatches(t *testing.T) {
	level := -5.0
	input := UpdateInput{Price: &level}

	assert.Empty(t, input.Validate(MetricOpenInterestChange1h))
	assert.Equal(t, "invalid_value", fields(input.Validate(MetricPrice))["price"])
}

func TestFigureOfReadsTheWatchedFigure(t *testing.T) {
	funding := 0.0125
	figures := market.DerivativesFigures{Funding: &funding, OpenInterestChange: map[time.Duration]float64{time.Hour: -5.5}}

	value, ok := FigureOf(figures, MetricFunding)
	assert.True(t, ok)
	assert.Equal(t, 0.0125, value)
	value, ok = FigureOf(figures, MetricOpenInterestChange1h)
	assert.True(t, ok)
	assert.Equal(t, -5.5, value)
	_, ok = FigureOf(figures, MetricOpenInterestChange24h)
	assert.False(t, ok, "no reading a day back")
	_, ok = FigureOf(market.DerivativesFigures{}, MetricFunding)
	assert.False(t, ok, "no venue reports funding")
	_, ok = FigureOf(figures, MetricPrice)
	assert.False(t, ok)
}

func TestUpdateInputChangesStatusLikeEditingAnAlert(t *testing.T) {
	yes, no := true, false
	price := 70000.0
	message := "  neu  "

	paused := UpdateInput{Active: &no}
	resumed := UpdateInput{Active: &yes}
	repriced := UpdateInput{Price: &price}
	renamed := UpdateInput{Message: &message}
	require.Empty(t, renamed.Validate(MetricPrice))

	assert.Equal(t, StatusPaused, *paused.Changes().Status)
	assert.Equal(t, StatusActive, *resumed.Changes().Status)
	assert.Equal(t, StatusActive, *repriced.Changes().Status, "a new level re-arms the alert")
	assert.Nil(t, renamed.Changes().Status, "a new note keeps the status")
	assert.Equal(t, "neu", *renamed.Changes().Message)
	assert.Equal(t, StatusPaused, *(&UpdateInput{Price: &price, Active: &no}).Changes().Status)
}

func TestFiresForEachCondition(t *testing.T) {
	spikeUp := market.Segment{Prev: 99, Last: 99.5, Low: 99, High: 100.2}
	dropDown := market.Segment{Prev: 101, Last: 100.5, Low: 99.8, High: 101}
	flat := market.Segment{Prev: 101, Last: 101, Low: 101, High: 101}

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
