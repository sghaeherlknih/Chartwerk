/**
 * Paper trading fixtures and a fake backend for the paper and ticker routes.
 */
import type { PaperFill, PaperPosition, PaperSnapshot } from "@/features/paper/types";
import { jsonResponse, mockFetchWith, type FetchCall } from "./render";

export const POSITION: PaperPosition = { symbol: "BTCUSDT", quantity: 0.1, avgPrice: 60000, takeProfit: 65000, stopLoss: null, openedAt: "2026-12-01T10:00:00Z" };

export const SNAPSHOT: PaperSnapshot = {
  account: { startingBalance: 10000, cash: 3994, createdAt: "2026-12-01T09:00:00Z", resetAt: "2026-12-01T09:00:00Z" },
  positions: [POSITION],
  orders: [
    {
      id: "8d8d8d8d-8d8d-4d8d-8d8d-8d8d8d8d8d8d",
      symbol: "BTCUSDT",
      side: "sell",
      type: "limit",
      quantity: 0.05,
      limitPrice: 70000,
      stopPrice: null,
      takeProfit: null,
      stopLoss: null,
      status: "open",
      fillPrice: null,
      reason: "",
      createdAt: "2026-12-01T11:00:00Z",
      closedAt: null,
    },
  ],
};

export const FILL: PaperFill = {
  id: "9e9e9e9e-9e9e-4e9e-8e9e-9e9e9e9e9e9e",
  orderId: null,
  symbol: "BTCUSDT",
  side: "buy",
  quantity: 0.1,
  price: 60000,
  fee: 6,
  realizedPnl: 0,
  reason: "order",
  createdAt: "2026-12-01T10:00:00Z",
};

/** Answers the paper routes from `snapshot` and the ticker routes with BTCUSDT at `price`. */
export function paperBackend(snapshot: PaperSnapshot = SNAPSHOT, price = 62000, fills: PaperFill[] = [FILL]): FetchCall[] {
  return mockFetchWith((call) => {
    if (call.url.startsWith("/api/v1/market/tickers")) {
      return jsonResponse(200, { items: [{ symbol: "BTCUSDT", lastPrice: price, openPrice: price, highPrice: price, lowPrice: price, volume: 1, quoteVolume: 1, changePercent: 0 }] });
    }
    if (call.url === "/api/v1/paper/account") return jsonResponse(200, snapshot);
    if (call.url.startsWith("/api/v1/paper/history")) return jsonResponse(200, { items: fills });
    if (call.url === "/api/v1/paper/orders") {
      const body = call.body as { type: string; side: string; quantity: number };
      return jsonResponse(201, {
        order: { ...SNAPSHOT.orders[0], ...body, status: body.type === "market" ? "filled" : "open" },
        fill: body.type === "market" ? { ...FILL, side: body.side, quantity: body.quantity, price } : null,
      });
    }
    if (call.url.endsWith("/brackets")) return jsonResponse(200, { ...POSITION, ...(call.body as object) });
    if (call.url.endsWith("/close")) return jsonResponse(200, { ...FILL, side: "sell", reason: "close" });
    if (call.url === "/api/v1/paper/reset") return jsonResponse(200, snapshot.account);
    if (call.method === "DELETE") return jsonResponse(200, { ...SNAPSHOT.orders[0], status: "cancelled" });
    throw new Error(`Unexpected request to ${call.url}`);
  });
}
