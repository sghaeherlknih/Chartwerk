import { describe, expect, it } from "vitest";
import { crossover, crossunder, DEFAULT_BACKTEST_SETTINGS, runBacktest, type Signals } from "@/features/backtest/engine";
import { defaultInputs, findStrategy, STRATEGIES } from "@/features/backtest/strategies";
import { parseStrategyConfig } from "@/features/backtest/use-strategy-tester";
import type { Candle } from "@/features/chart/types";

const NO_FEES = { ...DEFAULT_BACKTEST_SETTINGS, feeRate: 0 };

/** Bars with open = previous close; `closes` drive the prices. */
function bars(closes: number[]): Candle[] {
  return closes.map((close, i) => {
    const open = i === 0 ? close : closes[i - 1];
    return { time: (i + 1) * 60, open, high: Math.max(open, close), low: Math.min(open, close), close, volume: 1 };
  });
}

function signals(length: number, flags: Partial<Record<keyof Signals, number[]>>): Signals {
  const at = (indices: number[] = []) => Array.from({ length }, (_, i) => indices.includes(i));
  return { longEntry: at(flags.longEntry), longExit: at(flags.longExit), shortEntry: at(flags.shortEntry), shortExit: at(flags.shortExit) };
}

describe("runBacktest", () => {
  it("enters and exits at the next bar's open, never at the signal bar", () => {
    const candles = bars([100, 100, 110, 120, 120, 130]);

    const result = runBacktest(candles, signals(6, { longEntry: [1], longExit: [3] }), NO_FEES);

    expect(result.trades).toHaveLength(1);
    const [trade] = result.trades;
    expect([trade.entryIndex, trade.entryPrice, trade.exitIndex, trade.exitPrice]).toEqual([2, 100, 4, 120]);
    expect(trade.pnl).toBeCloseTo(2000); // 10,000 / 100 = 100 units × 20
    expect(trade.pnlPercent).toBeCloseTo(20);
    expect(result.metrics.netProfit).toBeCloseTo(2000);
    expect(result.equity.at(-1)).toBeCloseTo(12000);
    expect(result.equity[3]).toBeCloseTo(12000); // marked at the close while in the market
    expect(result.metrics.exposurePercent).toBeCloseTo((2 / 6) * 100);
  });

  it("charges the fee on both fills", () => {
    const candles = bars([100, 100, 110, 110]);

    // Enter at bar 1's open (100), leave at bar 3's open (110).
    const result = runBacktest(candles, signals(4, { longEntry: [0], longExit: [2] }), { ...DEFAULT_BACKTEST_SETTINGS, feeRate: 0.001 });

    const [trade] = result.trades;
    const quantity = 10_000 / (100 * 1.001);
    expect(trade.quantity).toBeCloseTo(quantity);
    expect(trade.fees).toBeCloseTo(quantity * 100 * 0.001 + quantity * 110 * 0.001);
    expect(trade.pnl).toBeCloseTo(quantity * 10 - trade.fees);
  });

  it("stops out inside a bar, the stop-loss winning over the take-profit", () => {
    const candles: Candle[] = [
      { time: 60, open: 100, high: 100, low: 100, close: 100, volume: 1 },
      { time: 120, open: 100, high: 100, low: 100, close: 100, volume: 1 },
      { time: 180, open: 100, high: 112, low: 94, close: 100, volume: 1 },
    ];

    const result = runBacktest(candles, signals(3, { longEntry: [0] }), { ...NO_FEES, stopLossPercent: 5, takeProfitPercent: 10 });

    expect(result.trades[0]).toMatchObject({ exitReason: "stopLoss", exitPrice: 95, exitIndex: 2 });
  });

  it("takes profit at the target, or at the open if the bar gaps beyond it", () => {
    const candles: Candle[] = [
      { time: 60, open: 100, high: 100, low: 100, close: 100, volume: 1 },
      { time: 120, open: 100, high: 100, low: 100, close: 100, volume: 1 },
      { time: 180, open: 115, high: 118, low: 114, close: 116, volume: 1 },
    ];

    const result = runBacktest(candles, signals(3, { longEntry: [0] }), { ...NO_FEES, takeProfitPercent: 10 });

    expect(result.trades[0]).toMatchObject({ exitReason: "takeProfit", exitPrice: 115 });
  });

  it("trades shorts, reverses with both directions and closes at the end", () => {
    const candles = bars([100, 100, 90, 80, 90, 100, 110]);

    const shortOnly = runBacktest(candles, signals(7, { shortEntry: [1], shortExit: [3] }), { ...NO_FEES, direction: "short" });
    expect(shortOnly.trades[0]).toMatchObject({ direction: "short", entryPrice: 100, exitPrice: 80 });
    expect(shortOnly.trades[0].pnl).toBeCloseTo(2000);

    const both = runBacktest(candles, signals(7, { shortEntry: [1], longEntry: [3] }), { ...NO_FEES, direction: "both" });
    expect(both.trades.map((trade) => [trade.direction, trade.exitReason])).toEqual([
      ["short", "signal"],
      ["long", "end"],
    ]);
    expect(both.trades[1]).toMatchObject({ entryPrice: 80, exitPrice: 110 });

    const longOnly = runBacktest(candles, signals(7, { shortEntry: [1] }), NO_FEES);
    expect(longOnly.trades).toHaveLength(0);
  });

  it("reports drawdown, win rate, profit factor and buy and hold", () => {
    const candles = bars([100, 100, 120, 120, 60, 60, 66]);

    // +2,000 from 100 to 120, then -6,000 from 120 to 60 with the grown account.
    const result = runBacktest(candles, signals(7, { longEntry: [0, 3], longExit: [2, 4] }), NO_FEES);

    expect(result.metrics.trades).toBe(2);
    expect(result.metrics.wins).toBe(1);
    expect(result.metrics.winRate).toBe(50);
    expect(result.metrics.largestWin).toBeCloseTo(2000);
    expect(result.metrics.largestLoss).toBeCloseTo(-6000); // 12,000 at 120 → 100 units × -60
    expect(result.metrics.profitFactor).toBeCloseTo(2000 / 6000);
    expect(result.metrics.maxDrawdownPercent).toBeCloseTo(50);
    expect(result.metrics.buyAndHoldPercent).toBeCloseTo(-34);
    expect(runBacktest(candles, signals(7, {}), NO_FEES).metrics).toMatchObject({ trades: 0, profitFactor: 0, netProfit: 0 });
  });

  it("finds crossings of series and levels", () => {
    expect(crossover([1, 2, 3, 2], [2, 2, 2, 2], 4)).toEqual([false, false, true, false]);
    expect(crossunder([3, 2, 1], 2, 3)).toEqual([false, false, true]);
  });
});

