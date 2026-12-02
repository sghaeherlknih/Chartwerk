import { describe, expect, it } from "vitest";
import { findCandle, heikinAshi, MAX_CANDLES, mergeCandle, mergeSeries, percentChange, STOCK_MAX_CANDLES } from "@/features/chart/candles";
import type { Candle } from "@/features/chart/types";

function bar(time: number, close = 100, open = 100): Candle {
  return { time, open, high: Math.max(open, close) + 1, low: Math.min(open, close) - 1, close, volume: 1 };
}

describe("mergeCandle", () => {
  it("replaces the forming bar with the same open time", () => {
    const merged = mergeCandle([bar(60), bar(120, 100)], bar(120, 105));

    expect(merged).toHaveLength(2);
    expect(merged[1].close).toBe(105);
  });

  it("appends a newer bar", () => {
    expect(mergeCandle([bar(60)], bar(120)).map((c) => c.time)).toEqual([60, 120]);
  });

  it("ignores late updates older than the last bar", () => {
    const candles = [bar(60), bar(120)];

    expect(mergeCandle(candles, bar(60, 999))).toBe(candles);
  });

  it("starts a series from nothing", () => {
    expect(mergeCandle([], bar(60))).toEqual([bar(60)]);
  });
});

describe("mergeSeries", () => {
  it("combines pages into one sorted series without duplicates, newer data winning", () => {
    const merged = mergeSeries([bar(120, 1), bar(180, 1)], [bar(60, 2), bar(120, 2)]);

    expect(merged.map((c) => [c.time, c.close])).toEqual([
      [60, 2],
      [120, 2],
      [180, 1],
    ]);
  });

  it("keeps only the newest MAX_CANDLES bars", () => {
    const many = Array.from({ length: MAX_CANDLES + 10 }, (_, i) => bar(i * 60));

    const merged = mergeSeries([], many);

    expect(merged).toHaveLength(MAX_CANDLES);
    expect(merged[0].time).toBe(10 * 60);
  });
});

describe("heikinAshi", () => {
  it("averages each bar and smooths the open", () => {
    const candles: Candle[] = [
      { time: 1, open: 10, high: 14, low: 8, close: 12, volume: 5 },
      { time: 2, open: 12, high: 16, low: 11, close: 15, volume: 6 },
    ];

    const [first, second] = heikinAshi(candles);

    expect(first.close).toBe(11); // (10 + 14 + 8 + 12) / 4
    expect(first.open).toBe(11); // (10 + 12) / 2
    expect(second.open).toBe(11); // (11 + 11) / 2
    expect(second.close).toBe(13.5); // (12 + 16 + 11 + 15) / 4
    expect(second.high).toBe(16);
    expect(second.low).toBe(11);
    expect(second.volume).toBe(6);
  });

  it("returns an empty series for no input", () => {
    expect(heikinAshi([])).toEqual([]);
  });
});

describe("percentChange", () => {
  it("computes the relative change", () => {
    expect(percentChange(100, 105)).toBeCloseTo(5);
    expect(percentChange(100, 95)).toBeCloseTo(-5);
    expect(percentChange(0, 5)).toBe(0);
  });
});

describe("findCandle", () => {
  const candles = [bar(60), bar(120), bar(180), bar(240)];

  it("finds bars by open time", () => {
    expect(findCandle(candles, 60)).toBe(candles[0]);
    expect(findCandle(candles, 180)).toBe(candles[2]);
    expect(findCandle(candles, 240)).toBe(candles[3]);
  });

  it("returns undefined for unknown times and empty series", () => {
    expect(findCandle(candles, 150)).toBeUndefined();
    expect(findCandle([], 60)).toBeUndefined();
  });
});

describe("stock window", () => {
  it("drops the oldest bars beyond the given limit", () => {
    const bars = Array.from({ length: STOCK_MAX_CANDLES }, (_, i) => ({ time: i, open: 1, high: 1, low: 1, close: 1, volume: 1 }));

    const merged = mergeCandle(bars, { time: STOCK_MAX_CANDLES, open: 2, high: 2, low: 2, close: 2, volume: 2 }, STOCK_MAX_CANDLES);

    expect(merged).toHaveLength(STOCK_MAX_CANDLES);
    expect(merged[0].time).toBe(1);
    expect(mergeSeries(bars, [{ time: -1, open: 1, high: 1, low: 1, close: 1, volume: 1 }], STOCK_MAX_CANDLES)[0].time).toBe(0);
  });
});
