/**
 * Trend indicators: Ichimoku, Parabolic SAR, Supertrend, ADX/DMI and Aroon.
 */
import type { Candle } from "@/features/chart/types";
import { atr, highest, lowest, rma, sourceOf, trueRange } from "../math";
import type { IndicatorDefinition } from "../types";
import { COLORS, factorInput, lengthInput, num, shift } from "./shared";

function midpoint(candles: readonly Candle[], length: number): number[] {
  const high = highest(sourceOf(candles, "high"), length);
  const low = lowest(sourceOf(candles, "low"), length);
  return high.map((h, i) => (h + low[i]) / 2);
}

/** Parabolic stop-and-reverse points. */
export function parabolicSar(candles: readonly Candle[], start: number, increment: number, maximum: number): number[] {
  const out = new Array<number>(candles.length).fill(NaN);
  if (candles.length < 2) {
    return out;
  }
  let rising = candles[1].close >= candles[0].close;
  let sar = rising ? candles[0].low : candles[0].high;
  let extreme = rising ? candles[0].high : candles[0].low;
  let factor = start;
  for (let i = 1; i < candles.length; i++) {
    const candle = candles[i];
    const earlier = candles[Math.max(0, i - 2)];
    sar += factor * (extreme - sar);
    if (rising) {
      sar = Math.min(sar, candles[i - 1].low, earlier.low);
      if (candle.low < sar) {
        [rising, sar, extreme, factor] = [false, extreme, candle.low, start];
      } else if (candle.high > extreme) {
        extreme = candle.high;
        factor = Math.min(factor + increment, maximum);
      }
    } else {
      sar = Math.max(sar, candles[i - 1].high, earlier.high);
      if (candle.high > sar) {
        [rising, sar, extreme, factor] = [true, extreme, candle.high, start];
      } else if (candle.low < extreme) {
        extreme = candle.low;
        factor = Math.min(factor + increment, maximum);
      }
    }
    out[i] = sar;
  }
  return out;
}

/** Supertrend line, split into an "up" series (support) and a "down" series (resistance). */
export function supertrend(candles: readonly Candle[], length: number, factor: number): { up: number[]; down: number[] } {
  const range = atr(candles, length);
  const up = new Array<number>(candles.length).fill(NaN);
  const down = new Array<number>(candles.length).fill(NaN);
  let finalUpper = NaN;
  let finalLower = NaN;
  let rising = true;
  candles.forEach((candle, i) => {
    if (Number.isNaN(range[i])) {
      return;
    }
    const middle = (candle.high + candle.low) / 2;
    const basicUpper = middle + factor * range[i];
    const basicLower = middle - factor * range[i];
    const previousClose = i > 0 ? candles[i - 1].close : candle.close;
    const nextUpper = Number.isNaN(finalUpper) || basicUpper < finalUpper || previousClose > finalUpper ? basicUpper : finalUpper;
    const nextLower = Number.isNaN(finalLower) || basicLower > finalLower || previousClose < finalLower ? basicLower : finalLower;
    rising = rising ? candle.close >= nextLower : candle.close > nextUpper;
    finalUpper = nextUpper;
    finalLower = nextLower;
    if (rising) {
      up[i] = finalLower;
    } else {
      down[i] = finalUpper;
    }
  });
  return { up, down };
}

/** +DI, −DI and ADX. */
export function directionalMovement(candles: readonly Candle[], length: number, smoothing: number) {
  const plusMove = candles.map((c, i) => {
    if (i === 0) return NaN;
    const up = c.high - candles[i - 1].high;
    const down = candles[i - 1].low - c.low;
    return up > down && up > 0 ? up : 0;
  });
  const minusMove = candles.map((c, i) => {
    if (i === 0) return NaN;
    const up = c.high - candles[i - 1].high;
    const down = candles[i - 1].low - c.low;
    return down > up && down > 0 ? down : 0;
  });
  const range = rma(trueRange(candles).map((value, i) => (i === 0 ? NaN : value)), length);
  const plus = rma(plusMove, length).map((value, i) => (range[i] === 0 ? 0 : (100 * value) / range[i]));
  const minus = rma(minusMove, length).map((value, i) => (range[i] === 0 ? 0 : (100 * value) / range[i]));
  const dx = plus.map((p, i) => {
    const total = p + minus[i];
    return total === 0 ? 0 : (100 * Math.abs(p - minus[i])) / total;
  });
  return { plusDI: plus, minusDI: minus, adx: rma(dx, smoothing) };
}

