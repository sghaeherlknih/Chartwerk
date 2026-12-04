import { describe, expect, it } from "vitest";
import type { Candle } from "@/features/chart/types";
import { estimateLiquidations, LEVERAGE_TIERS, liquidationHeatmap, liquidationPrices, liquidationWindow, niceStep, shortfallDays, triangularShare } from "@/features/liquidity/liquidation-model";
import type { HeatmapColumn, OpenInterestPoint } from "@/features/liquidity/types";

/** Synthetic bars around 100 (no real market data). */
function bar(time: number, low: number, high: number, close = 100): Candle {
  return { time, open: close, high, low, close, volume: 1 };
}

const point = (time: number, openInterest: number): OpenInterestPoint => ({ time, openInterest, value: openInterest * 100 });

const sum = (values: ArrayLike<number>) => Array.from(values).reduce((total, value) => total + value, 0);

/** Value of the buckets of one side of a column that lie between two prices (bucket edges). */
function between(column: HeatmapColumn, side: "lower" | "upper", low: number, high: number): number {
  const from = side === "lower" ? column.lowerFrom : column.upperFrom;
  let total = 0;
  Array.from(column[side]).forEach((value, index) => {
    const price = (from + index + 0.5) * column.step;
    if (price > low && price < high) total += value;
  });
  return total;
}

const share = (leverage: number) => LEVERAGE_TIERS.find((tier) => tier.leverage === leverage)!.share;

// Open interest grows by 100 contracts in a bar from 99.8 to 100.2 around 100 (a value of
// 10,000), stays, then shrinks by a tenth of 1,100; the third bar dips to 99.4, the fourth rises
// to 101.6.
const points = [point(0, 1000), point(900, 1100), point(1800, 1100), point(2700, 1000)];
const bars = [bar(0, 99.8, 100.2), bar(900, 99.8, 100.2), bar(1800, 99.4, 100.2), bar(2700, 99.9, 101.6)];
const SHRUNK = 1000 / 1100;

