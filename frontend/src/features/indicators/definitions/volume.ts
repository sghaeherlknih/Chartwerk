/**
 * Volatility and volume indicators, each in its own pane, plus the volume profile on the price
 * chart.
 */
import type { Candle } from "@/features/chart/types";
import { atr, sourceOf, stdev, sum } from "../math";
import type { IndicatorDefinition } from "../types";
import { COLORS, lengthInput, num } from "./shared";

const YEAR_SECONDS = 365 * 86_400;

/**
 * Realised volatility in percent a year: the standard deviation of the bars' log returns over
 * `length` bars, scaled by the square root of the bars a year holds. That number is taken from the
 * loaded bars themselves (bars per elapsed time), so it counts the hours a market trades: every
 * hour for crypto, the sessions for stocks (about 252 daily bars a year).
 */
export function realizedVolatility(candles: readonly Candle[], length: number): number[] {
  const returns = candles.map((candle, i) => (i > 0 && candle.close > 0 && candles[i - 1].close > 0 ? Math.log(candle.close / candles[i - 1].close) : NaN));
  const span = candles.length > 1 ? candles[candles.length - 1].time - candles[0].time : 0;
  if (span <= 0) {
    return returns.map(() => NaN);
  }
  const barsPerYear = ((candles.length - 1) * YEAR_SECONDS) / span;
  return stdev(returns, length).map((deviation) => deviation * Math.sqrt(barsPerYear) * 100);
}

/** Money flow index: an RSI of price weighted by volume. */
export function moneyFlowIndex(candles: readonly Candle[], length: number): number[] {
  const typical = sourceOf(candles, "hlc3");
  const positive = typical.map((t, i) => (i > 0 && t > typical[i - 1] ? t * candles[i].volume : i === 0 ? NaN : 0));
  const negative = typical.map((t, i) => (i > 0 && t < typical[i - 1] ? t * candles[i].volume : i === 0 ? NaN : 0));
  const positiveSum = sum(positive, length);
  const negativeSum = sum(negative, length);
  return positiveSum.map((p, i) => {
    const n = negativeSum[i];
    if (Number.isNaN(p) || Number.isNaN(n)) return NaN;
    if (n === 0) return p === 0 ? 50 : 100;
    return 100 - 100 / (1 + p / n);
  });
}

/** On-balance volume: volume added on up bars, subtracted on down bars. */
export function onBalanceVolume(candles: readonly Candle[]): number[] {
  let total = 0;
  return candles.map((candle, i) => {
    if (i > 0) {
      total += Math.sign(candle.close - candles[i - 1].close) * candle.volume;
    }
    return total;
  });
}

/** Chaikin money flow. */
export function chaikinMoneyFlow(candles: readonly Candle[], length: number): number[] {
  const flow = candles.map((c) => {
    const range = c.high - c.low;
    return range === 0 ? 0 : (((c.close - c.low) - (c.high - c.close)) / range) * c.volume;
  });
  const flowSum = sum(flow, length);
  const volumeSum = sum(sourceOf(candles, "volume"), length);
  return flowSum.map((f, i) => (volumeSum[i] === 0 ? 0 : f / volumeSum[i]));
}

/**
 * Volume delta per bar: what takers bought minus what they sold. Bars without the split (stocks)
 * have none.
 */
export function volumeDelta(candles: readonly Candle[]): number[] {
  return candles.map((candle) => (candle.buyVolume === undefined ? NaN : 2 * candle.buyVolume - candle.volume));
}

/** Cumulative volume delta from the first bar with a split on. */
export function cumulativeVolumeDelta(candles: readonly Candle[]): number[] {
  let total = 0;
  let started = false;
  return volumeDelta(candles).map((delta) => {
    if (Number.isNaN(delta)) {
      return started ? total : NaN;
    }
    started = true;
    total += delta;
    return total;
  });
}

export const volumeIndicators: IndicatorDefinition[] = [
  {
    // Visible range volume profile: recomputed for the bars on screen whenever the view moves.
    type: "vrvp",
    category: "volume",
    placement: "overlay",
    render: "profile",
    format: "volume",
    inputs: [
      { key: "rows", kind: "int", default: 24, min: 6, max: 200 },
      { key: "valueArea", kind: "int", default: 70, min: 10, max: 100 },
      { key: "width", kind: "int", default: 30, min: 5, max: 80 },
    ],
    plots: [
      { key: "up", style: "histogram", color: COLORS.up },
      { key: "down", style: "histogram", color: COLORS.down },
      { key: "poc", style: "line", color: COLORS.amber, width: 1 },
    ],
    compute: () => ({ plots: {} }),
  },
  {
    type: "atr",
    category: "volatility",
    placement: "pane",
    format: "price",
    inputs: [lengthInput("length", 14)],
    plots: [{ key: "value", style: "line", color: COLORS.down, width: 2 }],
    compute: (candles, inputs) => ({ plots: { value: atr(candles, num(inputs, "length")) } }),
  },
  {
    type: "realizedVol",
    category: "volatility",
    placement: "pane",
    format: "percent",
    inputs: [lengthInput("length", 30, 2)],
    plots: [{ key: "value", style: "line", color: COLORS.violet, width: 2 }],
    compute: (candles, inputs) => ({ plots: { value: realizedVolatility(candles, num(inputs, "length")) } }),
  },
  {
    type: "mfi",
    category: "volume",
    placement: "pane",
    format: "number",
    inputs: [lengthInput("length", 14)],
    plots: [{ key: "value", style: "line", color: COLORS.violet, width: 2 }],
    levels: [20, 80],
    range: { min: 0, max: 100 },
    compute: (candles, inputs) => ({ plots: { value: moneyFlowIndex(candles, num(inputs, "length")) } }),
  },
  {
    type: "obv",
    category: "volume",
    placement: "pane",
    format: "volume",
    inputs: [],
    plots: [{ key: "value", style: "line", color: COLORS.sky, width: 2 }],
    compute: (candles) => ({ plots: { value: onBalanceVolume(candles) } }),
  },
  {
    type: "volumeDelta",
    category: "volume",
    placement: "pane",
    format: "volume",
    inputs: [],
    plots: [{ key: "value", style: "histogram", color: COLORS.up }],
    levels: [0],
    compute: (candles) => {
      const value = volumeDelta(candles);
      return { plots: { value }, colors: { value: value.map((v) => (Number.isNaN(v) ? undefined : v >= 0 ? COLORS.up : COLORS.down)) } };
    },
  },
  {
    type: "cvd",
    category: "volume",
    placement: "pane",
    format: "volume",
    inputs: [],
    plots: [{ key: "value", style: "line", color: COLORS.amber, width: 2 }],
    compute: (candles) => ({ plots: { value: cumulativeVolumeDelta(candles) } }),
  },
  {
    type: "cmf",
    category: "volume",
    placement: "pane",
    format: "number",
    inputs: [lengthInput("length", 20)],
    plots: [{ key: "value", style: "line", color: COLORS.teal, width: 2 }],
    levels: [0],
    compute: (candles, inputs) => ({ plots: { value: chaikinMoneyFlow(candles, num(inputs, "length")) } }),
  },
];
