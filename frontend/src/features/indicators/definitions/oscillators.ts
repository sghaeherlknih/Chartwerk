/**
 * Oscillators, each drawn in its own pane below the price chart.
 */
import type { Candle } from "@/features/chart/types";
import { change, ema, rsi, sma, sourceOf, stochastic } from "../math";
import type { IndicatorDefinition } from "../types";
import { COLORS, lengthInput, num, sourceInput, src } from "./shared";

/** Colours a histogram by sign and by whether it grows or shrinks against the previous bar. */
export function histogramColors(values: readonly number[]): (string | undefined)[] {
  return values.map((value, i) => {
    if (Number.isNaN(value)) {
      return undefined;
    }
    const previous = i > 0 ? values[i - 1] : NaN;
    const growing = Number.isNaN(previous) || Math.abs(value) >= Math.abs(previous);
    if (value >= 0) {
      return growing ? COLORS.up : COLORS.upLight;
    }
    return growing ? COLORS.down : COLORS.downLight;
  });
}

/** Commodity channel index. */
export function cci(candles: readonly Candle[], length: number): number[] {
  const typical = sourceOf(candles, "hlc3");
  const mean = sma(typical, length);
  return typical.map((value, i) => {
    if (Number.isNaN(mean[i])) {
      return NaN;
    }
    let deviation = 0;
    for (let k = 0; k < length; k++) {
      deviation += Math.abs(typical[i - k] - mean[i]);
    }
    deviation /= length;
    return deviation === 0 ? 0 : (value - mean[i]) / (0.015 * deviation);
  });
}

export const oscillatorIndicators: IndicatorDefinition[] = [
  {
    type: "rsi",
    category: "oscillators",
    placement: "pane",
    format: "number",
    inputs: [lengthInput("length", 14), sourceInput()],
    plots: [{ key: "value", style: "line", color: COLORS.violet, width: 2 }],
    levels: [30, 70],
    range: { min: 0, max: 100 },
    compute: (candles, inputs) => ({ plots: { value: rsi(sourceOf(candles, src(inputs)), num(inputs, "length")) } }),
  },
  {
    type: "macd",
    category: "oscillators",
    placement: "pane",
    format: "number",
    inputs: [lengthInput("fast", 12), lengthInput("slow", 26), lengthInput("signal", 9), sourceInput()],
    plots: [
      { key: "histogram", style: "histogram", color: COLORS.up },
      { key: "macd", style: "line", color: COLORS.sky, width: 2 },
      { key: "signal", style: "line", color: COLORS.orange, width: 2 },
    ],
    levels: [0],
    compute: (candles, inputs) => {
      const values = sourceOf(candles, src(inputs));
      const fast = ema(values, num(inputs, "fast"));
      const slow = ema(values, num(inputs, "slow"));
      const macd = fast.map((f, i) => f - slow[i]);
      const signal = ema(macd, num(inputs, "signal"));
      const histogram = macd.map((m, i) => m - signal[i]);
      return { plots: { macd, signal, histogram }, colors: { histogram: histogramColors(histogram) } };
    },
  },
  {
    type: "stochastic",
    category: "oscillators",
    placement: "pane",
    format: "number",
    inputs: [lengthInput("kLength", 14), lengthInput("kSmoothing", 1), lengthInput("dSmoothing", 3)],
    plots: [
      { key: "k", style: "line", color: COLORS.sky, width: 2 },
      { key: "d", style: "line", color: COLORS.orange, width: 1 },
    ],
    levels: [20, 80],
    range: { min: 0, max: 100 },
    compute: (candles, inputs) => {
      const raw = stochastic(sourceOf(candles, "close"), sourceOf(candles, "high"), sourceOf(candles, "low"), num(inputs, "kLength"));
      const k = sma(raw, num(inputs, "kSmoothing"));
      return { plots: { k, d: sma(k, num(inputs, "dSmoothing")) } };
    },
  },
  {
    type: "stochRsi",
    category: "oscillators",
    placement: "pane",
    format: "number",
    inputs: [lengthInput("rsiLength", 14), lengthInput("stochLength", 14), lengthInput("kSmoothing", 3), lengthInput("dSmoothing", 3), sourceInput()],
    plots: [
      { key: "k", style: "line", color: COLORS.sky, width: 2 },
      { key: "d", style: "line", color: COLORS.orange, width: 1 },
    ],
    levels: [20, 80],
    range: { min: 0, max: 100 },
    compute: (candles, inputs) => {
      const strength = rsi(sourceOf(candles, src(inputs)), num(inputs, "rsiLength"));
      const raw = stochastic(strength, strength, strength, num(inputs, "stochLength"));
      const k = sma(raw, num(inputs, "kSmoothing"));
      return { plots: { k, d: sma(k, num(inputs, "dSmoothing")) } };
    },
  },
  {
    type: "cci",
    category: "oscillators",
    placement: "pane",
    format: "number",
    inputs: [lengthInput("length", 20)],
    plots: [{ key: "value", style: "line", color: COLORS.teal, width: 2 }],
    levels: [-100, 100],
    compute: (candles, inputs) => ({ plots: { value: cci(candles, num(inputs, "length")) } }),
  },
  {
    type: "williamsR",
    category: "oscillators",
    placement: "pane",
    format: "number",
    inputs: [lengthInput("length", 14)],
    plots: [{ key: "value", style: "line", color: COLORS.pink, width: 2 }],
    levels: [-80, -20],
    range: { min: -100, max: 0 },
    compute: (candles, inputs) => {
      const raw = stochastic(sourceOf(candles, "close"), sourceOf(candles, "high"), sourceOf(candles, "low"), num(inputs, "length"));
      return { plots: { value: raw.map((value) => value - 100) } };
    },
  },
  {
    type: "momentum",
    category: "oscillators",
    placement: "pane",
    format: "price",
    inputs: [lengthInput("length", 10), sourceInput()],
    plots: [{ key: "value", style: "line", color: COLORS.sky, width: 2 }],
    levels: [0],
    compute: (candles, inputs) => ({ plots: { value: change(sourceOf(candles, src(inputs)), num(inputs, "length")) } }),
  },
  {
    type: "roc",
    category: "oscillators",
    placement: "pane",
    format: "number",
    inputs: [lengthInput("length", 9), sourceInput()],
    plots: [{ key: "value", style: "line", color: COLORS.lime, width: 2 }],
    levels: [0],
    compute: (candles, inputs) => {
      const values = sourceOf(candles, src(inputs));
      const length = num(inputs, "length");
      return {
        plots: { value: values.map((value, i) => (i >= length && values[i - length] !== 0 ? (100 * (value - values[i - length])) / values[i - length] : NaN)) },
      };
    },
  },
  {
    type: "awesome",
    category: "oscillators",
    placement: "pane",
    format: "price",
    inputs: [lengthInput("fast", 5), lengthInput("slow", 34)],
    plots: [{ key: "value", style: "histogram", color: COLORS.up }],
    levels: [0],
    compute: (candles, inputs) => {
      const median = sourceOf(candles, "hl2");
      const fast = sma(median, num(inputs, "fast"));
      const slow = sma(median, num(inputs, "slow"));
      const value = fast.map((f, i) => f - slow[i]);
      const colors = value.map((v, i) => {
        if (Number.isNaN(v)) return undefined;
        return i > 0 && v < value[i - 1] ? COLORS.down : COLORS.up;
      });
      return { plots: { value }, colors: { value: colors } };
    },
  },
];
