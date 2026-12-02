package paper

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"backend/internal/apierror"
	"backend/internal/logging"
	"backend/internal/market"
	"backend/internal/push"
	"backend/internal/store"
)

// Errors callers map to API responses.
var (
	ErrUnsupportedSymbol = errors.New("symbol is not quoted in the paper account's currency")
	ErrInsufficientFunds = errors.New("not enough balance for this order")
	ErrTooManyOrders     = errors.New("too many open orders")
	ErrNotFound          = errors.New("paper order or position not found")
)

// ValidationError carries field issues found while placing an order.
type ValidationError struct {
	Issues []apierror.FieldIssue
}

func (e *ValidationError) Error() string { return "invalid paper order" }

const eventFilled = "paper.filled"

// Account, Order, Position and Fill are the JSON shapes shared with the frontend.
type (
	Account struct {
		StartingBalance float64   `json:"startingBalance"`
		Cash            float64   `json:"cash"`
		CreatedAt       time.Time `json:"createdAt"`
		ResetAt         time.Time `json:"resetAt"`
	}
	Order struct {
		ID         string     `json:"id"`
		Symbol     string     `json:"symbol"`
		Side       string     `json:"side"`
		Type       string     `json:"type"`
		Quantity   float64    `json:"quantity"`
		LimitPrice *float64   `json:"limitPrice"`
		StopPrice  *float64   `json:"stopPrice"`
		TakeProfit *float64   `json:"takeProfit"`
		StopLoss   *float64   `json:"stopLoss"`
		Status     string     `json:"status"`
		FillPrice  *float64   `json:"fillPrice"`
		Reason     string     `json:"reason"`
		CreatedAt  time.Time  `json:"createdAt"`
		ClosedAt   *time.Time `json:"closedAt"`
	}
	Position struct {
		Symbol     string    `json:"symbol"`
		Quantity   float64   `json:"quantity"`
		AvgPrice   float64   `json:"avgPrice"`
		TakeProfit *float64  `json:"takeProfit"`
		StopLoss   *float64  `json:"stopLoss"`
		OpenedAt   time.Time `json:"openedAt"`
	}
	Fill struct {
		ID          string    `json:"id"`
		OrderID     *string   `json:"orderId"`
		Symbol      string    `json:"symbol"`
		Side        string    `json:"side"`
		Quantity    float64   `json:"quantity"`
		Price       float64   `json:"price"`
		Fee         float64   `json:"fee"`
		RealizedPnL float64   `json:"realizedPnl"`
		Reason      string    `json:"reason"`
		CreatedAt   time.Time `json:"createdAt"`
	}
	// Snapshot is the whole account as the trading panel shows it.
	Snapshot struct {
		Account   Account    `json:"account"`
		Positions []Position `json:"positions"`
		Orders    []Order    `json:"orders"`
	}
	// Notification tells an open app that something was executed (or rejected) in the background.
	Notification struct {
		Kind  string `json:"kind"` // "fill" or "rejected"
		Fill  *Fill  `json:"fill,omitempty"`
		Order *Order `json:"order,omitempty"`
	}
)

func accountJSON(row store.PaperAccountRow) Account {
	return Account{StartingBalance: row.StartingBalance, Cash: row.Cash, CreatedAt: row.CreatedAt, ResetAt: row.ResetAt}
}

func orderJSON(row store.PaperOrderRow) Order {
	return Order{ID: row.ID, Symbol: row.Symbol, Side: row.Side, Type: row.Type, Quantity: row.Quantity, LimitPrice: row.LimitPrice,
		StopPrice: row.StopPrice, TakeProfit: row.TakeProfit, StopLoss: row.StopLoss, Status: row.Status, FillPrice: row.FillPrice,
		Reason: row.Reason, CreatedAt: row.CreatedAt, ClosedAt: row.ClosedAt}
}

func positionJSON(row store.PaperPositionRow) Position {
	return Position{Symbol: row.Symbol, Quantity: row.Quantity, AvgPrice: row.AvgPrice, TakeProfit: row.TakeProfit, StopLoss: row.StopLoss, OpenedAt: row.OpenedAt}
}

func fillJSON(row store.PaperFillRow) Fill {
	return Fill{ID: row.ID, OrderID: row.OrderID, Symbol: row.Symbol, Side: row.Side, Quantity: row.Quantity, Price: row.Price, Fee: row.Fee,
		RealizedPnL: row.RealizedPnL, Reason: row.Reason, CreatedAt: row.CreatedAt}
}