describe("liquidation model", () => {
  it("places the liquidation of a 10x position 9.5 % from the entry", () => {
    const { long, short } = liquidationPrices(100, 10);
    expect(long).toBeCloseTo(90.5, 9);
    expect(short).toBeCloseTo(109.5, 9);
  });

  it("assumes leverages that add up to all new positions", () => {
    expect(LEVERAGE_TIERS.reduce((total, tier) => total + tier.share, 0)).toBeCloseTo(1, 12);
  });

  it("reads finer open interest for short lookbacks and coarser readings beyond the provider's month", () => {
    expect(liquidationWindow(1)).toEqual({ period: "5m", seconds: 300, points: 288 });
    expect(liquidationWindow(2)).toEqual({ period: "5m", seconds: 300, points: 576 });
    expect(liquidationWindow(7)).toEqual({ period: "15m", seconds: 900, points: 672 });
    expect(liquidationWindow(29)).toEqual({ period: "1h", seconds: 3600, points: 696 });
    expect(liquidationWindow(30)).toEqual({ period: "4h", seconds: 14_400, points: 180 });
    expect(liquidationWindow(150)).toEqual({ period: "4h", seconds: 14_400, points: 900 });
    expect(liquidationWindow(151)).toEqual({ period: "12h", seconds: 43_200, points: 302 });
    expect(liquidationWindow(365)).toEqual({ period: "12h", seconds: 43_200, points: 730 });
    expect(liquidationWindow(0).points).toBe(288);
    expect(liquidationWindow(400).points).toBe(730);
  });

  it("never asks for more than 1000 readings or bars", () => {
    for (let days = 1; days <= 365; days++) {
      // The bars of the readings' period: one more than readings, for the bar of the newest one.
      expect(liquidationWindow(days).points + 1, `${days} days`).toBeLessThanOrEqual(1000);
    }
  });

  it("tells how many days the readings reach back when they end before the lookback begins", () => {
    const window = liquidationWindow(60);
    const readings = (count: number) => Array.from({ length: count }, (_, i) => point(i * window.seconds, 1000));

    expect(shortfallDays(readings(window.points), window)).toBeNull();
    // A recording of 34 days: 204 four-hourly readings.
    expect(shortfallDays(readings(34 * 6), window)).toBe(34);
    expect(shortfallDays(readings(34 * 6 + 5), window)).toBe(34);
    expect(shortfallDays(readings(3), window)).toBe(0);
    expect(shortfallDays([], window)).toBeNull();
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

  it("spreads entries over a bar with most of them near its typical price", () => {
    expect(triangularShare(0, 0, 1, 4)).toBe(0);
    expect(triangularShare(1, 0, 1, 4)).toBeCloseTo(0.25, 12);
    expect(triangularShare(2.5, 0, 1, 4)).toBeCloseTo(0.8125, 12);
    expect(triangularShare(4, 0, 1, 4)).toBe(1);
    // The peak may lie at an end.
    expect(triangularShare(1, 0, 0, 2)).toBeCloseTo(0.75, 12);
    expect(triangularShare(1, 0, 2, 2)).toBeCloseTo(0.25, 12);
  });

  it("opens the grown open interest on both sides, one band per leverage as high as the bar", () => {
    const model = estimateLiquidations(points, bars, 900)!;
    const [first, second] = model.heatmap.columns;

    expect(model.step).toBeCloseTo(0.05, 12);
    expect(first.time).toBe(900);
    expect(sum(first.lower)).toBeCloseTo(10_000, 0);
    expect(sum(first.upper)).toBeCloseTo(10_000, 0);
    // 10x longs are liquidated 9.5 % below their entry: the band from 99.8 to 100.2 lies at 90.3 to 90.7.
    expect(between(first, "lower", 90.3, 90.7)).toBeCloseTo(10_000 * share(10), 0);
    expect(between(first, "lower", 80.3, 80.7)).toBeCloseTo(10_000 * share(5), 0);
    expect(between(first, "lower", 98.3, 98.7)).toBeCloseTo(10_000 * share(50), 0);
    expect(between(first, "upper", 101.25, 101.75)).toBeCloseTo(10_000 * share(50), 0);
    expect(between(first, "upper", 109.25, 109.75)).toBeCloseTo(10_000 * share(10), 0);
    // Most of a band lies around the typical price (100): 90.5 for the 10x longs.
    expect(between(first, "lower", 90.45, 90.55)).toBeGreaterThan(3 * between(first, "lower", 90.3, 90.4));
    expect(sum(second.lower)).toBeCloseTo(10_000, 0);
  });

  it("removes the levels the price reached and shrinks the rest when positions are closed", () => {
    const model = estimateLiquidations(points, bars, 900)!;
    const third = model.heatmap.columns[2];

    expect(model.heatmap.columns).toHaveLength(3);
    expect(model.heatmap).toMatchObject({ period: 900, extendLast: true });
    expect(model.heatmap.reference).toBeGreaterThan(0);
    expect(third.time).toBe(2700);
    // The dip to 99.4 liquidated the 100x longs above it; then a tenth of 1,100 contracts closed.
    expect(between(third, "lower", 99.4, 200)).toBe(0);
    const left = 10_000 * share(100) * triangularShare(99.4, 99.8 * 0.995, 100 * 0.995, 100.2 * 0.995);
    expect(sum(third.lower)).toBeCloseTo((10_000 * (1 - share(100)) + left) * SHRUNK, 0);
    // The model itself keeps the levels open at the newest reading, before its bar traded.
    expect(sum(third.upper)).toBeCloseTo(10_000 * SHRUNK, 0);
    expect(model).toMatchObject({ period: 900, lastTime: 2700, laterBars: [bars[3]] });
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

    // 10 new contracts at 120: the 5x longs are liquidated at 96.6, the 10x longs at 108.6.
    expect(column.lowerFrom).toBe(1932);
    expect(between(column, "lower", 108.6, 108.65)).toBeCloseTo(1200 * share(10), 3);
    expect(sum(column.lower)).toBeCloseTo(1200, 3);
  });

  // Readings at 0, 900 and, after two missing ones, 3600: three bars lie between the last two.
  const gapBars = [bar(0, 99.8, 100.2), bar(900, 99.9, 100.1), bar(1800, 98, 100.1), bar(2700, 99.5, 100.5, 100.2)];

  it("ends the levels every bar between two readings reached where readings are missing", () => {
    const model = estimateLiquidations([point(0, 1000), point(900, 1100), point(3600, 1100)], gapBars, 900)!;
    const [first, second] = model.heatmap.columns;

    expect(model.heatmap.columns.map((column) => column.time)).toEqual([900, 3600]);
    // The 100x longs (99.3 to 99.7) are reached by the dip at 1800, the 100x shorts in part by the high at 2700.
    expect(between(first, "lower", 99.2, 99.8)).toBeGreaterThan(0);
    expect(between(second, "lower", 98, 200)).toBe(0);
    expect(between(first, "upper", 100.25, 100.5)).toBeGreaterThan(0);
    expect(between(second, "upper", 0, 100.5)).toBe(0);
  });

  it("spreads positions opened while readings were missing over the range of all bars in between", () => {
    const model = estimateLiquidations([point(0, 1000), point(900, 1000), point(3600, 1100)], gapBars, 900)!;
    const second = model.heatmap.columns[1];

    // The 5x longs of entries as low as 98 lie from 78.89 on, in bucket 1577 of 0.05.
    expect(second.lowerFrom).toBe(1577);
    // 100 contracts at the typical price of the whole range, on both sides.
    const typical = (100.5 + 98 + 100.2) / 3;
    expect(sum(second.lower)).toBeCloseTo(100 * typical, 0);
    expect(sum(second.upper)).toBeCloseTo(100 * typical, 0);
  });

  it("needs two readings and a price", () => {
    expect(estimateLiquidations([point(0, 1000)], bars, 900)).toBeNull();
    expect(estimateLiquidations(points, [], 900)).toBeNull();
  });
});

describe("liquidation heatmap of a chart", () => {
  const model = estimateLiquidations(points, bars, 900)!;
  const newestOf = (columns: HeatmapColumn[]) => columns[columns.length - 1];

  it("takes what the bar of the newest reading reached out of the open levels", () => {
    const heatmap = liquidationHeatmap(model, [], 900);

    const open = newestOf(heatmap.columns);
    // The newest bar rose to 101.6: the 100x and 75x shorts are gone, of the 50x shorts only those above it are left.
    expect(between(open, "upper", 0, 101.6)).toBe(0);
    const left = 10_000 * share(50) * (1 - triangularShare(101.6, 99.8 * 1.015, 100 * 1.015, 100.2 * 1.015));
    expect(sum(open.upper)).toBeCloseTo((10_000 * (share(5) + share(10) + share(20) + share(25)) + left) * SHRUNK, 0);
    expect(heatmap.columns.slice(0, 2)).toEqual(model.heatmap.columns.slice(0, 2));
    expect(heatmap).toMatchObject({ period: 900, extendLast: true, reference: model.heatmap.reference });
    expect(sum(newestOf(model.heatmap.columns).upper), "the model stays as it was").toBeCloseTo(10_000 * SHRUNK, 0);
  });

  it("lets the bars of a chart with longer or equal bars change only the open levels", () => {
    const heatmap = liquidationHeatmap(model, [bar(2600, 99, 110), bar(2760, 100, 104)], 900);

    const open = newestOf(heatmap.columns);
    // The bar at 2760 rose to 104: the 25x shorts are gone too. The bar before the newest reading is ignored.
    expect(between(open, "upper", 0, 104)).toBe(0);
    expect(sum(open.upper)).toBeCloseTo(10_000 * (share(5) + share(10) + share(20)) * SHRUNK, 0);
    expect(sum(open.lower)).toBeCloseTo(sum(newestOf(model.heatmap.columns).lower), 3);
    expect(heatmap.columns).toHaveLength(3);
    expect(heatmap.columns[0]).toBe(model.heatmap.columns[0]);
  });

  it("ends a level at the shorter bar that reached it", () => {
    // One-minute bars in the first column (900 to 1800): the second dips to 99.6.
    const minutes = [bar(900, 99.9, 100.1), bar(960, 99.6, 100.1), bar(1020, 99.9, 100.1), bar(1080, 99.9, 100.1)];

    const heatmap = liquidationHeatmap(model, minutes, 60);

    expect(heatmap.columns.map((column) => column.time)).toEqual([900, 1020, 1800, 2700]);
    const [before, after, next] = heatmap.columns;
    expect(before).toBe(model.heatmap.columns[0]);
    expect(between(before, "lower", 99.6, 200)).toBeGreaterThan(0);
    expect(between(after, "lower", 99.6, 200)).toBe(0);
    expect(sum(after.lower)).toBeCloseTo(sum(before.lower) - between(before, "lower", 99.6, 200), 3);
    expect(sum(after.upper)).toBeCloseTo(sum(before.upper), 3);
    expect(next).toBe(model.heatmap.columns[1]);
  });

  it("takes what the forming bar reaches out at once", () => {
    const minutes = [bar(900, 99.9, 100.1), bar(960, 99.6, 100.1)];

    const heatmap = liquidationHeatmap(model, minutes, 60);

    expect(heatmap.columns.map((column) => column.time)).toEqual([900, 960, 1800, 2700]);
    expect(between(heatmap.columns[1], "lower", 99.6, 200)).toBe(0);
  });

  it("leaves a level reached in the last bar before a reading to that reading", () => {
    const minutes = [bar(1680, 99.9, 100.1), bar(1740, 99.6, 100.1), bar(1800, 99.9, 100.1)];

    expect(liquidationHeatmap(model, minutes, 60).columns.map((column) => column.time)).toEqual([900, 1800, 2700]);
  });

  it("keeps the parts of a column while its bars stay the same", () => {
    const minutes = [bar(900, 99.9, 100.1), bar(960, 99.6, 100.1), bar(1020, 99.9, 100.1), bar(1800, 99.9, 100.1)];
    const first = liquidationHeatmap(model, minutes, 60);

    // A tick replaces the forming bar only.
    const second = liquidationHeatmap(model, [...minutes.slice(0, 3), bar(1800, 99.85, 100.1)], 60);

    expect(second.columns[1]).toBe(first.columns[1]);
    expect(second.columns.map((column) => column.time)).toEqual(first.columns.map((column) => column.time));
  });
});
