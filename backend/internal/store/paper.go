package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// PaperAccountRow is a user's play-money account.
type PaperAccountRow struct {
	StartingBalance float64
	Cash            float64
	CreatedAt       time.Time
	ResetAt         time.Time
}

// PaperOrderRow is a stored paper order.
type PaperOrderRow struct {
	ID         string
	UserID     string
	Symbol     string
	Side       string
	Type       string
	Quantity   float64
	LimitPrice *float64
	StopPrice  *float64
	TakeProfit *float64
	StopLoss   *float64
	Status     string
	FillPrice  *float64
	Reason     string
	CreatedAt  time.Time
	ClosedAt   *time.Time
}

// NewPaperOrder holds the fields of an order to store.
type NewPaperOrder struct {
	Symbol     string
	Side       string
	Type       string
	Quantity   float64
	LimitPrice *float64
	StopPrice  *float64
	TakeProfit *float64
	StopLoss   *float64
}

// PaperPositionRow is an open position (negative quantity = short).
type PaperPositionRow struct {
	UserID     string
	Symbol     string
	Quantity   float64
	AvgPrice   float64
	TakeProfit *float64
	StopLoss   *float64
	OpenedAt   time.Time
}

// PaperFillRow is one execution.
type PaperFillRow struct {
	ID          string
	OrderID     *string
	Symbol      string
	Side        string
	Quantity    float64
	Price       float64
	Fee         float64
	RealizedPnL float64
	Reason      string
	CreatedAt   time.Time
}

const (
	paperAccountColumns  = `starting_balance, cash, created_at, reset_at`
	paperOrderColumns    = `id::text, user_id::text, symbol, side, type, quantity, limit_price, stop_price, take_profit, stop_loss, status, fill_price, reason, created_at, closed_at`
	paperPositionColumns = `user_id::text, symbol, quantity, avg_price, take_profit, stop_loss, opened_at`
	paperFillColumns     = `id::text, order_id::text, symbol, side, quantity, price, fee, realized_pnl, reason, created_at`
	// enabledUsers limits background work to accounts that are not disabled.
	enabledUsers = `user_id IN (SELECT id FROM users WHERE disabled_at IS NULL)`
)

func scanPaperAccount(row pgx.Row) (PaperAccountRow, error) {
	var account PaperAccountRow
	err := row.Scan(&account.StartingBalance, &account.Cash, &account.CreatedAt, &account.ResetAt)
	return account, err
}

func scanPaperOrder(row pgx.Row) (PaperOrderRow, error) {
	var order PaperOrderRow
	err := row.Scan(&order.ID, &order.UserID, &order.Symbol, &order.Side, &order.Type, &order.Quantity, &order.LimitPrice, &order.StopPrice,
		&order.TakeProfit, &order.StopLoss, &order.Status, &order.FillPrice, &order.Reason, &order.CreatedAt, &order.ClosedAt)
	return order, err
}

func scanPaperPosition(row pgx.Row) (PaperPositionRow, error) {
	var position PaperPositionRow
	err := row.Scan(&position.UserID, &position.Symbol, &position.Quantity, &position.AvgPrice, &position.TakeProfit, &position.StopLoss, &position.OpenedAt)
	return position, err
}

func scanPaperFill(row pgx.Row) (PaperFillRow, error) {
	var fill PaperFillRow
	err := row.Scan(&fill.ID, &fill.OrderID, &fill.Symbol, &fill.Side, &fill.Quantity, &fill.Price, &fill.Fee, &fill.RealizedPnL, &fill.Reason, &fill.CreatedAt)
	return fill, err
}

func collect[T any](rows pgx.Rows, scan func(pgx.Row) (T, error), operation string) ([]T, error) {
	defer rows.Close()
	items := make([]T, 0)
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, translateError(err, operation)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, translateError(err, operation)
	}
	return items, nil
}