// Service places, cancels and executes paper orders. The HTTP handler and the engine share it.
type Service struct {
	store   *store.Store
	market  *market.Service
	broker  *Broker
	logger  *logging.Logger
	mu      sync.Mutex
	refresh func()
	devices Notifier
}

// Notifier forwards orders executed by the engine to the user's phones and browsers (Web Push).
type Notifier interface {
	Notify(userID string, message push.Message)
}

// NotifyDevices makes the service also send fills and rejections of the engine to the user's
// devices. Call it before the engine runs.
func (s *Service) NotifyDevices(devices Notifier) {
	s.devices = devices
}

// NewService returns the paper trading service.
func NewService(st *store.Store, marketService *market.Service, broker *Broker, logger *logging.Logger) *Service {
	return &Service{store: st, market: marketService, broker: broker, logger: logger, refresh: func() {}}
}

// OnChange sets the function called after orders or brackets changed (the engine's refresh).
func (s *Service) OnChange(refresh func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh = refresh
}

func (s *Service) changed() {
	s.mu.Lock()
	refresh := s.refresh
	s.mu.Unlock()
	refresh()
}

// Snapshot returns the user's account (created on first use), positions and open orders.
func (s *Service) Snapshot(ctx context.Context, userID string) (Snapshot, error) {
	queries := s.store.Queries()
	if err := queries.EnsurePaperAccount(ctx, userID, DefaultStartingBalance); err != nil {
		return Snapshot{}, err
	}
	account, err := queries.GetPaperAccount(ctx, userID)
	if err != nil {
		return Snapshot{}, err
	}
	positions, err := queries.ListPaperPositions(ctx, userID)
	if err != nil {
		return Snapshot{}, err
	}
	orders, err := queries.ListOpenPaperOrders(ctx, userID)
	if err != nil {
		return Snapshot{}, err
	}
	snapshot := Snapshot{Account: accountJSON(account), Positions: make([]Position, 0, len(positions)), Orders: make([]Order, 0, len(orders))}
	for _, position := range positions {
		snapshot.Positions = append(snapshot.Positions, positionJSON(position))
	}
	for _, order := range orders {
		snapshot.Orders = append(snapshot.Orders, orderJSON(order))
	}
	return snapshot, nil
}

// Fills returns the user's newest executions.
func (s *Service) Fills(ctx context.Context, userID string, limit int) ([]Fill, error) {
	rows, err := s.store.Queries().ListPaperFills(ctx, userID, limit)
	if err != nil {
		return nil, err
	}
	fills := make([]Fill, 0, len(rows))
	for _, row := range rows {
		fills = append(fills, fillJSON(row))
	}
	return fills, nil
}

// Reset starts the account over with a new balance.
func (s *Service) Reset(ctx context.Context, userID string, balance float64) (Account, error) {
	var account store.PaperAccountRow
	err := s.store.InTx(ctx, func(q *store.Queries) error {
		var err error
		account, err = q.ResetPaperAccount(ctx, userID, balance)
		return err
	})
	if err != nil {
		return Account{}, err
	}
	s.changed()
	return accountJSON(account), nil
}

