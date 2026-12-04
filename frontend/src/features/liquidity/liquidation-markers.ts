/**
 * Real forced liquidations of perpetual futures, as the backend records them: per bar and side,
 * drawn as markers sized by their value. The provider reports at most the largest liquidation of
 * each second, so the values are a sample, not the full amount.
 */
import type { Candle } from "@/features/chart/types";
import type { BarMarker } from "@/features/indicators/types";
import type { LiquidationBar } from "./types";

/** Upper bound of bars kept: two sides of the backend's 1000 bars per request. */
export const MAX_LIQUIDATION_BARS = 2000;

/** Liquidations worth less (in the contract's quote currency, about US dollars) get no marker. */
export const DEFAULT_MIN_LIQUIDATION_VALUE = 10_000;

const MIN_MARKER_SIZE = 0.6;
const MAX_MARKER_SIZE = 3;
/** Markers of at least this share of the largest one carry their value as text. */
const LABELLED_SHARE = 0.5;

function byTimeAndSide(a: LiquidationBar, b: LiquidationBar): number {
  return a.time - b.time || a.side.localeCompare(b.side);
}

/**
 * Adds newly read bars. The reading covers everything from `from` on (null: all), so it replaces
 * the bars it covers.
 */
export function mergeLiquidationBars(current: readonly LiquidationBar[], incoming: readonly LiquidationBar[], from: number | null): LiquidationBar[] {
  const kept = from === null ? [] : current.filter((bar) => bar.time < from);
  return [...kept, ...incoming].sort(byTimeAndSide).slice(-MAX_LIQUIDATION_BARS);
}

export type LiquidationStyle = {
  longColor: string;
  shortColor: string;
  /** Smaller liquidations (by value) get no marker. */
  minValue: number;
  /** Whether the prices fit the chart; if not, markers sit below (longs) or above (shorts) the bar. */
  sameQuote: boolean;
  formatValue: (value: number) => string;
};

/** Markers, and the liquidated value of longs and shorts per candle (NaN: none) for the legend. */
export type LiquidationMarks = { markers: BarMarker[]; longs: number[]; shorts: number[] };

/** Index of the candle that contains time t, or -1. */
function candleAt(candles: readonly Candle[], t: number, barSeconds: number): number {
  let low = 0;
  let high = candles.length - 1;
  let found = -1;
  while (low <= high) {
    const middle = (low + high) >> 1;
    if (candles[middle].time <= t) {
      found = middle;
      low = middle + 1;
    } else {
      high = middle - 1;
    }
  }
  if (found < 0) {
    return -1;
  }
  const end = found + 1 < candles.length ? candles[found + 1].time : candles[found].time + barSeconds;
  return t < end ? found : -1;
}

type Sum = { index: number; side: LiquidationBar["side"]; value: number; quantity: number };

export function liquidationMarks(bars: readonly LiquidationBar[], candles: readonly Candle[], barSeconds: number, style: LiquidationStyle): LiquidationMarks {
  const longs = new Array<number>(candles.length).fill(NaN);
  const shorts = new Array<number>(candles.length).fill(NaN);
  const sums = new Map<string, Sum>();
  for (const bar of bars) {
    const index = candleAt(candles, bar.time, barSeconds);
    if (index < 0) {
      continue;
    }
    const key = `${index}|${bar.side}`;
    const sum = sums.get(key) ?? { index, side: bar.side, value: 0, quantity: 0 };
    sum.value += bar.value;
    sum.quantity += bar.quantity;
    sums.set(key, sum);
    const values = bar.side === "long" ? longs : shorts;
    values[index] = (Number.isNaN(values[index]) ? 0 : values[index]) + bar.value;
  }
  const shown = [...sums.values()].filter((sum) => sum.value > 0 && sum.value >= style.minValue);
  const largest = Math.max(0, ...shown.map((sum) => sum.value));
  const markers = shown
    .sort((a, b) => a.index - b.index || a.side.localeCompare(b.side))
    .map((sum): BarMarker => {
      const long = sum.side === "long";
      const share = sum.value / largest;
      const common = {
        time: candles[sum.index].time,
        shape: "circle" as const,
        color: long ? style.longColor : style.shortColor,
        size: Math.round((MIN_MARKER_SIZE + (MAX_MARKER_SIZE - MIN_MARKER_SIZE) * Math.sqrt(share)) * 10) / 10,
        text: share >= LABELLED_SHARE ? style.formatValue(sum.value) : undefined,
      };
      if (style.sameQuote && sum.quantity > 0) {
        return { ...common, position: "atPriceMiddle", price: sum.value / sum.quantity };
      }
      return { ...common, position: long ? "belowBar" : "aboveBar" };
    });
  return { markers, longs, shorts };
}