// EnsurePaperAccount creates the user's account with a starting balance if it does not exist.
func (q *Queries) EnsurePaperAccount(ctx context.Context, userID string, balance float64) error {
	_, err := q.db.Exec(ctx, `
		INSERT INTO paper_accounts (user_id, starting_balance, cash) VALUES ($1::uuid, $2, $2)
		ON CONFLICT (user_id) DO NOTHING`, userID, balance)
	if err != nil {
		return translateError(err, "ensure paper account")
	}
	return nil
}

// GetPaperAccount returns the user's account; ErrNotFound if none exists yet.
func (q *Queries) GetPaperAccount(ctx context.Context, userID string) (PaperAccountRow, error) {
	account, err := scanPaperAccount(q.db.QueryRow(ctx, `SELECT `+paperAccountColumns+` FROM paper_accounts WHERE user_id = $1::uuid`, userID))
	if err != nil {
		return PaperAccountRow{}, translateError(err, "get paper account")
	}
	return account, nil
}

// LockPaperAccount returns the user's account and locks it until the transaction ends, so
// concurrent fills of the same user are applied one after the other.
func (q *Queries) LockPaperAccount(ctx context.Context, userID string) (PaperAccountRow, error) {
	account, err := scanPaperAccount(q.db.QueryRow(ctx, `SELECT `+paperAccountColumns+` FROM paper_accounts WHERE user_id = $1::uuid FOR UPDATE`, userID))
	if err != nil {
		return PaperAccountRow{}, translateError(err, "lock paper account")
	}
	return account, nil
}

// SetPaperCash stores the account's cash.
func (q *Queries) SetPaperCash(ctx context.Context, userID string, cash float64) error {
	if _, err := q.db.Exec(ctx, `UPDATE paper_accounts SET cash = $2 WHERE user_id = $1::uuid`, userID, cash); err != nil {
		return translateError(err, "set paper cash")
	}
	return nil
}

// ResetPaperAccount removes all orders, positions and fills of the user and starts over with a
// new balance.
func (q *Queries) ResetPaperAccount(ctx context.Context, userID string, balance float64) (PaperAccountRow, error) {
	for _, statement := range []string{
		`DELETE FROM paper_fills WHERE user_id = $1::uuid`,
		`DELETE FROM paper_orders WHERE user_id = $1::uuid`,
		`DELETE FROM paper_positions WHERE user_id = $1::uuid`,
	} {
		if _, err := q.db.Exec(ctx, statement, userID); err != nil {
			return PaperAccountRow{}, translateError(err, "reset paper account")
		}
	}
	account, err := scanPaperAccount(q.db.QueryRow(ctx, `
		INSERT INTO paper_accounts (user_id, starting_balance, cash) VALUES ($1::uuid, $2, $2)
		ON CONFLICT (user_id) DO UPDATE SET starting_balance = $2, cash = $2, reset_at = now()
		RETURNING `+paperAccountColumns, userID, balance))
	if err != nil {
		return PaperAccountRow{}, translateError(err, "reset paper account")
	}
	return account, nil
}

// InsertPaperOrder stores a new open order.
func (q *Queries) InsertPaperOrder(ctx context.Context, userID string, order NewPaperOrder) (PaperOrderRow, error) {
	row, err := scanPaperOrder(q.db.QueryRow(ctx, `
		INSERT INTO paper_orders (user_id, symbol, side, type, quantity, limit_price, stop_price, take_profit, stop_loss)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING `+paperOrderColumns,
		userID, order.Symbol, order.Side, order.Type, order.Quantity, order.LimitPrice, order.StopPrice, order.TakeProfit, order.StopLoss))
	if err != nil {
		return PaperOrderRow{}, translateError(err, "insert paper order")
	}
	return row, nil
}