// PlaceOrder stores an order and fills it right away when it is a market order or its price is
// already reached; otherwise the engine fills it later. A fill that the balance does not cover
// is rejected (the order is kept as rejected) and ErrInsufficientFunds returned.
func (s *Service) PlaceOrder(ctx context.Context, userID string, input OrderInput) (Order, *Fill, error) {
	input.Symbol = strings.ToUpper(strings.TrimSpace(input.Symbol))
	if issues := input.Validate(); len(issues) > 0 {
		return Order{}, nil, &ValidationError{Issues: issues}
	}
	info, err := s.market.Symbol(ctx, input.Symbol)
	if err != nil {
		return Order{}, nil, err
	}
	if info.Quote != QuoteAsset {
		return Order{}, nil, ErrUnsupportedSymbol
	}
	last, err := s.lastPrice(ctx, input.Symbol)
	if err != nil {
		return Order{}, nil, err
	}
	if issues := BracketIssues(input.Side == SideBuy, input.ReferencePrice(last), input.TakeProfit, input.StopLoss); len(issues) > 0 {
		return Order{}, nil, &ValidationError{Issues: issues}
	}
	marketable := Marketable(input.Side, input.Type, input.LimitPrice, input.StopPrice, last)
	queries := s.store.Queries()
	if !marketable {
		count, err := queries.CountOpenPaperOrders(ctx, userID)
		if err != nil {
			return Order{}, nil, err
		}
		if count >= MaxOpenOrders {
			return Order{}, nil, ErrTooManyOrders
		}
	}
	if err := queries.EnsurePaperAccount(ctx, userID, DefaultStartingBalance); err != nil {
		return Order{}, nil, err
	}

	var order store.PaperOrderRow
	var fill *store.PaperFillRow
	rejected := false
	err = s.store.InTx(ctx, func(q *store.Queries) error {
		if _, err := q.LockPaperAccount(ctx, userID); err != nil {
			return err
		}
		var err error
		order, err = q.InsertPaperOrder(ctx, userID, store.NewPaperOrder{
			Symbol: input.Symbol, Side: input.Side, Type: input.Type, Quantity: input.Quantity,
			LimitPrice: input.LimitPrice, StopPrice: input.StopPrice, TakeProfit: input.TakeProfit, StopLoss: input.StopLoss,
		})
		if err != nil || !marketable {
			return err
		}
		executed, err := s.execute(ctx, q, userID, input.Symbol, Signed(input.Side, input.Quantity), last, ReasonOrder, &order.ID, brackets(input.TakeProfit, input.StopLoss))
		if errors.Is(err, ErrInsufficientFunds) {
			rejected = true
			order, err = q.ClosePaperOrder(ctx, userID, order.ID, StatusRejected, nil, "insufficient_funds")
			return err
		}
		if err != nil {
			return err
		}
		fill = &executed
		order, err = q.ClosePaperOrder(ctx, userID, order.ID, StatusFilled, &last, "")
		return err
	})
	if err != nil {
		return Order{}, nil, err
	}
	if rejected {
		return orderJSON(order), nil, ErrInsufficientFunds
	}
	if fill == nil {
		s.changed()
		return orderJSON(order), nil, nil
	}
	result := fillJSON(*fill)
	s.changed() // a new position may carry brackets the engine has to watch
	return orderJSON(order), &result, nil
}

// Cancel cancels one of the user's open orders.
func (s *Service) Cancel(ctx context.Context, userID, orderID string) (Order, error) {
	order, err := s.store.Queries().ClosePaperOrder(ctx, userID, orderID, StatusCancelled, nil, "cancelled")
	if errors.Is(err, store.ErrNotFound) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, err
	}
	s.changed()
	return orderJSON(order), nil
}