describe("built-in strategies", () => {
  const candles = bars(Array.from({ length: 300 }, (_, i) => 100 + 20 * Math.sin(i / 12) + i * 0.05));

  it.each(STRATEGIES.map((strategy) => strategy.type))("%s gives aligned signals and trades a wave", (type) => {
    const strategy = findStrategy(type)!;
    const output = strategy.signals(candles, defaultInputs(strategy));

    for (const series of Object.values(output)) {
      expect(series).toHaveLength(candles.length);
    }
    const result = runBacktest(candles, output, { ...DEFAULT_BACKTEST_SETTINGS, direction: "both" });
    expect(result.trades.length).toBeGreaterThan(0);
    expect(result.equity).toHaveLength(candles.length);
  });

  it("remembers valid settings and repairs invalid ones", () => {
    const parsed = parseStrategyConfig(
      JSON.stringify({ type: "rsiReversion", inputs: { length: 21, lower: 500 }, settings: { initialCapital: -5, positionSizePercent: 50, direction: "sideways", stopLossPercent: 3 } }),
    );

    expect(parsed.type).toBe("rsiReversion");
    expect(parsed.inputs).toEqual({ length: 21, lower: 30, upper: 70 });
    expect(parsed.settings).toMatchObject({ initialCapital: 10_000, positionSizePercent: 50, direction: "long", stopLossPercent: 3, takeProfitPercent: null });
    expect(parseStrategyConfig("{broken").type).toBe(STRATEGIES[0].type);
    expect(parseStrategyConfig(JSON.stringify({ type: "unknown" })).type).toBe(STRATEGIES[0].type);
  });
});
