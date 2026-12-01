/**
 * Moving averages drawn on the price chart.
 */
import { ema, hma, sma, sourceOf, vwma, wma } from "../math";
import type { IndicatorDefinition } from "../types";
import { COLORS, lengthInput, num, sourceInput, src } from "./shared";

function movingAverage(
  type: string,
  color: string,
  average: (values: number[], length: number) => number[],
  defaultLength = 20,
): IndicatorDefinition {
  return {
    type,
    category: "movingAverages",
    placement: "overlay",
    format: "price",
    inputs: [lengthInput("length", defaultLength), sourceInput()],
    plots: [{ key: "value", style: "line", color, width: 2 }],
    compute: (candles, inputs) => ({ plots: { value: average(sourceOf(candles, src(inputs)), num(inputs, "length")) } }),
  };
}

const SECONDS_PER_DAY = 86_400;

export const movingAverageIndicators: IndicatorDefinition[] = [
  movingAverage("sma", COLORS.amber, sma),
  movingAverage("ema", COLORS.sky, ema),
  movingAverage("wma", COLORS.violet, wma),
  movingAverage("hma", COLORS.pink, hma),
  {
    type: "vwma",
    category: "movingAverages",
    placement: "overlay",
    format: "price",
    inputs: [lengthInput("length", 20), sourceInput()],
    plots: [{ key: "value", style: "line", color: COLORS.teal, width: 2 }],
    compute: (candles, inputs) => ({
      plots: { value: vwma(sourceOf(candles, src(inputs)), sourceOf(candles, "volume"), num(inputs, "length")) },
    }),
  },
  {
    // Volume-weighted average price of the trading day (UTC), restarting every day.
    type: "vwap",
    category: "movingAverages",
    placement: "overlay",
    format: "price",
    inputs: [sourceInput("hlc3")],
    plots: [{ key: "value", style: "line", color: COLORS.orange, width: 2 }],
    compute: (candles, inputs) => {
      const prices = sourceOf(candles, src(inputs));
      let day = -1;
      let weighted = 0;
      let volume = 0;
      const value = candles.map((candle, i) => {
        const candleDay = Math.floor(candle.time / SECONDS_PER_DAY);
        if (candleDay !== day) {
          day = candleDay;
          weighted = 0;
          volume = 0;
        }
        weighted += prices[i] * candle.volume;
        volume += candle.volume;
        return volume === 0 ? prices[i] : weighted / volume;
      });
      return { plots: { value } };
    },
  },
];