// ClosePosition closes the user's whole position in a symbol at the last price.
func (s *Service) ClosePosition(ctx context.Context, userID, symbol string) (Fill, error) {
	last, err := s.lastPrice(ctx, symbol)
	if err != nil {
		return Fill{}, err
	}
	var fill store.PaperFillRow
	err = s.store.InTx(ctx, func(q *store.Queries) error {
		if _, err := q.LockPaperAccount(ctx, userID); err != nil {
			return err
		}
		position, err := q.GetPaperPosition(ctx, userID, symbol, true)
		if err != nil {
			return err
		}
		fill, err = s.execute(ctx, q, userID, symbol, -position.Quantity, last, ReasonClose, nil, nil)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		return Fill{}, ErrNotFound
	}
	if err != nil {
		return Fill{}, err
	}
	s.changed()
	return fillJSON(fill), nil
}

// SetBrackets sets or clears take-profit and stop-loss of the user's position; they must lie on
// the right side of the last price.
func (s *Service) SetBrackets(ctx context.Context, userID, symbol string, takeProfit, stopLoss *float64) (Position, error) {
	queries := s.store.Queries()
	position, err := queries.GetPaperPosition(ctx, userID, symbol, false)
	if errors.Is(err, store.ErrNotFound) {
		return Position{}, ErrNotFound
	}
	if err != nil {
		return Position{}, err
	}
	last, err := s.lastPrice(ctx, symbol)
	if err != nil {
		return Position{}, err
	}
	if issues := BracketIssues(position.Quantity > 0, last, takeProfit, stopLoss); len(issues) > 0 {
		return Position{}, &ValidationError{Issues: issues}
	}
	updated, err := queries.SetPaperBrackets(ctx, userID, symbol, takeProfit, stopLoss)
	if err != nil {
		return Position{}, err
	}
	s.changed()
	return positionJSON(updated), nil
}

// ExecuteOrder fills an open order whose price was reached (called by the engine). An order
// that was cancelled meanwhile is left alone.
func (s *Service) ExecuteOrder(ctx context.Context, order store.PaperOrderRow, price float64) error {
	var fill *store.PaperFillRow
	var closed store.PaperOrderRow
	err := s.store.InTx(ctx, func(q *store.Queries) error {
		if _, err := q.LockPaperAccount(ctx, order.UserID); err != nil {
			return err
		}
		executed, err := s.execute(ctx, q, order.UserID, order.Symbol, Signed(order.Side, order.Quantity), price, ReasonOrder, &order.ID, brackets(order.TakeProfit, order.StopLoss))
		if errors.Is(err, ErrInsufficientFunds) {
			closed, err = q.ClosePaperOrder(ctx, order.UserID, order.ID, StatusRejected, nil, "insufficient_funds")
			return err
		}
		if err != nil {
			return err
		}
		// Closing the order last makes the whole fill roll back if it was cancelled meanwhile.
		closed, err = q.ClosePaperOrder(ctx, order.UserID, order.ID, StatusFilled, &price, "")
		fill = &executed
		return err
	})
	if err != nil {
		return err
	}
	closedJSON := orderJSON(closed)
	if fill == nil {
		s.broker.Publish(order.UserID, Notification{Kind: "rejected", Order: &closedJSON})
		if s.devices != nil {
			s.devices.Notify(order.UserID, RejectedPushMessage(closedJSON))
		}
		return nil
	}
	s.publishFill(ctx, order.UserID, *fill, &closedJSON)
	return nil
}

// ExecuteBracket closes a position whose take-profit or stop-loss was hit (called by the engine),
// provided the position and its brackets are still the ones the engine saw.
func (s *Service) ExecuteBracket(ctx context.Context, seen store.PaperPositionRow, price float64, reason string) error {
	var fill store.PaperFillRow
	err := s.store.InTx(ctx, func(q *store.Queries) error {
		if _, err := q.LockPaperAccount(ctx, seen.UserID); err != nil {
			return err
		}
		current, err := q.GetPaperPosition(ctx, seen.UserID, seen.Symbol, true)
		if err != nil {
			return err
		}
		if current.Quantity != seen.Quantity || !samePrice(current.TakeProfit, seen.TakeProfit) || !samePrice(current.StopLoss, seen.StopLoss) {
			return store.ErrNotFound
		}
		fill, err = s.execute(ctx, q, seen.UserID, seen.Symbol, -current.Quantity, price, reason, nil, nil)
		return err
	})
	if err != nil {
		return err
	}
	s.publishFill(ctx, seen.UserID, fill, nil)
	return nil
}

func (s *Service) publishFill(ctx context.Context, userID string, row store.PaperFillRow, order *Order) {
	fill := fillJSON(row)
	s.logger.Info(ctx, eventFilled, "paper order filled", slog.String("symbol", fill.Symbol), slog.String("reason", fill.Reason))
	s.broker.Publish(userID, Notification{Kind: "fill", Fill: &fill, Order: order})
	if s.devices != nil {
		s.devices.Notify(userID, FillPushMessage(fill))
	}
}

// FillPushMessage is the Web Push message for a fill the engine executed.
func FillPushMessage(fill Fill) push.Message {
	message := push.Message{Topic: push.TopicOrders, Kind: push.KindFill, ID: fill.ID, Symbol: fill.Symbol, Side: fill.Side,
		Quantity: fill.Quantity, Price: fill.Price, Reason: fill.Reason, At: fill.CreatedAt}
	// A fill that reduced or closed a position carries its result.
	if fill.Reason != ReasonOrder || fill.RealizedPnL != 0 {
		pnl := fill.RealizedPnL
		message.PnL = &pnl
	}
	return message
}

// RejectedPushMessage is the Web Push message for an order the engine could not execute.
func RejectedPushMessage(order Order) push.Message {
	at := order.CreatedAt
	if order.ClosedAt != nil {
		at = *order.ClosedAt
	}
	return push.Message{Topic: push.TopicOrders, Kind: push.KindRejected, ID: order.ID, Symbol: order.Symbol, Side: order.Side,
		OrderType: order.Type, Quantity: order.Quantity, Reason: order.Reason, At: at}
}

// execute applies a fill inside a transaction that holds the account lock: position, cash and
// the fill record change together. Fills that open or extend a position must be covered: buys
// by cash, shorts by the account's value (no leverage). Fills that only reduce a position always
// go through, so take-profit, stop-loss and closing work in every case.
func (s *Service) execute(ctx context.Context, q *store.Queries, userID, symbol string, signed, price float64, reason string, orderID *string, newBrackets *[2]*float64) (store.PaperFillRow, error) {
	account, err := q.LockPaperAccount(ctx, userID)
	if err != nil {
		return store.PaperFillRow{}, err
	}
	position, err := q.GetPaperPosition(ctx, userID, symbol, true)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return store.PaperFillRow{}, err
	}
	exists := err == nil
	result := ApplyFill(Holding{Quantity: position.Quantity, AvgPrice: position.AvgPrice}, signed, price)
	cash := account.Cash + result.CashDelta
	extends := result.Flipped || math.Abs(result.Holding.Quantity) > math.Abs(position.Quantity)+epsilon
	if extends {
		if cash < -epsilon {
			return store.PaperFillRow{}, ErrInsufficientFunds
		}
		if result.Holding.Quantity < 0 {
			equity, err := s.equityWithout(ctx, q, userID, symbol, cash)
			if err != nil {
				return store.PaperFillRow{}, err
			}
			if -result.Holding.Quantity*price > equity+result.Holding.Quantity*price+epsilon {
				return store.PaperFillRow{}, ErrInsufficientFunds
			}
		}
	}
	if result.Holding.Quantity == 0 {
		if exists {
			if err := q.DeletePaperPosition(ctx, userID, symbol); err != nil {
				return store.PaperFillRow{}, err
			}
		}
	} else {
		takeProfit, stopLoss := position.TakeProfit, position.StopLoss
		if !exists || result.Flipped {
			takeProfit, stopLoss = nil, nil
		}
		if newBrackets != nil {
			takeProfit, stopLoss = newBrackets[0], newBrackets[1]
		}
		if err := q.SavePaperPosition(ctx, store.PaperPositionRow{
			UserID: userID, Symbol: symbol, Quantity: result.Holding.Quantity, AvgPrice: result.Holding.AvgPrice, TakeProfit: takeProfit, StopLoss: stopLoss,
		}); err != nil {
			return store.PaperFillRow{}, err
		}
	}
	if err := q.SetPaperCash(ctx, userID, cash); err != nil {
		return store.PaperFillRow{}, err
	}
	side := SideBuy
	if signed < 0 {
		side = SideSell
	}
	fill, err := q.InsertPaperFill(ctx, userID, store.PaperFillRow{
		OrderID: orderID, Symbol: symbol, Side: side, Quantity: math.Abs(signed), Price: price, Fee: result.Fee, RealizedPnL: result.Realized, Reason: reason,
	})
	if err != nil {
		return store.PaperFillRow{}, err
	}
	if err := q.PrunePaperFills(ctx, userID, MaxFills); err != nil {
		return store.PaperFillRow{}, err
	}
	return fill, nil
}

