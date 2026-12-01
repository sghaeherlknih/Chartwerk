// Package paper provides paper trading: a play-money account per user with market, limit and
// stop orders, long and short positions (no leverage), take-profit and stop-loss, all executed
// by the backend against live prices.
//
// Simplifications (documented for users): fills happen at the order's price (limit, stop,
// take-profit, stop-loss) or at the last traded price (market), without slippage or order book
// depth; a flat fee of FeeRate applies to every fill; only symbols quoted in QuoteAsset can be
// traded, so the account needs no currency conversion; the exchange's lot sizes are not enforced.
//
// Data classification: Internal (play money).
package paper

import (
	"math"

	"backend/internal/apierror"
	"backend/internal/market"
	"backend/internal/security"
)

// Account limits and rules.
const (
	DefaultStartingBalance = 10_000.0
	MinStartingBalance     = 100.0
	MaxStartingBalance     = 100_000_000.0
	// FeeRate is charged on the traded value of every fill (Binance spot's base rate).
	FeeRate       = 0.001
	MaxOpenOrders = 100
	MaxFills      = 500
	QuoteAsset    = "USDT"
	maxPrice      = 1e12
	maxQuantity   = 1e12
	// epsilon absorbs floating-point noise in balance checks and closing positions.
	epsilon = 1e-9
)

// Order sides, types, statuses and fill reasons.
const (
	SideBuy  = "buy"
	SideSell = "sell"

	TypeMarket = "market"
	TypeLimit  = "limit"
	TypeStop   = "stop"

	StatusOpen      = "open"
	StatusFilled    = "filled"
	StatusCancelled = "cancelled"
	StatusRejected  = "rejected"

	ReasonOrder      = "order"
	ReasonTakeProfit = "takeProfit"
	ReasonStopLoss   = "stopLoss"
	ReasonClose      = "close"
)

// Holding is the part of a position the fill arithmetic needs: a signed quantity (negative =
// short) and the average entry price.
type Holding struct {
	Quantity float64
	AvgPrice float64
}

// FillResult describes the effect of one fill.
type FillResult struct {
	Holding   Holding
	CashDelta float64
	Fee       float64
	Realized  float64
	// Flipped is true when the fill closed the position and opened one in the other direction.
	Flipped bool
}

// ApplyFill applies a signed quantity (positive = buy) at price to a position: it reduces or
// closes it (realising profit or loss against the average price), extends it (new average), or
// flips it to the other side. Cash changes by the traded value and the fee.
func ApplyFill(position Holding, signed, price float64) FillResult {
	value := math.Abs(signed) * price
	fee := value * FeeRate
	result := FillResult{CashDelta: -signed*price - fee, Fee: fee}
	current := position.Quantity
	next := current + signed
	if math.Abs(next) < epsilon {
		next = 0
	}
	switch {
	case current == 0 || sameSign(current, signed):
		total := math.Abs(current) + math.Abs(signed)
		result.Holding = Holding{Quantity: next, AvgPrice: (math.Abs(current)*position.AvgPrice + math.Abs(signed)*price) / total}
	default:
		closed := math.Min(math.Abs(signed), math.Abs(current))
		result.Realized = closed * (price - position.AvgPrice) * sign(current)
		switch {
		case next == 0:
			result.Holding = Holding{}
		case sameSign(next, current):
			result.Holding = Holding{Quantity: next, AvgPrice: position.AvgPrice}
		default:
			result.Holding = Holding{Quantity: next, AvgPrice: price}
			result.Flipped = true
		}
	}
	return result
}

// Signed turns a side and a quantity into a signed quantity.
func Signed(side string, quantity float64) float64 {
	if side == SideSell {
		return -quantity
	}
	return quantity
}

// Marketable reports whether a limit or stop order can be filled right away at the last price:
// a buy limit at or above it, a sell limit at or below it, or a stop that is already passed.
func Marketable(side, orderType string, limitPrice, stopPrice *float64, last float64) bool {
	buy := side == SideBuy
	switch orderType {
	case TypeMarket:
		return true
	case TypeLimit:
		return limitPrice != nil && ((buy && last <= *limitPrice) || (!buy && last >= *limitPrice))
	case TypeStop:
		return stopPrice != nil && ((buy && last >= *stopPrice) || (!buy && last <= *stopPrice))
	}
	return false
}

