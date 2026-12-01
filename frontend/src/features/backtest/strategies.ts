/**
 * Built-in strategies for the strategy tester. Each turns bars and its inputs into entry and exit
 * signals; the engine trades them. Inputs use the same shape as indicator inputs.
 */
import type { Candle } from "@/features/chart/types";
import { ema, highest, lowest, rsi, sma, stdev } from "@/features/indicators/math";
import { supertrend } from "@/features/indicators/definitions/trend";
import type { InputDefinition, InputValues } from "@/features/indicators/types";
import { crossover, crossunder, type Signals } from "./engine";

export type StrategyDefinition = {
  type: string;
  inputs: InputDefinition[];
  signals: (candles: readonly Candle[], inputs: InputValues) => Signals;
};

const int = (key: string, value: number, min: number, max: number): InputDefinition => ({ key, kind: "int", default: value, min, max });
const float = (key: string, value: number, min: number, max: number, step: number): InputDefinition => ({ key, kind: "float", default: value, min, max, step });
const n = (inputs: InputValues, key: string) => Number(inputs[key]);

function previous(values: readonly number[]): number[] {
  return values.map((_, i) => (i > 0 ? values[i - 1] : Number.NaN));
}

export const STRATEGIES: readonly StrategyDefinition[] = [
  {
    // Trend following: long when the fast average crosses above the slow one.
    type: "maCross",
    inputs: [int("fast", 9, 1, 500), int("slow", 21, 2, 500)],
    signals: (candles, inputs) => {
      const close = candles.map((candle) => candle.close);
      const fast = ema(close, n(inputs, "fast"));
      const slow = ema(close, n(inputs, "slow"));
      const up = crossover(fast, slow, close.length);
      const down = crossunder(fast, slow, close.length);
      return { longEntry: up, longExit: down, shortEntry: down, shortExit: up };
    },
  },
  {
    // Mean reversion: long when the RSI climbs back above the lower level, out above the upper one.
    type: "rsiReversion",
    inputs: [int("length", 14, 2, 200), int("lower", 30, 1, 99), int("upper", 70, 1, 99)],
    signals: (candles, inputs) => {
      const values = rsi(
        candles.map((candle) => candle.close),
        n(inputs, "length"),
      );
      const length = candles.length;
      return {
        longEntry: crossover(values, n(inputs, "lower"), length),
        longExit: crossover(values, n(inputs, "upper"), length),
        shortEntry: crossunder(values, n(inputs, "upper"), length),
        shortExit: crossunder(values, n(inputs, "lower"), length),
      };
    },
  },
  {
    // Momentum: long when the MACD line crosses above its signal line.
    type: "macdCross",
    inputs: [int("fast", 12, 1, 200), int("slow", 26, 2, 300), int("signal", 9, 1, 100)],
    signals: (candles, inputs) => {
      const close = candles.map((candle) => candle.close);
      const fast = ema(close, n(inputs, "fast"));
      const slow = ema(close, n(inputs, "slow"));
      const macd = fast.map((value, i) => value - slow[i]);
      // ema() starts at the first valid value, like the MACD indicator.
      const signal = ema(macd, n(inputs, "signal"));
      const up = crossover(macd, signal, close.length);
      const down = crossunder(macd, signal, close.length);
      return { longEntry: up, longExit: down, shortEntry: down, shortExit: up };
    },
  },
  {
    // Mean reversion: long when the close drops below the lower band, out at the middle line.
    type: "bollingerReversion",
    inputs: [int("length", 20, 2, 300), float("multiplier", 2, 0.5, 5, 0.1)],
    signals: (candles, inputs) => {
      const close = candles.map((candle) => candle.close);
      const middle = sma(close, n(inputs, "length"));
      const deviation = stdev(close, n(inputs, "length"));
      const upper = middle.map((value, i) => value + n(inputs, "multiplier") * deviation[i]);
      const lower = middle.map((value, i) => value - n(inputs, "multiplier") * deviation[i]);
      return {
        longEntry: crossunder(close, lower, close.length),
        longExit: crossover(close, middle, close.length),
        shortEntry: crossover(close, upper, close.length),
        shortExit: crossunder(close, middle, close.length),
      };
    },
  },
  {
    // Breakout (the "turtle" rule): long on a new high of the entry period, out on a low of the
    // exit period.
    type: "donchianBreakout",
    inputs: [int("entry", 20, 2, 300), int("exit", 10, 2, 300)],
    signals: (candles, inputs) => {
      const highs = candles.map((candle) => candle.high);
      const lows = candles.map((candle) => candle.low);
      const entryHigh = previous(highest(highs, n(inputs, "entry")));
      const entryLow = previous(lowest(lows, n(inputs, "entry")));
      const exitHigh = previous(highest(highs, n(inputs, "exit")));
      const exitLow = previous(lowest(lows, n(inputs, "exit")));
      return {
        longEntry: candles.map((candle, i) => candle.close > entryHigh[i]),
        longExit: candles.map((candle, i) => candle.close < exitLow[i]),
        shortEntry: candles.map((candle, i) => candle.close < entryLow[i]),
        shortExit: candles.map((candle, i) => candle.close > exitHigh[i]),
      };
    },
  },
  {
    // Trend following: trade the direction changes of the Supertrend.
    type: "supertrendFlip",
    inputs: [int("length", 10, 1, 200), float("factor", 3, 0.5, 10, 0.1)],
    signals: (candles, inputs) => {
      const { up, down } = supertrend(candles, n(inputs, "length"), n(inputs, "factor"));
      const direction = candles.map((_, i) => (Number.isFinite(up[i]) ? 1 : Number.isFinite(down[i]) ? -1 : 0));
      const turnsUp = direction.map((value, i) => i > 0 && value === 1 && direction[i - 1] === -1);
      const turnsDown = direction.map((value, i) => i > 0 && value === -1 && direction[i - 1] === 1);
      return { longEntry: turnsUp, longExit: turnsDown, shortEntry: turnsDown, shortExit: turnsUp };
    },
  },
];

export function findStrategy(type: string): StrategyDefinition | undefined {
  return STRATEGIES.find((strategy) => strategy.type === type);
}

/** Default inputs of a strategy. */
export function defaultInputs(strategy: StrategyDefinition): InputValues {
  return Object.fromEntries(strategy.inputs.map((input) => [input.key, input.default]));
}
