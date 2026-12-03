/**
 * Estimated liquidation levels of perpetual futures, in the manner of the common "liquidation
 * heatmap" models. Nobody outside the exchange knows where traders' positions would be
 * liquidated, so this is an estimate from public data:
 *
 * - When the open interest grows between two readings, new positions were opened at about the
 *   average price of that period. Every contract has a long and a short side, so the same value
 *   is opened on both sides, spread over typical leverages (LEVERAGE_TIERS).
 * - A long position opened at `entry` with leverage L is liquidated near
 *   entry * (1 - 1/L + maintenance margin), a short one near entry * (1 + 1/L - maintenance margin).
 * - When the open interest shrinks, positions were closed: every open level shrinks by the same
 *   share.
 * - A level the price reaches is gone: those positions were liquidated (or closed before).
 *
 * The result shows where liquidations cluster, not exact amounts. Positions opened before the
 * first reading are unknown.
 */
import type { Candle } from "@/features/chart/types";
import type { Heatmap, HeatmapColumn, OpenInterestPoint } from "./types";

/** Assumed leverages of new positions and the share of the opened value each takes. */
export const LEVERAGE_TIERS: readonly { leverage: number; share: number }[] = [
  { leverage: 10, share: 0.3 },
  { leverage: 25, share: 0.3 },
  { leverage: 50, share: 0.25 },
  { leverage: 100, share: 0.15 },
];

/** Maintenance margin of small positions: the exchange liquidates this much before the margin is gone. */
export const MAINTENANCE_MARGIN = 0.005;

/** Bucket height relative to the price. */
const BUCKET_FRACTION = 0.001;
/** Levels below this share of the largest one are dropped. */
const NEGLIGIBLE = 1e-4;

/** Readings of the open interest for a lookback in days: the period and how many readings. */
export type LiquidationWindow = { period: string; seconds: number; points: number };

/** Short lookbacks use finer readings; the provider keeps about 30 days. */
export function liquidationWindow(days: number): LiquidationWindow {
  const whole = Math.max(1, Math.min(29, Math.round(days)));
  if (whole <= 2) return { period: "5m", seconds: 300, points: whole * 288 };
  if (whole <= 7) return { period: "15m", seconds: 900, points: whole * 96 };
  return { period: "1h", seconds: 3600, points: whole * 24 };
}

/** Rounds a positive value to 1, 2, 2.5 or 5 times a power of ten (round bucket edges). */
export function niceStep(value: number): number {
  const magnitude = 10 ** Math.floor(Math.log10(value));
  let best = magnitude;
  for (const factor of [1, 2, 2.5, 5, 10]) {
    if (Math.abs(factor * magnitude - value) < Math.abs(best - value)) best = factor * magnitude;
  }
  return best;
}

export function liquidationPrices(entry: number, leverage: number): { long: number; short: number } {
  return {
    long: entry * (1 - 1 / leverage + MAINTENANCE_MARGIN),
    short: entry * (1 + 1 / leverage - MAINTENANCE_MARGIN),
  };
}

/** Value of open long and short levels per bucket. */
type Levels = { longs: Map<number, number>; shorts: Map<number, number> };

/** The heatmap plus the open levels behind its newest column, so later bars can update it. */
export type LiquidationModel = {
  heatmap: Heatmap;
  levels: Levels;
  step: number;
  /** Time of the newest reading. */
  lastTime: number;
};

/**
 * Estimates the liquidation levels from readings of the open interest (oldest first, one every
 * `period` seconds) and bars of the same length (their highs and lows tell which levels the price
 * reached). Column i shows the levels open at reading i. Returns null without enough data.
 */
