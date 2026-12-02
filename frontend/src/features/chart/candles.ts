/**
 * Pure functions on candle series: merging live updates and history pages, Heikin Ashi
 * transformation and the 24h change.
 */
import type { Candle } from "./types";

/** Upper bound of bars kept in memory per chart, so scrolling far back cannot exhaust memory. */
export const MAX_CANDLES = 20_000;

/** Stock charts keep a sliding window of this many bars (the backend sends no more). */
export const STOCK_MAX_CANDLES = 500;

/**
 * Applies a live update: replaces the bar with the same open time, appends a newer bar, and
 * ignores updates older than the last bar (late messages after a reconnect). The oldest bars
 * beyond `limit` are dropped.
 */
export function mergeCandle(candles: readonly Candle[], update: Candle, limit = MAX_CANDLES): Candle[] {
  const last = candles.at(-1);
  if (!last || update.time > last.time) {
    return trimToLimit([...candles, update], limit);
  }
  if (update.time === last.time) {
    return [...candles.slice(0, -1), update];
  }
  return candles as Candle[];
}

/**
 * Combines two sorted series. Bars from `incoming` win where both have the same open time; the
 * result is sorted, free of duplicates and capped at `limit` (keeping the newest bars).
 */
export function mergeSeries(current: readonly Candle[], incoming: readonly Candle[], limit = MAX_CANDLES): Candle[] {
  const byTime = new Map<number, Candle>();
  for (const candle of current) {
    byTime.set(candle.time, candle);
  }
  for (const candle of incoming) {
    byTime.set(candle.time, candle);
  }
  const merged = [...byTime.values()].sort((a, b) => a.time - b.time);
  return trimToLimit(merged, limit);
}

/**
 * Heikin Ashi bars: close = OHLC average, open = midpoint of the previous HA bar's open and close
 * (the first bar starts from its own open/close midpoint), high/low include both.
 */
export function heikinAshi(candles: readonly Candle[]): Candle[] {
  const result: Candle[] = [];
  for (const candle of candles) {
    const previous = result.at(-1);
    const close = (candle.open + candle.high + candle.low + candle.close) / 4;
    const open = previous ? (previous.open + previous.close) / 2 : (candle.open + candle.close) / 2;
    result.push({
      time: candle.time,
      open,
      high: Math.max(candle.high, open, close),
      low: Math.min(candle.low, open, close),
      close,
      volume: candle.volume,
    });
  }
  return result;
}

/** Percentage change from `from` to `to`; 0 when `from` is 0. */
export function percentChange(from: number, to: number): number {
  return from === 0 ? 0 : ((to - from) / from) * 100;
}

function trimToLimit(candles: Candle[], limit: number): Candle[] {
  return candles.length > limit ? candles.slice(candles.length - limit) : candles;
}

/** Index of the bar with the given open time (binary search), or -1. */
export function findCandleIndex(candles: readonly Candle[], time: number): number {
  let low = 0;
  let high = candles.length - 1;
  while (low <= high) {
    const middle = Math.floor((low + high) / 2);
    const candidate = candles[middle].time;
    if (candidate === time) {
      return middle;
    }
    if (candidate < time) {
      low = middle + 1;
    } else {
      high = middle - 1;
    }
  }
  return -1;
}

/** Finds the bar with the given open time, or undefined. */
export function findCandle(candles: readonly Candle[], time: number): Candle | undefined {
  const index = findCandleIndex(candles, time);
  return index === -1 ? undefined : candles[index];
}
