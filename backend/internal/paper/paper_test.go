package paper

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"

	"backend/internal/market"
)

func ptr(value float64) *float64 { return &value }

func near(t *testing.T, want, got float64) {
	t.Helper()
	assert.InDelta(t, want, got, 1e-9)
}

func TestApplyFillOpensAndExtendsAPosition(t *testing.T) {
	opened := ApplyFill(Holding{}, 2, 100)
	assert.Equal(t, Holding{Quantity: 2, AvgPrice: 100}, opened.Holding)
	near(t, -200.2, opened.CashDelta) // value plus 0.1 % fee
	near(t, 0.2, opened.Fee)
	assert.Zero(t, opened.Realized)

	extended := ApplyFill(opened.Holding, 2, 110)
	assert.Equal(t, Holding{Quantity: 4, AvgPrice: 105}, extended.Holding)
}

func TestApplyFillRealisesProfitWhenReducingAndClosing(t *testing.T) {
	position := Holding{Quantity: 4, AvgPrice: 105}

	reduced := ApplyFill(position, -1, 115)
	assert.Equal(t, Holding{Quantity: 3, AvgPrice: 105}, reduced.Holding)
	near(t, 10, reduced.Realized)
	near(t, 115-0.115, reduced.CashDelta)

	closed := ApplyFill(reduced.Holding, -3, 100)
	assert.Equal(t, Holding{}, closed.Holding)
	near(t, -15, closed.Realized)
	assert.False(t, closed.Flipped)
}

func TestApplyFillFlipsAndHandlesShorts(t *testing.T) {
	flipped := ApplyFill(Holding{Quantity: 1, AvgPrice: 100}, -3, 90)
	assert.True(t, flipped.Flipped)
	assert.Equal(t, Holding{Quantity: -2, AvgPrice: 90}, flipped.Holding)
	near(t, -10, flipped.Realized)

	covered := ApplyFill(flipped.Holding, 2, 80)
	assert.Equal(t, Holding{}, covered.Holding)
	near(t, 20, covered.Realized) // a short gains when the price falls
}

func TestOrdersAreMarketableOrTriggeredAtTheirPrice(t *testing.T) {
	assert.True(t, Marketable(SideBuy, TypeMarket, nil, nil, 100))
	assert.True(t, Marketable(SideBuy, TypeLimit, ptr(101), nil, 100))
	assert.False(t, Marketable(SideBuy, TypeLimit, ptr(99), nil, 100))
	assert.True(t, Marketable(SideSell, TypeLimit, ptr(99), nil, 100))
	assert.True(t, Marketable(SideBuy, TypeStop, nil, ptr(99), 100))
	assert.False(t, Marketable(SideSell, TypeStop, nil, ptr(99), 100))

	dip := market.Segment{Prev: 100, Last: 100.5, Low: 98.5, High: 100.5}
	price, hit := Triggered(SideBuy, TypeLimit, ptr(99), nil, dip)
	assert.True(t, hit)
	assert.Equal(t, 99.0, price)
	_, hit = Triggered(SideSell, TypeLimit, ptr(101), nil, dip)
	assert.False(t, hit)
	price, hit = Triggered(SideSell, TypeStop, nil, ptr(99), dip)
	assert.True(t, hit)
	assert.Equal(t, 99.0, price)
	_, hit = Triggered(SideBuy, TypeStop, nil, ptr(101), dip)
	assert.False(t, hit)
}

func TestBracketExitAssumesTheStopLossFirst(t *testing.T) {
	wide := market.Segment{Prev: 100, Last: 100, Low: 94, High: 106}

	price, reason, hit := BracketExit(1, ptr(105), ptr(95), wide)
	assert.True(t, hit)
	assert.Equal(t, ReasonStopLoss, reason)
	assert.Equal(t, 95.0, price)

	up := market.Segment{Prev: 100, Last: 105.5, Low: 100, High: 106}
	price, reason, _ = BracketExit(1, ptr(105), ptr(95), up)
	assert.Equal(t, ReasonTakeProfit, reason)
	assert.Equal(t, 105.0, price)

	price, reason, hit = BracketExit(-1, ptr(95), ptr(105), up)
	assert.True(t, hit, "a short's stop-loss lies above")
	assert.Equal(t, ReasonStopLoss, reason)
	assert.Equal(t, 105.0, price)

	_, _, hit = BracketExit(1, nil, nil, wide)
	assert.False(t, hit)
}

func TestBracketsMustLieOnTheRightSide(t *testing.T) {
	assert.Empty(t, BracketIssues(true, 100, ptr(110), ptr(90)))
	assert.Empty(t, BracketIssues(false, 100, ptr(90), ptr(110)))
	assert.Len(t, BracketIssues(true, 100, ptr(90), ptr(110)), 2)
	assert.Len(t, BracketIssues(false, 100, ptr(110), nil), 1)
	assert.Len(t, BracketIssues(true, 100, ptr(math.NaN()), nil), 1)
}

func TestOrderInputValidation(t *testing.T) {
	valid := OrderInput{Symbol: "BTCUSDT", Side: SideBuy, Type: TypeLimit, Quantity: 0.5, LimitPrice: ptr(100)}
	assert.Empty(t, valid.Validate())
	assert.Equal(t, 100.0, valid.ReferencePrice(105))
	assert.Equal(t, 105.0, OrderInput{Type: TypeMarket}.ReferencePrice(105))

	invalid := OrderInput{Side: "hold", Type: "iceberg", Quantity: -1}
	fields := map[string]bool{}
	for _, issue := range invalid.Validate() {
		fields[issue.Field] = true
	}
	assert.Equal(t, map[string]bool{"side": true, "type": true, "quantity": true}, fields)
	assert.Len(t, OrderInput{Side: SideBuy, Type: TypeStop, Quantity: 1}.Validate(), 1, "a stop order needs a stop price")
	assert.Equal(t, -2.0, Signed(SideSell, 2))
}