export function estimateLiquidations(points: readonly OpenInterestPoint[], candles: readonly Candle[], period: number): LiquidationModel | null {
  const price = candles.at(-1)?.close ?? 0;
  if (points.length < 2 || !(price > 0)) {
    return null;
  }
  const step = niceStep(price * BUCKET_FRACTION);
  const levels: Levels = { longs: new Map(), shorts: new Map() };
  const barAt = new Map(candles.map((candle) => [candle.time, candle]));
  const columns: HeatmapColumn[] = [];
  for (let i = 1; i < points.length; i++) {
    const previous = points[i - 1];
    const current = points[i];
    // The bar between the two readings: first the levels it reached, then the positions opened in it.
    const bar = barAt.get(previous.time);
    if (bar) {
      removeReached(levels, bar, step);
    }
    const change = current.openInterest - previous.openInterest;
    if (change > 0) {
      const entry = bar ? (bar.high + bar.low + bar.close) / 3 : current.openInterest > 0 ? current.value / current.openInterest : 0;
      if (entry > 0) {
        openPositions(levels, change * entry, entry, step);
      }
    } else if (change < 0 && previous.openInterest > 0) {
      scale(levels, current.openInterest / previous.openInterest);
    }
    columns.push(toColumn(current.time, levels, step));
  }
  const lastTime = points[points.length - 1].time;
  const model: LiquidationModel = { heatmap: { columns, period, extendLast: true }, levels, step, lastTime };
  return withLaterBars(model, candles);
}

/**
 * The model with the levels removed that bars from the newest reading on have reached (the
 * forming bar of the readings' period, the chart's live bars); only the newest column changes.
 */
export function withLaterBars(model: LiquidationModel, bars: readonly Candle[]): LiquidationModel {
  const later = bars.filter((bar) => bar.time >= model.lastTime);
  if (later.length === 0) {
    return model;
  }
  const levels: Levels = { longs: new Map(model.levels.longs), shorts: new Map(model.levels.shorts) };
  for (const bar of later) {
    removeReached(levels, bar, model.step);
  }
  const columns = model.heatmap.columns.slice(0, -1);
  columns.push(toColumn(model.lastTime, levels, model.step));
  return { ...model, heatmap: { ...model.heatmap, columns }, levels };
}

function bucketOf(price: number, step: number): number {
  return Math.floor(price / step + 1e-9);
}

function openPositions(levels: Levels, value: number, entry: number, step: number): void {
  for (const { leverage, share } of LEVERAGE_TIERS) {
    const { long, short } = liquidationPrices(entry, leverage);
    add(levels.longs, bucketOf(long, step), value * share);
    add(levels.shorts, bucketOf(short, step), value * share);
  }
}

function add(side: Map<number, number>, bucket: number, value: number): void {
  side.set(bucket, (side.get(bucket) ?? 0) + value);
}

/** Longs are liquidated when the price falls to them, shorts when it rises to them. */
function removeReached(levels: Levels, bar: Candle, step: number): void {
  for (const bucket of levels.longs.keys()) {
    if (bar.low <= (bucket + 0.5) * step) levels.longs.delete(bucket);
  }
  for (const bucket of levels.shorts.keys()) {
    if (bar.high >= (bucket + 0.5) * step) levels.shorts.delete(bucket);
  }
}

function scale(levels: Levels, factor: number): void {
  let largest = 0;
  for (const side of [levels.longs, levels.shorts]) {
    for (const [bucket, value] of side) {
      side.set(bucket, value * factor);
      largest = Math.max(largest, value * factor);
    }
  }
  for (const side of [levels.longs, levels.shorts]) {
    for (const [bucket, value] of side) {
      if (value < largest * NEGLIGIBLE) side.delete(bucket);
    }
  }
}

function toColumn(time: number, levels: Levels, step: number): HeatmapColumn {
  const [lowerFrom, lower] = toArray(levels.longs);
  const [upperFrom, upper] = toArray(levels.shorts);
  return { time, step, lowerFrom, lower, upperFrom, upper };
}

function toArray(side: Map<number, number>): [number, Float32Array] {
  if (side.size === 0) {
    return [0, new Float32Array(0)];
  }
  let lowest = Infinity;
  let highest = -Infinity;
  for (const bucket of side.keys()) {
    lowest = Math.min(lowest, bucket);
    highest = Math.max(highest, bucket);
  }
  const values = new Float32Array(highest - lowest + 1);
  for (const [bucket, value] of side) {
    values[bucket - lowest] = value;
  }
  return [lowest, values];
}