// ClosePaperOrder moves one of the user's open orders to a final status; ErrNotFound if the user
// has no open order with this id.
func (q *Queries) ClosePaperOrder(ctx context.Context, userID, id, status string, fillPrice *float64, reason string) (PaperOrderRow, error) {
	row, err := scanPaperOrder(q.db.QueryRow(ctx, `
		UPDATE paper_orders SET status = $3, fill_price = $4, reason = $5, closed_at = now()
		WHERE id = $1::uuid AND user_id = $2::uuid AND status = 'open'
		RETURNING `+paperOrderColumns, id, userID, status, fillPrice, reason))
	if err != nil {
		return PaperOrderRow{}, translateError(err, "close paper order")
	}
	return row, nil
}

// ListOpenPaperOrders returns the user's open orders, newest first.
func (q *Queries) ListOpenPaperOrders(ctx context.Context, userID string) ([]PaperOrderRow, error) {
	rows, err := q.db.Query(ctx, `SELECT `+paperOrderColumns+` FROM paper_orders WHERE user_id = $1::uuid AND status = 'open' ORDER BY created_at DESC, id`, userID)
	if err != nil {
		return nil, translateError(err, "list open paper orders")
	}
	return collect(rows, scanPaperOrder, "list open paper orders")
}

// CountOpenPaperOrders returns how many open orders the user has.
func (q *Queries) CountOpenPaperOrders(ctx context.Context, userID string) (int, error) {
	var count int
	if err := q.db.QueryRow(ctx, `SELECT count(*) FROM paper_orders WHERE user_id = $1::uuid AND status = 'open'`, userID).Scan(&count); err != nil {
		return 0, translateError(err, "count open paper orders")
	}
	return count, nil
}

// AllOpenPaperOrders returns the open orders of all enabled users, for the execution engine.
func (q *Queries) AllOpenPaperOrders(ctx context.Context, limit int) ([]PaperOrderRow, error) {
	rows, err := q.db.Query(ctx, `SELECT `+paperOrderColumns+` FROM paper_orders WHERE status = 'open' AND `+enabledUsers+` ORDER BY created_at, id LIMIT $1`, limit)
	if err != nil {
		return nil, translateError(err, "list all open paper orders")
	}
	return collect(rows, scanPaperOrder, "list all open paper orders")
}

// GetPaperPosition returns the user's position in a symbol (locked with lock=true until the
// transaction ends); ErrNotFound if there is none.
func (q *Queries) GetPaperPosition(ctx context.Context, userID, symbol string, lock bool) (PaperPositionRow, error) {
	query := `SELECT ` + paperPositionColumns + ` FROM paper_positions WHERE user_id = $1::uuid AND symbol = $2`
	if lock {
		query += ` FOR UPDATE`
	}
	position, err := scanPaperPosition(q.db.QueryRow(ctx, query, userID, symbol))
	if err != nil {
		return PaperPositionRow{}, translateError(err, "get paper position")
	}
	return position, nil
}

// ListPaperPositions returns the user's open positions by symbol.
func (q *Queries) ListPaperPositions(ctx context.Context, userID string) ([]PaperPositionRow, error) {
	rows, err := q.db.Query(ctx, `SELECT `+paperPositionColumns+` FROM paper_positions WHERE user_id = $1::uuid ORDER BY symbol`, userID)
	if err != nil {
		return nil, translateError(err, "list paper positions")
	}
	return collect(rows, scanPaperPosition, "list paper positions")
}

// AllBracketPositions returns the positions with a take-profit or stop-loss of all enabled users.
func (q *Queries) AllBracketPositions(ctx context.Context, limit int) ([]PaperPositionRow, error) {
	rows, err := q.db.Query(ctx, `
		SELECT `+paperPositionColumns+` FROM paper_positions
		WHERE (take_profit IS NOT NULL OR stop_loss IS NOT NULL) AND `+enabledUsers+`
		ORDER BY user_id, symbol LIMIT $1`, limit)
	if err != nil {
		return nil, translateError(err, "list bracket positions")
	}
	return collect(rows, scanPaperPosition, "list bracket positions")
}

