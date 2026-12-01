/**
 * Backtest engine: runs entry and exit signals over bars and reports trades, the equity curve and
 * the usual metrics. Signals are judged at a bar's close and executed at the next bar's open, so
 * a strategy never trades on a price it could not have seen. Stop-loss and take-profit are checked
 * inside each bar (stop-loss first when both are reached, the cautious reading).
 */
import type { Candle } from "@/features/chart/types";

/** One flag per bar for each kind of signal. */
export type Signals = {
  longEntry: boolean[];
  longExit: boolean[];
  shortEntry: boolean[];
  shortExit: boolean[];
};

export type Direction = "long" | "short" | "both";

export type BacktestSettings = {
  initialCapital: number;
  /** Share of the account value put into each trade, in percent. */
  positionSizePercent: number;
  /** Fee per fill as a share of the traded value (0.001 = 0.1 %). */
  feeRate: number;
  direction: Direction;
  stopLossPercent: number | null;
  takeProfitPercent: number | null;
};

export const DEFAULT_BACKTEST_SETTINGS: BacktestSettings = {
  initialCapital: 10_000,
  positionSizePercent: 100,
  feeRate: 0.001,
  direction: "long",
  stopLossPercent: null,
  takeProfitPercent: null,
};

export type ExitReason = "signal" | "stopLoss" | "takeProfit" | "end";

export type Trade = {
  direction: "long" | "short";
  entryIndex: number;
  entryTime: number;
  entryPrice: number;
  exitIndex: number;
  exitTime: number;
  exitPrice: number;
  quantity: number;
  /** Profit after both fees. */
  pnl: number;
  /** Profit relative to the traded value at entry, in percent. */
  pnlPercent: number;
  fees: number;
  exitReason: ExitReason;
};

export type Metrics = {
  netProfit: number;
  netProfitPercent: number;
  trades: number;
  wins: number;
  losses: number;
  winRate: number;
  /** Gross profit divided by gross loss; Infinity without losing trades, 0 without trades. */
  profitFactor: number;
  maxDrawdown: number;
  maxDrawdownPercent: number;
  averageTrade: number;
  averageWin: number;
  averageLoss: number;
  largestWin: number;
  largestLoss: number;
  totalFees: number;
  buyAndHoldPercent: number;
  /** Share of bars with an open position, in percent. */
  exposurePercent: number;
};

export type BacktestResult = { trades: Trade[]; equity: number[]; metrics: Metrics };

type Open = { direction: "long" | "short"; entryIndex: number; entryPrice: number; quantity: number; entryFee: number };

export function runBacktest(candles: readonly Candle[], signals: Signals, settings: BacktestSettings): BacktestResult {
  const trades: Trade[] = [];
  const equity: number[] = [];
  let cash = settings.initialCapital;
  let open: Open | null = null;
  let pendingEntry: "long" | "short" | null = null;
  let pendingExit = false;
  let barsInMarket = 0;
  const allowLong = settings.direction !== "short";
  const allowShort = settings.direction !== "long";

  const enter = (direction: "long" | "short", index: number, price: number) => {
    const value = (cash * Math.min(100, Math.max(0, settings.positionSizePercent))) / 100;
    const quantity = value / (price * (1 + settings.feeRate));
    if (!(quantity > 0)) return;
    const fee = quantity * price * settings.feeRate;
    cash += direction === "long" ? -(quantity * price) - fee : quantity * price - fee;
    open = { direction, entryIndex: index, entryPrice: price, quantity, entryFee: fee };
  };
  const exit = (index: number, price: number, reason: ExitReason) => {
    const position = open as Open | null;
    if (!position) return;
    const fee = position.quantity * price * settings.feeRate;
    cash += position.direction === "long" ? position.quantity * price - fee : -(position.quantity * price) - fee;
    const gross = (price - position.entryPrice) * position.quantity * (position.direction === "long" ? 1 : -1);
    const pnl = gross - position.entryFee - fee;
    trades.push({
      direction: position.direction,
      entryIndex: position.entryIndex,
      entryTime: candles[position.entryIndex].time,
      entryPrice: position.entryPrice,
      exitIndex: index,
      exitTime: candles[index].time,
      exitPrice: price,
      quantity: position.quantity,
      pnl,
      pnlPercent: (pnl / (position.entryPrice * position.quantity)) * 100,
      fees: position.entryFee + fee,
      exitReason: reason,
    });
    open = null;
  };

  candles.forEach((bar, i) => {
    // Orders decided at the previous close are executed at this bar's open.
    if (pendingExit) {
      exit(i, bar.open, "signal");
    }
    if (pendingEntry && !open) {
      enter(pendingEntry, i, bar.open);
    }
    pendingExit = false;
    pendingEntry = null;

    // Stop-loss and take-profit inside the bar.
    const position = open as Open | null;
    if (position) {
      const long = position.direction === "long";
      const stop = settings.stopLossPercent ? position.entryPrice * (1 + ((long ? -1 : 1) * settings.stopLossPercent) / 100) : null;
      const target = settings.takeProfitPercent ? position.entryPrice * (1 + ((long ? 1 : -1) * settings.takeProfitPercent) / 100) : null;
      if (stop !== null && (long ? bar.low <= stop : bar.high >= stop)) {
        exit(i, long ? Math.min(stop, bar.open) : Math.max(stop, bar.open), "stopLoss");
      } else if (target !== null && (long ? bar.high >= target : bar.low <= target)) {
        exit(i, long ? Math.max(target, bar.open) : Math.min(target, bar.open), "takeProfit");
      }
    }

    // Signals at the close decide what happens at the next open.
    const current = open as Open | null;
    if (i < candles.length - 1) {
      if (current?.direction === "long") {
        const reverse = allowShort && signals.shortEntry[i];
        if (signals.longExit[i] || reverse) {
          pendingExit = true;
          pendingEntry = reverse ? "short" : null;
        }
      } else if (current?.direction === "short") {
        const reverse = allowLong && signals.longEntry[i];
        if (signals.shortExit[i] || reverse) {
          pendingExit = true;
          pendingEntry = reverse ? "long" : null;
        }
      } else if (allowLong && signals.longEntry[i]) {
        pendingEntry = "long";
      } else if (allowShort && signals.shortEntry[i]) {
        pendingEntry = "short";
      }
    }

    const marked = open as Open | null;
    if (marked) barsInMarket += 1;
    equity.push(cash + (marked ? marked.quantity * bar.close * (marked.direction === "long" ? 1 : -1) : 0));
  });

  if (open && candles.length > 0) {
    const last = candles.length - 1;
    exit(last, candles[last].close, "end");
    equity[last] = cash;
  }
  return { trades, equity, metrics: metricsOf(trades, equity, candles, settings.initialCapital, barsInMarket) };
}

