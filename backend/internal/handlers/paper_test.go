package handlers_test

import (
	"bufio"
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/testsupport/testserver"
)

// The fake provider's last BTCUSDT price is 105.

type paperSnapshot struct {
	Account struct {
		StartingBalance float64 `json:"startingBalance"`
		Cash            float64 `json:"cash"`
	} `json:"account"`
	Positions []struct {
		Symbol     string   `json:"symbol"`
		Quantity   float64  `json:"quantity"`
		AvgPrice   float64  `json:"avgPrice"`
		TakeProfit *float64 `json:"takeProfit"`
		StopLoss   *float64 `json:"stopLoss"`
	} `json:"positions"`
	Orders []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Type   string `json:"type"`
	} `json:"orders"`
}

func paperAccount(t *testing.T, client *testserver.Client) paperSnapshot {
	t.Helper()
	response := client.Do(http.MethodGet, "/api/v1/paper/account", nil)
	require.Equal(t, http.StatusOK, response.Status, string(response.Body))
	var snapshot paperSnapshot
	response.Decode(t, &snapshot)
	return snapshot
}

func TestPaperAccountStartsWithPlayMoneyAndFillsMarketOrders(t *testing.T) {
	_, admin, _ := marketServer(t)

	start := paperAccount(t, admin)
	assert.Equal(t, 10000.0, start.Account.Cash)
	assert.Empty(t, start.Positions)

	placed := admin.Do(http.MethodPost, "/api/v1/paper/orders", map[string]any{"symbol": "btcusdt", "side": "buy", "type": "market", "quantity": 10, "takeProfit": 120})
	require.Equal(t, http.StatusCreated, placed.Status, string(placed.Body))
	assert.Contains(t, string(placed.Body), `"status":"filled"`)
	assert.Contains(t, string(placed.Body), `"fillPrice":105`)
	assert.Contains(t, string(placed.Body), `"reason":"order"`)

	after := paperAccount(t, admin)
	assert.InDelta(t, 10000-1050-1.05, after.Account.Cash, 1e-6, "price plus 0.1 % fee")
	require.Len(t, after.Positions, 1)
	assert.Equal(t, 10.0, after.Positions[0].Quantity)
	assert.Equal(t, 105.0, after.Positions[0].AvgPrice)
	require.NotNil(t, after.Positions[0].TakeProfit)
	assert.Equal(t, 120.0, *after.Positions[0].TakeProfit)

	closed := admin.Do(http.MethodPost, "/api/v1/paper/positions/BTCUSDT/close", nil)
	require.Equal(t, http.StatusOK, closed.Status, string(closed.Body))
	assert.Contains(t, string(closed.Body), `"reason":"close"`)
	assert.Empty(t, paperAccount(t, admin).Positions)

	history := admin.Do(http.MethodGet, "/api/v1/paper/history", nil)
	assert.Contains(t, string(history.Body), `"side":"sell"`)
	assert.Contains(t, string(history.Body), `"side":"buy"`)
}

func TestPaperOrdersBeyondTheBalanceAreRejected(t *testing.T) {
	_, admin, _ := marketServer(t)

	tooBig := admin.Do(http.MethodPost, "/api/v1/paper/orders", map[string]any{"symbol": "BTCUSDT", "side": "buy", "type": "market", "quantity": 1000})
	assert.Equal(t, http.StatusConflict, tooBig.Status)
	assert.Equal(t, "paper.insufficient_funds", tooBig.ErrorCode())

	tooShort := admin.Do(http.MethodPost, "/api/v1/paper/orders", map[string]any{"symbol": "BTCUSDT", "side": "sell", "type": "market", "quantity": 200})
	assert.Equal(t, http.StatusConflict, tooShort.Status, "shorts are limited to the account value")

	short := admin.Do(http.MethodPost, "/api/v1/paper/orders", map[string]any{"symbol": "BTCUSDT", "side": "sell", "type": "market", "quantity": 10})
	require.Equal(t, http.StatusCreated, short.Status, string(short.Body))
	assert.Equal(t, -10.0, paperAccount(t, admin).Positions[0].Quantity)
	assert.InDelta(t, 10000+1050-1.05, paperAccount(t, admin).Account.Cash, 1e-6, "a short sale adds its proceeds minus the fee")
}

func TestPaperOrderInputIsValidated(t *testing.T) {
	_, admin, _ := marketServer(t)
	cases := map[string]map[string]any{
		"quantity":   {"symbol": "BTCUSDT", "side": "buy", "type": "market", "quantity": 0},
		"limitPrice": {"symbol": "BTCUSDT", "side": "buy", "type": "limit", "quantity": 1},
		"takeProfit": {"symbol": "BTCUSDT", "side": "buy", "type": "market", "quantity": 1, "takeProfit": 90},
		"stopLoss":   {"symbol": "BTCUSDT", "side": "sell", "type": "market", "quantity": 1, "stopLoss": 90},
	}
	for field, body := range cases {
		response := admin.Do(http.MethodPost, "/api/v1/paper/orders", body)
		assert.Equal(t, http.StatusBadRequest, response.Status, field)
		assert.Contains(t, string(response.Body), `"field":"`+field+`"`, field)
	}
	unknown := admin.Do(http.MethodPost, "/api/v1/paper/orders", map[string]any{"symbol": "NOPEUSDT", "side": "buy", "type": "market", "quantity": 1})
	assert.Equal(t, http.StatusNotFound, unknown.Status)
}