// equityWithout estimates the account value without the given symbol's position: cash plus the
// other positions at their average price (no live prices are needed inside the transaction).
func (s *Service) equityWithout(ctx context.Context, q *store.Queries, userID, symbol string, cash float64) (float64, error) {
	positions, err := q.ListPaperPositions(ctx, userID)
	if err != nil {
		return 0, err
	}
	equity := cash
	for _, position := range positions {
		if position.Symbol != symbol {
			equity += position.Quantity * position.AvgPrice
		}
	}
	return equity, nil
}

func (s *Service) lastPrice(ctx context.Context, symbol string) (float64, error) {
	tickers, err := s.market.Tickers(ctx, []string{symbol})
	if err != nil {
		return 0, err
	}
	if len(tickers) == 0 || !(tickers[0].LastPrice > 0) {
		return 0, fmt.Errorf("no price for %s: %w", symbol, market.ErrUnavailable)
	}
	return tickers[0].LastPrice, nil
}

// brackets returns the order's take-profit and stop-loss for the new position, or nil when the
// order sets neither (the position then keeps its own).
func brackets(takeProfit, stopLoss *float64) *[2]*float64 {
	if takeProfit == nil && stopLoss == nil {
		return nil
	}
	return &[2]*float64{takeProfit, stopLoss}
}

func samePrice(a, b *float64) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}
