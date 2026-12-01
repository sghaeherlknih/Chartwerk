/**
 * Technical-analysis building blocks on number series. Every function returns a new array of the
 * same length as its input; positions without enough history hold NaN. Leading NaNs in the input
 * (warm-up of an earlier calculation) are skipped, so functions can be chained.
 */
import type { Candle } from "@/features/chart/types";

export type Source = "open" | "high" | "low" | "close" | "hl2" | "hlc3" | "ohlc4" | "volume";

export const SOURCES: readonly Source[] = ["close", "open", "high", "low", "hl2", "hlc3", "ohlc4", "volume"];

/** Extracts one price (or the volume) per bar. */
export function sourceOf(candles: readonly Candle[], source: Source): number[] {
  return candles.map((c) => {
    switch (source) {
      case "open":
        return c.open;
      case "high":
        return c.high;
      case "low":
        return c.low;
      case "hl2":
        return (c.high + c.low) / 2;
      case "hlc3":
        return (c.high + c.low + c.close) / 3;
      case "ohlc4":
        return (c.open + c.high + c.low + c.close) / 4;
      case "volume":
        return c.volume;
      default:
        return c.close;
    }
  });
}

/** Index of the first non-NaN value, or the length when there is none. */
function firstValid(values: readonly number[]): number {
  const index = values.findIndex((value) => !Number.isNaN(value));
  return index === -1 ? values.length : index;
}

function nanArray(length: number): number[] {
  return new Array<number>(length).fill(NaN);
}

/** Simple moving average. */
export function sma(values: readonly number[], length: number): number[] {
  const out = nanArray(values.length);
  const start = firstValid(values);
  let sum = 0;
  for (let i = start; i < values.length; i++) {
    sum += values[i];
    if (i - start >= length) {
      sum -= values[i - length];
    }
    if (i - start >= length - 1) {
      out[i] = sum / length;
    }
  }
  return out;
}

/** Exponential moving average with smoothing factor `alpha`, seeded with the SMA of the first `length` values. */
function smoothed(values: readonly number[], length: number, alpha: number): number[] {
  const out = nanArray(values.length);
  const start = firstValid(values);
  if (values.length - start < length) {
    return out;
  }
  let previous = 0;
  for (let i = start; i < start + length; i++) {
    previous += values[i];
  }
  previous /= length;
  out[start + length - 1] = previous;
  for (let i = start + length; i < values.length; i++) {
    previous = alpha * values[i] + (1 - alpha) * previous;
    out[i] = previous;
  }
  return out;
}

/** Exponential moving average (alpha = 2 / (length + 1)). */
export function ema(values: readonly number[], length: number): number[] {
  return smoothed(values, length, 2 / (length + 1));
}

/** Wilder's moving average used by RSI, ATR and ADX (alpha = 1 / length). */
export function rma(values: readonly number[], length: number): number[] {
  return smoothed(values, length, 1 / length);
}

/** Linearly weighted moving average (newest value has weight `length`). */
export function wma(values: readonly number[], length: number): number[] {
  const out = nanArray(values.length);
  const start = firstValid(values);
  const divisor = (length * (length + 1)) / 2;
  for (let i = start + length - 1; i < values.length; i++) {
    let weighted = 0;
    for (let k = 0; k < length; k++) {
      weighted += values[i - k] * (length - k);
    }
    out[i] = weighted / divisor;
  }
  return out;
}

/** Hull moving average: WMA(2·WMA(n/2) − WMA(n), √n). */
export function hma(values: readonly number[], length: number): number[] {
  const half = wma(values, Math.max(1, Math.floor(length / 2)));
  const full = wma(values, length);
  const raw = half.map((value, i) => 2 * value - full[i]);
  return wma(raw, Math.max(1, Math.round(Math.sqrt(length))));
}

/** Volume-weighted moving average. */
export function vwma(values: readonly number[], volumes: readonly number[], length: number): number[] {
  const weighted = sma(values.map((value, i) => value * volumes[i]), length);
  const volume = sma(volumes, length);
  return weighted.map((value, i) => (volume[i] === 0 ? NaN : value / volume[i]));
}

/** Population standard deviation over `length` values (as most charting tools use for bands). */
export function stdev(values: readonly number[], length: number): number[] {
  const mean = sma(values, length);
  return mean.map((average, i) => {
    if (Number.isNaN(average)) {
      return NaN;
    }
    let squares = 0;
    for (let k = 0; k < length; k++) {
      squares += (values[i - k] - average) ** 2;
    }
    return Math.sqrt(squares / length);
  });
}

/** Highest value of the last `length` values (including the current one). */
export function highest(values: readonly number[], length: number): number[] {
  return rolling(values, length, (window) => Math.max(...window));
}

/** Lowest value of the last `length` values (including the current one). */
export function lowest(values: readonly number[], length: number): number[] {
  return rolling(values, length, (window) => Math.min(...window));
}

function rolling(values: readonly number[], length: number, reduce: (window: number[]) => number): number[] {
  const out = nanArray(values.length);
  const start = firstValid(values);
  for (let i = start + length - 1; i < values.length; i++) {
    out[i] = reduce(values.slice(i - length + 1, i + 1) as number[]);
  }
  return out;
}

/** Difference to the value `length` bars ago. */
export function change(values: readonly number[], length = 1): number[] {
  return values.map((value, i) => (i >= length ? value - values[i - length] : NaN));
}

/** True range: the largest of high−low and the gaps to the previous close. */
export function trueRange(candles: readonly Candle[]): number[] {
  return candles.map((c, i) => {
    if (i === 0) {
      return c.high - c.low;
    }
    const previousClose = candles[i - 1].close;
    return Math.max(c.high - c.low, Math.abs(c.high - previousClose), Math.abs(c.low - previousClose));
  });
}

/** Average true range (Wilder smoothing). */
export function atr(candles: readonly Candle[], length: number): number[] {
  return rma(trueRange(candles), length);
}

/** Relative strength index (Wilder). */
export function rsi(values: readonly number[], length: number): number[] {
  const delta = change(values);
  const gains = rma(delta.map((d) => (Number.isNaN(d) ? NaN : Math.max(d, 0))), length);
  const losses = rma(delta.map((d) => (Number.isNaN(d) ? NaN : Math.max(-d, 0))), length);
  return gains.map((gain, i) => {
    const loss = losses[i];
    if (Number.isNaN(gain) || Number.isNaN(loss)) {
      return NaN;
    }
    if (loss === 0) {
      return gain === 0 ? 50 : 100;
    }
    return 100 - 100 / (1 + gain / loss);
  });
}

/** Rolling sum over `length` values. */
export function sum(values: readonly number[], length: number): number[] {
  return sma(values, length).map((average) => average * length);
}

/** Stochastic %K raw value: position of `values` within the high/low range of `length` bars. */
export function stochastic(values: readonly number[], highs: readonly number[], lows: readonly number[], length: number): number[] {
  const high = highest(highs, length);
  const low = lowest(lows, length);
  return values.map((value, i) => {
    const range = high[i] - low[i];
    if (Number.isNaN(range)) {
      return NaN;
    }
    return range === 0 ? 50 : (100 * (value - low[i])) / range;
  });
}