func TestPaperLimitOrdersAndBracketsFillInTheBackground(t *testing.T) {
	_, admin, provider := marketServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stream := admin.OpenStream(ctx, "/api/v1/paper/stream")
	defer func() { _ = stream.Body.Close() }()
	require.Equal(t, http.StatusOK, stream.StatusCode)
	reader := bufio.NewReader(stream.Body)

	placed := admin.Do(http.MethodPost, "/api/v1/paper/orders", map[string]any{"symbol": "BTCUSDT", "side": "buy", "type": "limit", "quantity": 5, "limitPrice": 100, "takeProfit": 110})
	require.Equal(t, http.StatusCreated, placed.Status, string(placed.Body))
	assert.Contains(t, string(placed.Body), `"status":"open"`)
	assert.Contains(t, provider.WaitForSubscribe(t), "btcusdt@kline_1m", "the engine watches the symbol")

	// The first update only sets the starting point (an earlier low must not fill a new order);
	// the second one dips to 99.5 and reaches the limit of 100.
	provider.Push(t, "btcusdt@kline_1m", kline(1_700_000_040_000, 101, 101.5, 101))
	provider.Push(t, "btcusdt@kline_1m", kline(1_700_000_040_000, 101, 101.5, 99.5))
	name, data := readEvent(t, reader)
	for name != "paper" {
		name, data = readEvent(t, reader)
	}
	assert.Contains(t, data, `"kind":"fill"`)
	assert.Contains(t, data, `"price":100`)
	snapshot := paperAccount(t, admin)
	require.Len(t, snapshot.Positions, 1)
	assert.Equal(t, 5.0, snapshot.Positions[0].Quantity)
	assert.Empty(t, snapshot.Orders)

	provider.Push(t, "btcusdt@kline_1m", kline(1_700_000_100_000, 109, 111, 104)) // reaches the take-profit
	name, data = readEvent(t, reader)
	for name != "paper" {
		name, data = readEvent(t, reader)
	}
	assert.Contains(t, data, `"reason":"takeProfit"`)
	assert.Empty(t, paperAccount(t, admin).Positions)
	assert.InDelta(t, 10000+50-0.5-0.55, paperAccount(t, admin).Account.Cash, 1e-6, "profit of 10 per unit minus both fees")
}

func TestPaperOrdersCanBeCancelledOnlyByTheirOwnerAndTheAccountReset(t *testing.T) {
	server, admin, _ := marketServer(t)
	colleague := colleagueClient(t, server, admin, "colleague")
	placed := admin.Do(http.MethodPost, "/api/v1/paper/orders", map[string]any{"symbol": "BTCUSDT", "side": "sell", "type": "limit", "quantity": 1, "limitPrice": 150})
	require.Equal(t, http.StatusCreated, placed.Status, string(placed.Body))
	orderID := paperAccount(t, admin).Orders[0].ID

	assert.Equal(t, http.StatusNotFound, colleague.Do(http.MethodDelete, "/api/v1/paper/orders/"+orderID, nil).Status)
	assert.Empty(t, paperAccount(t, colleague).Orders)
	cancelled := admin.Do(http.MethodDelete, "/api/v1/paper/orders/"+orderID, nil)
	require.Equal(t, http.StatusOK, cancelled.Status)
	assert.Contains(t, string(cancelled.Body), `"status":"cancelled"`)
	assert.Equal(t, http.StatusNotFound, admin.Do(http.MethodDelete, "/api/v1/paper/orders/"+orderID, nil).Status)

	require.Equal(t, http.StatusCreated, admin.Do(http.MethodPost, "/api/v1/paper/orders", map[string]any{"symbol": "BTCUSDT", "side": "buy", "type": "market", "quantity": 1}).Status)
	reset := admin.Do(http.MethodPost, "/api/v1/paper/reset", map[string]any{"startingBalance": 50000})
	require.Equal(t, http.StatusOK, reset.Status, string(reset.Body))
	after := paperAccount(t, admin)
	assert.Equal(t, 50000.0, after.Account.Cash)
	assert.Empty(t, after.Positions)
	assert.Equal(t, http.StatusBadRequest, admin.Do(http.MethodPost, "/api/v1/paper/reset", map[string]any{"startingBalance": 5}).Status)
}

func TestPaperBracketsCanBeChangedOnAPosition(t *testing.T) {
	_, admin, _ := marketServer(t)
	require.Equal(t, http.StatusCreated, admin.Do(http.MethodPost, "/api/v1/paper/orders", map[string]any{"symbol": "BTCUSDT", "side": "buy", "type": "market", "quantity": 1}).Status)

	set := admin.Do(http.MethodPut, "/api/v1/paper/positions/BTCUSDT/brackets", map[string]any{"takeProfit": 130, "stopLoss": 95})
	require.Equal(t, http.StatusOK, set.Status, string(set.Body))
	assert.Contains(t, string(set.Body), `"stopLoss":95`)
	wrong := admin.Do(http.MethodPut, "/api/v1/paper/positions/BTCUSDT/brackets", map[string]any{"takeProfit": 100, "stopLoss": nil})
	assert.Equal(t, http.StatusBadRequest, wrong.Status, "a long's take-profit must lie above the price")
	cleared := admin.Do(http.MethodPut, "/api/v1/paper/positions/BTCUSDT/brackets", map[string]any{"takeProfit": nil, "stopLoss": nil})
	assert.Contains(t, string(cleared.Body), `"takeProfit":null`)
	assert.Equal(t, http.StatusNotFound, admin.Do(http.MethodPut, "/api/v1/paper/positions/ETHUSDT/brackets", map[string]any{"takeProfit": nil, "stopLoss": nil}).Status)
}