function metricsOf(trades: readonly Trade[], equity: readonly number[], candles: readonly Candle[], initialCapital: number, barsInMarket: number): Metrics {
  const wins = trades.filter((trade) => trade.pnl > 0);
  const losses = trades.filter((trade) => trade.pnl <= 0);
  const grossProfit = wins.reduce((total, trade) => total + trade.pnl, 0);
  const grossLoss = -losses.reduce((total, trade) => total + trade.pnl, 0);
  const final = equity.at(-1) ?? initialCapital;
  let peak = initialCapital;
  let maxDrawdown = 0;
  let maxDrawdownPercent = 0;
  for (const value of equity) {
    peak = Math.max(peak, value);
    const drawdown = peak - value;
    if (drawdown > maxDrawdown) maxDrawdown = drawdown;
    if (peak > 0) maxDrawdownPercent = Math.max(maxDrawdownPercent, (drawdown / peak) * 100);
  }
  const first = candles[0];
  const last = candles.at(-1);
  return {
    netProfit: final - initialCapital,
    netProfitPercent: ((final - initialCapital) / initialCapital) * 100,
    trades: trades.length,
    wins: wins.length,
    losses: losses.length,
    winRate: trades.length ? (wins.length / trades.length) * 100 : 0,
    profitFactor: trades.length === 0 ? 0 : grossLoss === 0 ? Infinity : grossProfit / grossLoss,
    maxDrawdown,
    maxDrawdownPercent,
    averageTrade: trades.length ? (grossProfit - grossLoss) / trades.length : 0,
    averageWin: wins.length ? grossProfit / wins.length : 0,
    averageLoss: losses.length ? -grossLoss / losses.length : 0,
    largestWin: wins.reduce((best, trade) => Math.max(best, trade.pnl), 0),
    largestLoss: losses.reduce((worst, trade) => Math.min(worst, trade.pnl), 0),
    totalFees: trades.reduce((total, trade) => total + trade.fees, 0),
    buyAndHoldPercent: first && last && first.close > 0 ? (last.close / first.close - 1) * 100 : 0,
    exposurePercent: candles.length ? (barsInMarket / candles.length) * 100 : 0,
  };
}

/** True where `a` moves from at or below `b` to above it. Constants may stand in for series. */
export function crossover(a: readonly number[] | number, b: readonly number[] | number, length: number): boolean[] {
  const at = (series: readonly number[] | number, i: number) => (typeof series === "number" ? series : series[i]);
  return Array.from({ length }, (_, i) => i > 0 && at(a, i - 1) <= at(b, i - 1) && at(a, i) > at(b, i));
}

/** True where `a` moves from at or above `b` to below it. */
export function crossunder(a: readonly number[] | number, b: readonly number[] | number, length: number): boolean[] {
  const at = (series: readonly number[] | number, i: number) => (typeof series === "number" ? series : series[i]);
  return Array.from({ length }, (_, i) => i > 0 && at(a, i - 1) >= at(b, i - 1) && at(a, i) < at(b, i));
}