// SavePaperPosition creates or replaces the user's position in a symbol. A position that changes
// direction starts anew (its opening time is reset).
func (q *Queries) SavePaperPosition(ctx context.Context, position PaperPositionRow) error {
	_, err := q.db.Exec(ctx, `
		INSERT INTO paper_positions (user_id, symbol, quantity, avg_price, take_profit, stop_loss)
		VALUES ($1::uuid, $2, $3, $4, $5, $6)
		ON CONFLICT (user_id, symbol) DO UPDATE SET
			opened_at = CASE WHEN sign(paper_positions.quantity) <> sign(EXCLUDED.quantity) THEN now() ELSE paper_positions.opened_at END,
			quantity = EXCLUDED.quantity, avg_price = EXCLUDED.avg_price,
			take_profit = EXCLUDED.take_profit, stop_loss = EXCLUDED.stop_loss, updated_at = now()`,
		position.UserID, position.Symbol, position.Quantity, position.AvgPrice, position.TakeProfit, position.StopLoss)
	if err != nil {
		return translateError(err, "save paper position")
	}
	return nil
}

// DeletePaperPosition removes the user's position in a symbol.
func (q *Queries) DeletePaperPosition(ctx context.Context, userID, symbol string) error {
	if _, err := q.db.Exec(ctx, `DELETE FROM paper_positions WHERE user_id = $1::uuid AND symbol = $2`, userID, symbol); err != nil {
		return translateError(err, "delete paper position")
	}
	return nil
}

// SetPaperBrackets sets take-profit and stop-loss (nil clears) of the user's position;
// ErrNotFound if there is none.
func (q *Queries) SetPaperBrackets(ctx context.Context, userID, symbol string, takeProfit, stopLoss *float64) (PaperPositionRow, error) {
	position, err := scanPaperPosition(q.db.QueryRow(ctx, `
		UPDATE paper_positions SET take_profit = $3, stop_loss = $4, updated_at = now()
		WHERE user_id = $1::uuid AND symbol = $2
		RETURNING `+paperPositionColumns, userID, symbol, takeProfit, stopLoss))
	if err != nil {
		return PaperPositionRow{}, translateError(err, "set paper brackets")
	}
	return position, nil
}

// InsertPaperFill records an execution.
func (q *Queries) InsertPaperFill(ctx context.Context, userID string, fill PaperFillRow) (PaperFillRow, error) {
	row, err := scanPaperFill(q.db.QueryRow(ctx, `
		INSERT INTO paper_fills (user_id, order_id, symbol, side, quantity, price, fee, realized_pnl, reason)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9)
		RETURNING `+paperFillColumns,
		userID, fill.OrderID, fill.Symbol, fill.Side, fill.Quantity, fill.Price, fill.Fee, fill.RealizedPnL, fill.Reason))
	if err != nil {
		return PaperFillRow{}, translateError(err, "insert paper fill")
	}
	return row, nil
}

// PrunePaperFills keeps only the newest `keep` fills of a user.
func (q *Queries) PrunePaperFills(ctx context.Context, userID string, keep int) error {
	_, err := q.db.Exec(ctx, `
		DELETE FROM paper_fills WHERE user_id = $1::uuid AND id NOT IN (
			SELECT id FROM paper_fills WHERE user_id = $1::uuid ORDER BY created_at DESC, id LIMIT $2)`, userID, keep)
	if err != nil {
		return translateError(err, "prune paper fills")
	}
	return nil
}

// ListPaperFills returns the newest fills of a user.
func (q *Queries) ListPaperFills(ctx context.Context, userID string, limit int) ([]PaperFillRow, error) {
	rows, err := q.db.Query(ctx, `SELECT `+paperFillColumns+` FROM paper_fills WHERE user_id = $1::uuid ORDER BY created_at DESC, id LIMIT $2`, userID, limit)
	if err != nil {
		return nil, translateError(err, "list paper fills")
	}
	return collect(rows, scanPaperFill, "list paper fills")
}
