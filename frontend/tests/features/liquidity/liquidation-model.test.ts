import { describe, expect, it } from "vitest";
import type { Candle } from "@/features/chart/types";
import { estimateLiquidations, liquidationPrices, liquidationWindow, niceStep, withLaterBars } from "@/features/liquidity/liquidation-model";
import type { HeatmapColumn, OpenInterestPoint } from "@/features/liquidity/types";

/** Synthetic 15-minute bars around 100 (no real market data). */
function bar(time: number, low: number, high: number, close = 100): Candle {
  return { time, open: close, high, low, close, volume: 1 };
}

const point = (time: number, openInterest: number): OpenInterestPoint => ({ time, openInterest, value: openInterest * 100 });

const sum = (values: ArrayLike<number>) => Array.from(values).reduce((total, value) => total + value, 0);

/** Value at a bucket of one side of a column. */
const at = (from: number, values: ArrayLike<number>, bucket: number) => values[bucket - from] ?? 0;

// Open interest grows by 100 contracts at 100 (a value of 10,000), stays, then shrinks by a
// tenth of 1,100; the third bar dips to 99.4, the fourth rises to 101.6.
const points = [point(0, 1000), point(900, 1100), point(1800, 1100), point(2700, 1000)];
const bars = [bar(0, 99.8, 100.2), bar(900, 99.8, 100.2), bar(1800, 99.4, 100.2), bar(2700, 99.9, 101.6)];

describe("liquidation model", () => {
  it("places the liquidation of a 10x position 9.5 % from the entry", () => {
    const { long, short } = liquidationPrices(100, 10);
    expect(long).toBeCloseTo(90.5, 9);
    expect(short).toBeCloseTo(109.5, 9);
  });

  it("reads finer open interest for short lookbacks, within the provider's 30 days", () => {
    expect(liquidationWindow(1)).toEqual({ period: "5m", seconds: 300, points: 288 });
    expect(liquidationWindow(2)).toEqual({ period: "5m", seconds: 300, points: 576 });
    expect(liquidationWindow(7)).toEqual({ period: "15m", seconds: 900, points: 672 });
    expect(liquidationWindow(29)).toEqual({ period: "1h", seconds: 3600, points: 696 });
    expect(liquidationWindow(0).points).toBe(288);
    expect(liquidationWindow(40).points).toBe(696);
  });

  it("puts bucket edges on round prices", () => {
    for (const [value, expected] of [
      [26.9, 25],
      [0.9, 1],
      [0.04, 0.05],
      [3, 2.5],
      [7.6, 10],
      [0.1, 0.1],
    ]) {
      expect(niceStep(value)).toBeCloseTo(expected, 9);
    }
  });

  it("opens the grown open interest on both sides, spread over the leverages", () => {
    const model = estimateLiquidations(points, bars, 900)!;
    const [first, second] = model.heatmap.columns;

    expect(model.step).toBeCloseTo(0.1, 12);
    expect(first.time).toBe(900);
    expect(sum(first.lower)).toBeCloseTo(10_000, 0);
    expect(sum(first.upper)).toBeCloseTo(10_000, 0);
    // 10x at 90.5 (30 %), 25x at 96.5 (30 %), 50x at 98.5 (25 %), 100x at 99.5 (15 %).
    expect(first.lowerFrom).toBe(905);
    expect(at(first.lowerFrom, first.lower, 905)).toBeCloseTo(3000, 0);
    expect(at(first.lowerFrom, first.lower, 965)).toBeCloseTo(3000, 0);
    expect(at(first.lowerFrom, first.lower, 985)).toBeCloseTo(2500, 0);
    expect(at(first.lowerFrom, first.lower, 995)).toBeCloseTo(1500, 0);
    expect(at(first.upperFrom, first.upper, 1005)).toBeCloseTo(1500, 0);
    expect(at(first.upperFrom, first.upper, 1095)).toBeCloseTo(3000, 0);
    expect(sum(second.lower)).toBeCloseTo(10_000, 0);
  });

  it("removes the levels the price reached and shrinks the rest when positions are closed", () => {
    const model = estimateLiquidations(points, bars, 900)!;
    const third = model.heatmap.columns[2];

    expect(model.heatmap.columns).toHaveLength(3);
    expect(model.heatmap).toMatchObject({ period: 900, extendLast: true });
    expect(third.time).toBe(2700);
    // The dip to 99.4 liquidated the 100x longs; then a tenth of 1,100 contracts closed.
    expect(at(third.lowerFrom, third.lower, 995)).toBe(0);
    expect(sum(third.lower)).toBeCloseTo(8500 * (1000 / 1100), 0);
    // The newest bar rose to 101.6: the 100x and 50x shorts are gone from the newest column.
    expect(at(third.upperFrom, third.upper, 1005)).toBe(0);
    expect(at(third.upperFrom, third.upper, 1015)).toBe(0);
    expect(sum(third.upper)).toBeCloseTo(6000 * (1000 / 1100), 0);
  });

  it("lets later bars change only the newest column", () => {
    const model = estimateLiquidations(points, bars, 900)!;

    const updated = withLaterBars(model, [bar(2600, 99, 110), bar(2760, 100, 104)]);

    const newest = updated.heatmap.columns[2];
    expect(at(newest.upperFrom, newest.upper, 1035)).toBe(0);
    expect(sum(newest.upper)).toBeCloseTo(3000 * (1000 / 1100), 0);
    expect(sum(newest.lower), "the bar before the newest reading is ignored").toBeCloseTo(sum(model.heatmap.columns[2].lower), 3);
    expect(updated.heatmap.columns.slice(0, 2)).toEqual(model.heatmap.columns.slice(0, 2));
    expect(sum(model.heatmap.columns[2].upper), "the model itself stays as it was").toBeCloseTo(6000 * (1000 / 1100), 0);
    expect(withLaterBars(model, [bar(100, 0, 1000)])).toBe(model);
  });

  it("opens positions at the readings' price when the bar is missing", () => {
    const model = estimateLiquidations(
      [
        { time: 0, openInterest: 10, value: 1000 },
        { time: 900, openInterest: 20, value: 2400 },
      ],
      [bar(5000, 120, 120, 120)],
      900,
    )!;
    const column: HeatmapColumn = model.heatmap.columns[0];

    // 10 new contracts at 120: the 10x longs are liquidated at 108.6.
    expect(column.lowerFrom).toBe(1086);
    expect(column.lower[0]).toBeCloseTo(360, 3);
    expect(sum(column.lower)).toBeCloseTo(1200, 3);
  });

  it("needs two readings and a price", () => {
    expect(estimateLiquidations([point(0, 1000)], bars, 900)).toBeNull();
    expect(estimateLiquidations(points, [], 900)).toBeNull();
  });
});
