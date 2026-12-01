import { describe, expect, it } from "vitest";
import type { Candle } from "@/features/chart/types";
import { atr, change, ema, highest, hma, lowest, rma, rsi, sma, sourceOf, stdev, stochastic, sum, trueRange, wma } from "@/features/indicators/math";

const values = [1, 2, 3, 4, 5, 6];

function expectSeries(actual: number[], expected: (number | null)[]) {
  expect(actual).toHaveLength(expected.length);
  expected.forEach((value, i) => {
    if (value === null) {
      expect(actual[i], `index ${i}`).toBeNaN();
    } else {
      expect(actual[i], `index ${i}`).toBeCloseTo(value, 10);
    }
  });
}

function candle(open: number, high: number, low: number, close: number, volume = 1, time = 0): Candle {
  return { time, open, high, low, close, volume };
}

describe("moving averages", () => {
  it("computes the simple moving average after enough values", () => {
    expectSeries(sma(values, 3), [null, null, 2, 3, 4, 5]);
  });

  it("seeds the EMA with the SMA and smooths with 2/(n+1)", () => {
    // alpha = 0.5: seed (1+2+3)/3 = 2, then 0.5·4 + 0.5·2 = 3, 0.5·5 + 0.5·3 = 4, ...
    expectSeries(ema(values, 3), [null, null, 2, 3, 4, 5]);
    expectSeries(ema([2, 4, 6, 8], 2), [null, 3, 5, 7]);
  });

  it("smooths Wilder's average with 1/n", () => {
    // seed (2+4)/2 = 3, then 3 + (6−3)/2 = 4.5, then 4.5 + (8−4.5)/2 = 6.25
    expectSeries(rma([2, 4, 6, 8], 2), [null, 3, 4.5, 6.25]);
  });

  it("weights the newest value most in the WMA", () => {
    // (1·1 + 2·2 + 3·3) / 6 = 14/6
    expectSeries(wma([1, 2, 3], 3), [null, null, 14 / 6]);
  });

  it("chains through leading NaNs of an earlier calculation", () => {
    expectSeries(sma([NaN, NaN, 2, 4, 6], 2), [null, null, null, 3, 5]);
  });

  it("returns only NaN when there are too few values", () => {
    expectSeries(ema([1, 2], 5), [null, null]);
    expectSeries(sma([], 3), []);
  });

  it("produces a Hull average that follows a straight trend without lag", () => {
    const line = Array.from({ length: 40 }, (_, i) => i);
    const hull = hma(line, 9);
    expect(hull[39]).toBeCloseTo(39, 6);
    expect(hull.slice(0, 9).every(Number.isNaN)).toBe(true);
  });
});

describe("statistics", () => {
  it("computes the population standard deviation", () => {
    // values 2, 4, 6 → mean 4, variance (4 + 0 + 4) / 3
    expectSeries(stdev([2, 4, 6], 3), [null, null, Math.sqrt(8 / 3)]);
  });

  it("tracks rolling highs, lows, sums and changes", () => {
    expectSeries(highest([3, 1, 4, 1, 5], 2), [null, 3, 4, 4, 5]);
    expectSeries(lowest([3, 1, 4, 1, 5], 2), [null, 1, 1, 1, 1]);
    expectSeries(sum([1, 2, 3, 4], 2), [null, 3, 5, 7]);
    expectSeries(change([1, 4, 9], 1), [null, 3, 5]);
  });

  it("places a value within its high/low range", () => {
    expectSeries(stochastic([5, 10], [10, 10], [0, 0], 2), [null, 100]);
    expectSeries(stochastic([5, 5], [5, 5], [5, 5], 2), [null, 50]);
  });
});

describe("range and strength", () => {
  it("takes gaps to the previous close into the true range", () => {
    const candles = [candle(10, 12, 9, 11), candle(14, 15, 13.5, 14.5), candle(11, 12, 10, 10.5)];

    expectSeries(trueRange(candles), [3, 4, 4.5]);
    expectSeries(atr(candles, 2), [null, 3.5, 4]);
  });

  it("computes the RSI with Wilder smoothing", () => {
    // changes: +1, +1, −1, +1 → length 2: avg gain seed (1+1)/2 = 1, avg loss 0 → RSI 100,
    // then gain 0.5, loss 0.5 → 50, then gain 0.75, loss 0.25 → 75
    expectSeries(rsi([1, 2, 3, 2, 3], 2), [null, null, 100, 50, 75]);
  });

  it("reports 50 for a flat series instead of dividing by zero", () => {
    expectSeries(rsi([5, 5, 5, 5], 2), [null, null, 50, 50]);
  });
});

describe("sourceOf", () => {
  it("derives every price source from the bar", () => {
    const bars = [candle(1, 4, 0, 3, 7)];

    expect(sourceOf(bars, "open")).toEqual([1]);
    expect(sourceOf(bars, "hl2")).toEqual([2]);
    expect(sourceOf(bars, "hlc3")).toEqual([7 / 3]);
    expect(sourceOf(bars, "ohlc4")).toEqual([2]);
    expect(sourceOf(bars, "volume")).toEqual([7]);
    expect(sourceOf(bars, "close")).toEqual([3]);
  });
});
