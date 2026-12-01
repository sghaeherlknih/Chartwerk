/**
 * Price bands and channels drawn on the price chart.
 */
import { atr, ema, highest, lowest, sma, sourceOf, stdev } from "../math";
import type { IndicatorDefinition } from "../types";
import { COLORS, factorInput, lengthInput, num, sourceInput, src } from "./shared";

const bandPlots = (middle: string, edge: string) => [
  { key: "upper", style: "line" as const, color: edge, width: 1 },
  { key: "middle", style: "line" as const, color: middle, width: 1 },
  { key: "lower", style: "line" as const, color: edge, width: 1 },
];

export const bandIndicators: IndicatorDefinition[] = [
  {
    type: "bollinger",
    category: "bands",
    placement: "overlay",
    format: "price",
    inputs: [lengthInput("length", 20), factorInput("multiplier", 2, 0.1, 10, 0.1), sourceInput()],
    plots: bandPlots(COLORS.amber, COLORS.sky),
    bands: [{ upper: "upper", lower: "lower", color: COLORS.sky }],
    compute: (candles, inputs) => {
      const values = sourceOf(candles, src(inputs));
      const length = num(inputs, "length");
      const middle = sma(values, length);
      const deviation = stdev(values, length);
      const multiplier = num(inputs, "multiplier");
      return {
        plots: {
          middle,
          upper: middle.map((m, i) => m + multiplier * deviation[i]),
          lower: middle.map((m, i) => m - multiplier * deviation[i]),
        },
      };
    },
  },
  {
    type: "keltner",
    category: "bands",
    placement: "overlay",
    format: "price",
    inputs: [lengthInput("length", 20), factorInput("multiplier", 2, 0.1, 10, 0.1), lengthInput("atrLength", 10)],
    plots: bandPlots(COLORS.violet, COLORS.violet),
    bands: [{ upper: "upper", lower: "lower", color: COLORS.violet }],
    compute: (candles, inputs) => {
      const middle = ema(sourceOf(candles, "close"), num(inputs, "length"));
      const range = atr(candles, num(inputs, "atrLength"));
      const multiplier = num(inputs, "multiplier");
      return {
        plots: {
          middle,
          upper: middle.map((m, i) => m + multiplier * range[i]),
          lower: middle.map((m, i) => m - multiplier * range[i]),
        },
      };
    },
  },
  {
    type: "donchian",
    category: "bands",
    placement: "overlay",
    format: "price",
    inputs: [lengthInput("length", 20)],
    plots: bandPlots(COLORS.orange, COLORS.teal),
    bands: [{ upper: "upper", lower: "lower", color: COLORS.teal }],
    compute: (candles, inputs) => {
      const length = num(inputs, "length");
      const upper = highest(sourceOf(candles, "high"), length);
      const lower = lowest(sourceOf(candles, "low"), length);
      return { plots: { upper, lower, middle: upper.map((u, i) => (u + lower[i]) / 2) } };
    },
  },
  {
    type: "envelope",
    category: "bands",
    placement: "overlay",
    format: "price",
    inputs: [lengthInput("length", 20), factorInput("percent", 2.5, 0.1, 50, 0.1), sourceInput()],
    plots: bandPlots(COLORS.slate, COLORS.pink),
    compute: (candles, inputs) => {
      const middle = sma(sourceOf(candles, src(inputs)), num(inputs, "length"));
      const factor = num(inputs, "percent") / 100;
      return {
        plots: { middle, upper: middle.map((m) => m * (1 + factor)), lower: middle.map((m) => m * (1 - factor)) },
      };
    },
  },
];