/** Aroon up/down: how recently the highest high / lowest low of the last `length` + 1 bars occurred. */
export function aroon(candles: readonly Candle[], length: number): { up: number[]; down: number[] } {
  const up = new Array<number>(candles.length).fill(NaN);
  const down = new Array<number>(candles.length).fill(NaN);
  for (let i = length; i < candles.length; i++) {
    let highIndex = i;
    let lowIndex = i;
    for (let k = i - length; k <= i; k++) {
      if (candles[k].high >= candles[highIndex].high) highIndex = k;
      if (candles[k].low <= candles[lowIndex].low) lowIndex = k;
    }
    up[i] = (100 * (length - (i - highIndex))) / length;
    down[i] = (100 * (length - (i - lowIndex))) / length;
  }
  return { up, down };
}

export const trendIndicators: IndicatorDefinition[] = [
  {
    type: "ichimoku",
    category: "trend",
    placement: "overlay",
    format: "price",
    inputs: [lengthInput("conversion", 9), lengthInput("base", 26), lengthInput("spanB", 52), lengthInput("displacement", 26)],
    plots: [
      { key: "tenkan", style: "line", color: COLORS.sky, width: 1 },
      { key: "kijun", style: "line", color: COLORS.down, width: 1 },
      { key: "spanA", style: "line", color: COLORS.up, width: 1 },
      { key: "spanB", style: "line", color: COLORS.downLight, width: 1 },
      { key: "chikou", style: "line", color: COLORS.lime, width: 1 },
    ],
    bands: [{ upper: "spanA", lower: "spanB", color: COLORS.up, colorBelow: COLORS.down }],
    compute: (candles, inputs) => {
      const offset = num(inputs, "displacement") - 1;
      const total = candles.length + offset;
      const tenkan = midpoint(candles, num(inputs, "conversion"));
      const kijun = midpoint(candles, num(inputs, "base"));
      const spanA = tenkan.map((t, i) => (t + kijun[i]) / 2);
      const spanB = midpoint(candles, num(inputs, "spanB"));
      return {
        futureBars: offset,
        plots: {
          tenkan: shift(tenkan, 0, total),
          kijun: shift(kijun, 0, total),
          spanA: shift(spanA, offset, total),
          spanB: shift(spanB, offset, total),
          chikou: shift(sourceOf(candles, "close"), -offset, total),
        },
      };
    },
  },
  {
    type: "psar",
    category: "trend",
    placement: "overlay",
    format: "price",
    inputs: [factorInput("start", 0.02, 0.001, 1, 0.001), factorInput("increment", 0.02, 0.001, 1, 0.001), factorInput("maximum", 0.2, 0.01, 1, 0.01)],
    plots: [{ key: "value", style: "dots", color: COLORS.amber, width: 2 }],
    compute: (candles, inputs) => ({
      plots: { value: parabolicSar(candles, num(inputs, "start"), num(inputs, "increment"), num(inputs, "maximum")) },
    }),
  },
  {
    type: "supertrend",
    category: "trend",
    placement: "overlay",
    format: "price",
    inputs: [lengthInput("atrLength", 10), factorInput("factor", 3, 0.1, 20, 0.1)],
    plots: [
      { key: "up", style: "line", color: COLORS.up, width: 2 },
      { key: "down", style: "line", color: COLORS.down, width: 2 },
    ],
    compute: (candles, inputs) => ({ plots: supertrend(candles, num(inputs, "atrLength"), num(inputs, "factor")) }),
  },
  {
    type: "adx",
    category: "trend",
    placement: "pane",
    format: "number",
    inputs: [lengthInput("length", 14), lengthInput("smoothing", 14)],
    plots: [
      { key: "adx", style: "line", color: COLORS.amber, width: 2 },
      { key: "plusDI", style: "line", color: COLORS.up, width: 1 },
      { key: "minusDI", style: "line", color: COLORS.down, width: 1 },
    ],
    levels: [25],
    compute: (candles, inputs) => ({ plots: directionalMovement(candles, num(inputs, "length"), num(inputs, "smoothing")) }),
  },
  {
    type: "aroon",
    category: "trend",
    placement: "pane",
    format: "number",
    inputs: [lengthInput("length", 14)],
    plots: [
      { key: "up", style: "line", color: COLORS.up, width: 2 },
      { key: "down", style: "line", color: COLORS.down, width: 2 },
    ],
    range: { min: 0, max: 100 },
    compute: (candles, inputs) => ({ plots: aroon(candles, num(inputs, "length")) }),
  },
];
