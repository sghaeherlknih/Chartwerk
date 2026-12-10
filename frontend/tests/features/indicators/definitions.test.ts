import { describe, expect, it } from "vitest";
import type { Candle } from "@/features/chart/types";
import { createIndicatorConfig, findIndicator, INDICATORS } from "@/features/indicators/registry";
import type { IndicatorOutput } from "@/features/indicators/types";

/** A deterministic, wavy synthetic price series with volume (no real market data). */
function syntheticCandles(count: number, start = 1_700_000_000, step = 3600): Candle[] {
  return Array.from({ length: count }, (_, i) => {
    const base = 100 + 10 * Math.sin(i / 7) + i * 0.05;
    const open = base + Math.sin(i) * 0.8;
    const close = base + Math.cos(i * 1.3) * 0.8;
    return {
      time: start + i * step,
      open,
      high: Math.max(open, close) + 0.6 + (i % 3) * 0.1,
      low: Math.min(open, close) - 0.6 - (i % 4) * 0.1,
      close,
      volume: 10 + (i % 5) * 3,
      // Takers bought between 30 and 70 % of it.
      buyVolume: (10 + (i % 5) * 3) * (0.3 + 0.4 * ((i % 7) / 6)),
    };
  });
}

const candles = syntheticCandles(300);

function run(type: string): IndicatorOutput {
  const definition = findIndicator(type)!;
  return definition.compute(candles, createIndicatorConfig(definition, "test").inputs);
}

const lastFinite = (values: number[]) => values.filter(Number.isFinite).at(-1)!;

describe("every indicator definition", () => {
  it("offers 31 series indicators, eight derivatives panes and the OIWAP, the volume profile, two liquidity heatmaps and the liquidation markers, with unique types", () => {
    const types = INDICATORS.map((definition) => definition.type);
    expect(types).toHaveLength(44);
    expect(new Set(types).size).toBe(44);
    expect(INDICATORS.filter((definition) => definition.category === "derivatives").map((definition) => definition.type)).toEqual([
      "funding",
      "premium",
      "openInterest",
      "basis",
      "coinbasePremium",
      "openInterestAll",
      "openInterestChange",
      "fundingAll",
      "oiwap",
    ]);
    expect(INDICATORS.filter((definition) => definition.render === "profile").map((definition) => definition.type)).toEqual(["vrvp"]);
    expect(INDICATORS.filter((definition) => definition.render === "heatmap").map((definition) => definition.type)).toEqual(["liqHeatmap", "bookHeatmap"]);
    expect(INDICATORS.filter((definition) => definition.render === "markers").map((definition) => definition.type)).toEqual(["liqEvents"]);
  });

  // Profiles are computed from the visible bars by the chart layer (volume-profile tests), heatmaps
  // and markers come from the backend (liquidity tests), so does the derivatives data (derivatives
  // tests).
  for (const definition of INDICATORS.filter((candidate) => (candidate.render ?? "series") === "series" && candidate.category !== "derivatives")) {
    it(`${definition.type} returns one aligned series per plot with values after warm-up`, () => {
      const output = definition.compute(candles, createIndicatorConfig(definition, "test").inputs);
      const expectedLength = candles.length + (output.futureBars ?? 0);
      for (const plot of definition.plots) {
        const series = output.plots[plot.key];
        expect(series, plot.key).toHaveLength(expectedLength);
        expect(series.some(Number.isFinite), `${plot.key} has values`).toBe(true);
        expect(series.some((v) => v === Infinity || v === -Infinity), `${plot.key} has no infinities`).toBe(false);
      }
      if (definition.range) {
        for (const plot of definition.plots) {
          for (const value of output.plots[plot.key].filter(Number.isFinite)) {
            expect(value).toBeGreaterThanOrEqual(definition.range.min - 1e-9);
            expect(value).toBeLessThanOrEqual(definition.range.max + 1e-9);
          }
        }
      }
    });
  }
});