// Triggered reports whether an open limit or stop order fills in the price segment, and at which
// price: a limit fills at its limit when the price reaches it, a stop at its stop price.
func Triggered(side, orderType string, limitPrice, stopPrice *float64, segment market.Segment) (float64, bool) {
	buy := side == SideBuy
	switch {
	case orderType == TypeLimit && limitPrice != nil && buy && segment.Low <= *limitPrice:
		return *limitPrice, true
	case orderType == TypeLimit && limitPrice != nil && !buy && segment.High >= *limitPrice:
		return *limitPrice, true
	case orderType == TypeStop && stopPrice != nil && buy && segment.High >= *stopPrice:
		return *stopPrice, true
	case orderType == TypeStop && stopPrice != nil && !buy && segment.Low <= *stopPrice:
		return *stopPrice, true
	}
	return 0, false
}

// BracketExit reports whether a position's stop-loss or take-profit is hit in the segment. If
// both are reached within one segment, the stop-loss is assumed to come first (the cautious
// reading, since the order within the segment is unknown).
func BracketExit(quantity float64, takeProfit, stopLoss *float64, segment market.Segment) (price float64, reason string, hit bool) {
	long := quantity > 0
	if stopLoss != nil && ((long && segment.Low <= *stopLoss) || (!long && segment.High >= *stopLoss)) {
		return *stopLoss, ReasonStopLoss, true
	}
	if takeProfit != nil && ((long && segment.High >= *takeProfit) || (!long && segment.Low <= *takeProfit)) {
		return *takeProfit, ReasonTakeProfit, true
	}
	return 0, "", false
}

// BracketIssues checks take-profit and stop-loss against the direction of the position and a
// reference price: for a long, take-profit above and stop-loss below; for a short, the reverse.
func BracketIssues(long bool, reference float64, takeProfit, stopLoss *float64) []apierror.FieldIssue {
	var issues []apierror.FieldIssue
	if takeProfit != nil && (!validPrice(*takeProfit) || (long && *takeProfit <= reference) || (!long && *takeProfit >= reference)) {
		issues = append(issues, apierror.FieldIssue{Field: "takeProfit", Code: security.IssueInvalidValue})
	}
	if stopLoss != nil && (!validPrice(*stopLoss) || (long && *stopLoss >= reference) || (!long && *stopLoss <= reference)) {
		issues = append(issues, apierror.FieldIssue{Field: "stopLoss", Code: security.IssueInvalidValue})
	}
	return issues
}

// OrderInput is the request body of a new order.
type OrderInput struct {
	Symbol     string   `json:"symbol"`
	Side       string   `json:"side"`
	Type       string   `json:"type"`
	Quantity   float64  `json:"quantity"`
	LimitPrice *float64 `json:"limitPrice"`
	StopPrice  *float64 `json:"stopPrice"`
	TakeProfit *float64 `json:"takeProfit"`
	StopLoss   *float64 `json:"stopLoss"`
}

// Validate checks the shape of an order; symbol, balance and brackets are checked by the service.
func (in OrderInput) Validate() []apierror.FieldIssue {
	var issues []apierror.FieldIssue
	add := func(field string) {
		issues = append(issues, apierror.FieldIssue{Field: field, Code: security.IssueInvalidValue})
	}
	if in.Side != SideBuy && in.Side != SideSell {
		add("side")
	}
	if in.Type != TypeMarket && in.Type != TypeLimit && in.Type != TypeStop {
		add("type")
	}
	if !(in.Quantity > 0) || in.Quantity > maxQuantity || math.IsInf(in.Quantity, 0) {
		add("quantity")
	}
	if in.Type == TypeLimit && (in.LimitPrice == nil || !validPrice(*in.LimitPrice)) {
		add("limitPrice")
	}
	if in.Type == TypeStop && (in.StopPrice == nil || !validPrice(*in.StopPrice)) {
		add("stopPrice")
	}
	return issues
}

// ReferencePrice is the price the order is expected to fill at: its limit or stop price, or the
// last price for market orders.
func (in OrderInput) ReferencePrice(last float64) float64 {
	switch {
	case in.Type == TypeLimit && in.LimitPrice != nil:
		return *in.LimitPrice
	case in.Type == TypeStop && in.StopPrice != nil:
		return *in.StopPrice
	}
	return last
}

func validPrice(price float64) bool {
	return !math.IsNaN(price) && !math.IsInf(price, 0) && price > 0 && price < maxPrice
}

func sameSign(a, b float64) bool {
	return (a > 0) == (b > 0)
}

func sign(value float64) float64 {
	if value < 0 {
		return -1
	}
	return 1
}
