/**
 * Paper trading as served by the backend (/api/v1/paper).
 */

export type OrderSide = "buy" | "sell";
export const ORDER_TYPES = ["market", "limit", "stop"] as const;
export type OrderType = (typeof ORDER_TYPES)[number];

export type PaperAccount = { startingBalance: number; cash: number; createdAt: string; resetAt: string };

export type PaperOrder = {
  id: string;
  symbol: string;
  side: OrderSide;
  type: OrderType;
  quantity: number;
  limitPrice: number | null;
  stopPrice: number | null;
  takeProfit: number | null;
  stopLoss: number | null;
  status: "open" | "filled" | "cancelled" | "rejected";
  fillPrice: number | null;
  reason: string;
  createdAt: string;
  closedAt: string | null;
};

/** An open position; a negative quantity is a short. */
export type PaperPosition = {
  symbol: string;
  quantity: number;
  avgPrice: number;
  takeProfit: number | null;
  stopLoss: number | null;
  openedAt: string;
};

export type FillReason = "order" | "takeProfit" | "stopLoss" | "close";

export type PaperFill = {
  id: string;
  orderId: string | null;
  symbol: string;
  side: OrderSide;
  quantity: number;
  price: number;
  fee: number;
  realizedPnl: number;
  reason: FillReason;
  createdAt: string;
};

export type PaperSnapshot = { account: PaperAccount; positions: PaperPosition[]; orders: PaperOrder[] };

export type PaperNotification = { kind: "fill" | "rejected"; fill?: PaperFill; order?: PaperOrder };

export type OrderInput = {
  symbol: string;
  side: OrderSide;
  type: OrderType;
  quantity: number;
  limitPrice?: number;
  stopPrice?: number;
  takeProfit?: number;
  stopLoss?: number;
};

/** The only quote asset the paper account trades in (the backend's rule). */
export const PAPER_QUOTE = "USDT";
export const PAPER_FEE_RATE = 0.001;
export const DEFAULT_STARTING_BALANCE = 10_000;

/** Account value: cash plus every position at its last price (shorts count negative). */
export function equityOf(snapshot: PaperSnapshot, lastPrices: Record<string, number | undefined>): number {
  return snapshot.positions.reduce((total, position) => total + position.quantity * (lastPrices[position.symbol] ?? position.avgPrice), snapshot.account.cash);
}

/** Unrealised profit of a position at a price. */
export function unrealizedOf(position: PaperPosition, price: number): number {
  return position.quantity * (price - position.avgPrice);
}