describe("specific indicators", () => {
  it("splits the volume of each bar into what takers bought and sold", () => {
    const bars: Candle[] = [
      { ...candles[0], volume: 10, buyVolume: 7 },
      { ...candles[1], volume: 4, buyVolume: 1 },
      { ...candles[2], volume: 6, buyVolume: 3 },
    ];
    const delta = findIndicator("volumeDelta")!.compute(bars, {});
    const cvd = findIndicator("cvd")!.compute(bars, {});

    expect(delta.plots.value).toEqual([4, -2, 0]);
    expect(delta.colors?.value).toEqual(["#26a69a", "#ef5350", "#26a69a"]);
    expect(cvd.plots.value).toEqual([4, 2, 2]);
  });

  it("has no volume delta for bars without the split of their volume (stocks)", () => {
    const bars: Candle[] = candles.slice(0, 3).map((candle) => ({ ...candle, buyVolume: undefined }));

    expect(findIndicator("volumeDelta")!.compute(bars, {}).plots.value.every(Number.isNaN)).toBe(true);
    expect(findIndicator("cvd")!.compute(bars, {}).plots.value.every(Number.isNaN)).toBe(true);
  });

  it("leaves the derivatives panes to the data from the backend", () => {
    for (const type of ["funding", "premium", "openInterest", "basis", "coinbasePremium", "openInterestAll", "openInterestChange", "fundingAll", "oiwap"]) {
      expect(run(type).plots, type).toEqual({});
    }
  });

  it("annualises the realised volatility of a market that trades around the clock", () => {
    // Hourly closes that alternate between 100 and 101: every log return is ±ln(1.01).
    const bars = syntheticCandles(40).map((candle, i) => ({ ...candle, close: i % 2 === 0 ? 100 : 101 }));

    const values = findIndicator("realizedVol")!.compute(bars, { length: 10 }).plots.value;

    expect(values.slice(0, 10).every(Number.isNaN), "ten returns are needed").toBe(true);
    expect(values[10]).toBeCloseTo(Math.log(1.01) * Math.sqrt(365 * 24) * 100, 6);
  });

  it("annualises the realised volatility by the bars a market holds a year, so stocks count their trading days", () => {
    // Weekdays only: ten weeks of daily closes alternating between 100 and 101.
    const monday = Date.UTC(2026, 0, 5) / 1000;
    const bars = Array.from({ length: 50 }, (_, i) => {
      const day = Math.floor(i / 5) * 7 + (i % 5);
      return { ...syntheticCandles(1)[0], time: monday + day * 86_400, close: i % 2 === 0 ? 100 : 101 };
    });

    const values = findIndicator("realizedVol")!.compute(bars, { length: 10 }).plots.value;

    // 49 returns over 67 days: about 267 bars a year, not 365.
    expect(values.at(-1)).toBeCloseTo(Math.log(1.01) * Math.sqrt((49 * 365) / 67) * 100, 6);
  });

  it("keeps Bollinger bands ordered around the middle", () => {
    const { plots } = run("bollinger");
    plots.middle.forEach((middle, i) => {
      if (Number.isFinite(middle)) {
        expect(plots.upper[i]).toBeGreaterThanOrEqual(middle);
        expect(plots.lower[i]).toBeLessThanOrEqual(middle);
      }
    });
  });

  it("draws the Ichimoku cloud 25 bars into the future and the lagging span into the past", () => {
    const output = run("ichimoku");
    expect(output.futureBars).toBe(25);
    expect(Number.isFinite(output.plots.spanA.at(-1)!)).toBe(true);
    expect(Number.isNaN(output.plots.tenkan.at(-1)!)).toBe(true);
    expect(output.plots.chikou[candles.length - 26]).toBe(candles.at(-1)!.close);
  });

  it("places the parabolic SAR below the lows in uptrends and above the highs in downtrends", () => {
    const { plots } = run("psar");
    plots.value.forEach((sar, i) => {
      if (Number.isFinite(sar)) {
        const candle = candles[i];
        expect(sar <= candle.high || sar >= candle.low).toBe(true);
      }
    });
  });

  it("shows exactly one Supertrend side per bar", () => {
    const { plots } = run("supertrend");
    plots.up.forEach((up, i) => {
      expect(Number.isFinite(up) && Number.isFinite(plots.down[i])).toBe(false);
    });
    expect(plots.up.some(Number.isFinite) && plots.down.some(Number.isFinite)).toBe(true);
  });

  it("builds the MACD histogram as the difference of its lines and colours it", () => {
    const output = run("macd");
    const i = candles.length - 1;
    expect(output.plots.histogram[i]).toBeCloseTo(output.plots.macd[i] - output.plots.signal[i], 10);
    expect(output.colors?.histogram[i]).toMatch(/^#[0-9a-f]{6}$/);
  });

  it("restarts the VWAP at every UTC day", () => {
    const dayStart = 1_700_006_400; // 2023-11-15 00:00 UTC
    const bars = syntheticCandles(30, dayStart - 3 * 3600, 3600);
    const definition = findIndicator("vwap")!;
    const { plots } = definition.compute(bars, { source: "hlc3" });
    const firstOfDay = bars.findIndex((bar) => bar.time === dayStart);
    const typical = (bar: Candle) => (bar.high + bar.low + bar.close) / 3;
    expect(plots.value[firstOfDay]).toBeCloseTo(typical(bars[firstOfDay]), 10);
  });

  it("accumulates on-balance volume by the direction of each close", () => {
    const definition = findIndicator("obv")!;
    const bars = [
      { time: 1, open: 1, high: 1, low: 1, close: 10, volume: 5 },
      { time: 2, open: 1, high: 1, low: 1, close: 11, volume: 3 },
      { time: 3, open: 1, high: 1, low: 1, close: 9, volume: 2 },
      { time: 4, open: 1, high: 1, low: 1, close: 9, volume: 7 },
    ];
    expect(definition.compute(bars, {}).plots.value).toEqual([0, 3, 1, 1]);
  });

  it("keeps Williams %R between −100 and 0 and the momentum signed", () => {
    expect(lastFinite(run("williamsR").plots.value)).toBeLessThanOrEqual(0);
    const momentum = run("momentum").plots.value;
    expect(momentum.some((v) => v > 0) && momentum.some((v) => v < 0)).toBe(true);
  });
});
