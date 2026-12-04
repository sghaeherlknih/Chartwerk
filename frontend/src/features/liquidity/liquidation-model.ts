/**
 * Estimated liquidation levels of perpetual futures, in the manner of the common "liquidation
 * heatmap" models. Nobody outside the exchange knows where traders' positions would be
 * liquidated, so this is an estimate from public data:
 *
 * - When the open interest grows between two readings, new positions were opened somewhere in the
 *   range of the bar of that period, most of them near its typical price. Every contract has a
 *   long and a short side, so the same value is opened on both sides, spread over typical
 *   leverages (LEVERAGE_TIERS).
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
import { fullStrengthValue } from "./heatmap-scale";
import type { Heatmap, HeatmapColumn, OpenInterestPoint } from "./types";

/** Assumed leverages of new positions and the share of the opened value each takes. */
export const LEVERAGE_TIERS: readonly { leverage: number; share: number }[] = [
  { leverage: 5, share: 0.1 },
  { leverage: 10, share: 0.25 },
  { leverage: 20, share: 0.2 },
  { leverage: 25, share: 0.15 },
  { leverage: 50, share: 0.15 },
  { leverage: 75, share: 0.05 },
  { leverage: 100, share: 0.1 },
];

/** Maintenance margin of small positions: the exchange liquidates this much before the margin is gone. */
export const MAINTENANCE_MARGIN = 0.005;

/** Bucket height relative to the price. */
const BUCKET_FRACTION = 0.0005;
/** Levels below this share of the largest one are dropped. */
const NEGLIGIBLE = 1e-4;
/** More buckets than this mean unusable prices; no estimate then. */
const MAX_BUCKETS = 1_000_000;

/** Readings of the open interest for a lookback in days: the period and how many readings. */
export type LiquidationWindow = { period: string; seconds: number; points: number };

/** How far the provider's own history of the open interest reaches (it keeps about 30 days). */
export const PROVIDER_DAYS = 29;
/** The longest lookback: the backend records the open interest of some contracts for longer. */
export const MAX_LOOKBACK_DAYS = 365;

/**
 * Short lookbacks use finer readings. One request holds at most 1000 readings and 1000 bars, so
 * lookbacks beyond the provider's month read four-hourly (up to 150 days) or twelve-hourly ones.
 */
export function liquidationWindow(days: number): LiquidationWindow {
  const whole = Math.max(1, Math.min(MAX_LOOKBACK_DAYS, Math.round(days)));
  if (whole <= 2) return { period: "5m", seconds: 300, points: whole * 288 };
  if (whole <= 7) return { period: "15m", seconds: 900, points: whole * 96 };
  if (whole <= PROVIDER_DAYS) return { period: "1h", seconds: 3600, points: whole * 24 };
  if (whole <= 150) return { period: "4h", seconds: 14_400, points: whole * 6 };
  return { period: "12h", seconds: 43_200, points: whole * 2 };
}

/**
 * Whole days the readings reach back when they end before the lookback begins (the recording is
 * younger, or only the provider's month is there); null when they cover it.
 */
export function shortfallDays(points: readonly OpenInterestPoint[], window: LiquidationWindow): number | null {
  if (points.length === 0 || points.length >= window.points) {
    return null;
  }
  const covered = points[points.length - 1].time - points[0].time + window.seconds;
  return Math.max(0, Math.floor(covered / 86_400));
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

/** A column of levels: typed arrays, so the part the price has not reached is a view, not a copy. */
type LevelColumn = HeatmapColumn & { lower: Float32Array; upper: Float32Array };

export type LiquidationModel = {
  /** One column per reading: the levels open at that reading, before its bar traded. */
  heatmap: Heatmap & { columns: LevelColumn[] };
  step: number;
  /** Seconds between two readings. */
  period: number;
  /** Time of the newest reading. */
  lastTime: number;
  /** The bars of the readings' period from the newest reading on, as loaded with the readings. */
  laterBars: Candle[];
};

/**
 * Estimates the liquidation levels from readings of the open interest (oldest first, one every
 * `period` seconds) and bars of the same length (their ranges tell where positions were opened
 * and which levels the price reached). Column i shows the levels open at reading i. Returns null
 * without enough data.
 */
export function estimateLiquidations(points: readonly OpenInterestPoint[], candles: readonly Candle[], period: number): LiquidationModel | null {
  const price = candles.at(-1)?.close ?? 0;
  if (points.length < 2 || !(price > 0)) {
    return null;
  }
  const step = niceStep(price * BUCKET_FRACTION);
  const levels = emptyLevels(points, candles, step);
  if (!levels) {
    return null;
  }
  const columns: LevelColumn[] = [];
  for (let i = 1; i < points.length; i++) {
    const previous = points[i - 1];
    const current = points[i];
    // The bars between the two readings (more than one where readings are missing): first the
    // levels they reached, then the positions opened in them, spread over their common range.
    const bar = spanOf(candles, firstAtOrAfter(candles, previous.time), firstAtOrAfter(candles, current.time));
    if (bar) {
      levels.longs.clearFrom(longsReachedFrom(bar.low, step));
      levels.shorts.clearUpTo(shortsReachedTo(bar.high, step));
    }
    const change = current.openInterest - previous.openInterest;
    if (change > 0) {
      const typical = bar ? (bar.high + bar.low + bar.close) / 3 : readingPrice(current);
      if (typical > 0) {
        openPositions(levels, change * typical, bar && bar.low > 0 ? bar.low : typical, typical, bar ? bar.high : typical, step);
      }
    } else if (change < 0 && previous.openInterest > 0) {
      scale(levels, current.openInterest / previous.openInterest);
    }
    const [lowerFrom, lower] = levels.longs.snapshot();
    const [upperFrom, upper] = levels.shorts.snapshot();
    columns.push({ time: current.time, step, lowerFrom, lower, upperFrom, upper });
  }
  const lastTime = points[points.length - 1].time;
  return {
    heatmap: { columns, period, extendLast: true, reference: fullStrengthValue(columns) },
    step,
    period,
    lastTime,
    laterBars: candles.filter((candle) => candle.time >= lastTime),
  };
}

/**
 * The heatmap for a chart with the given bars. The newest column loses the levels that bars
 * since the newest reading have reached, so it shows what is open now. On a chart with bars
 * shorter than the readings' period a level also ends at the bar that reached it instead of
 * running on to the next reading: such a column is split where a bar reached a level.
 */
export function liquidationHeatmap(model: LiquidationModel, bars: readonly Candle[], barSeconds: number): Heatmap {
  const columns = model.heatmap.columns;
  const last = columns.length - 1;
  if (barSeconds >= model.period) {
    let open = columns[last];
    for (const bar of model.laterBars) {
      open = withoutReached(open, bar);
    }
    for (let i = firstAtOrAfter(bars, model.lastTime); i < bars.length; i++) {
      open = withoutReached(open, bars[i]);
    }
    return open === columns[last] ? model.heatmap : { ...model.heatmap, columns: [...columns.slice(0, last), open] };
  }
  const refined: HeatmapColumn[] = [];
  let next = firstAtOrAfter(bars, columns[0].time);
  for (let i = 0; i <= last; i++) {
    const end = i < last ? columns[i + 1].time : Infinity;
    const from = next;
    while (next < bars.length && bars[next].time < end) {
      next++;
    }
    if (next === from) {
      refined.push(columns[i]);
    } else {
      for (const part of splitByBars(columns[i], bars, from, next, end, barSeconds)) {
        refined.push(part);
      }
    }
  }
  return { ...model.heatmap, columns: refined };
}

type Split = { first: Candle; last: Candle; count: number; live: boolean; parts: LevelColumn[] };

/** The parts of the columns already split, kept while their bars stay the same (all but the forming one do). */
const splits = new WeakMap<LevelColumn, Split>();

/**
 * Splits a column that lasts until `end` by its bars `from` to `to` (exclusive). A closed bar that
 * reached a level ends it at its right edge, like a reading does; what the forming bar reaches is
 * gone at once, so the open levels are never stale.
 */
function splitByBars(column: LevelColumn, bars: readonly Candle[], from: number, to: number, end: number, barSeconds: number): LevelColumn[] {
  const live = to === bars.length;
  const known = splits.get(column);
  if (known && known.first === bars[from] && known.last === bars[to - 1] && known.count === to - from && known.live === live) {
    return known.parts;
  }
  const parts: LevelColumn[] = [];
  let current = column;
  for (let i = from; i < to; i++) {
    const bar = bars[i];
    const rest = withoutReached(current, bar);
    if (rest === current) {
      continue;
    }
    const start = i === bars.length - 1 ? Math.max(bar.time, current.time) : bar.time + barSeconds;
    if (start >= end) {
      continue; // the next reading's column takes over
    }
    if (start > current.time) {
      parts.push(current);
    }
    current = { ...rest, time: start };
  }
  parts.push(current);
  splits.set(column, { first: bars[from], last: bars[to - 1], count: to - from, live, parts });
  return parts;
}

/** The column without the levels the bar reached; the same column when it reached none. */
function withoutReached(column: LevelColumn, bar: Candle): LevelColumn {
  const { step } = column;
  let { lowerFrom, lower, upperFrom, upper } = column;
  const reachedFrom = longsReachedFrom(bar.low, step);
  if (lower.length > 0 && reachedFrom < lowerFrom + lower.length) {
    let keep = Math.max(0, reachedFrom - lowerFrom);
    while (keep > 0 && !(lower[keep - 1] > 0)) keep--;
    lower = lower.subarray(0, keep);
  }
  const reachedTo = shortsReachedTo(bar.high, step);
  if (upper.length > 0 && reachedTo >= upperFrom) {
    let drop = Math.min(upper.length, reachedTo - upperFrom + 1);
    while (drop < upper.length && !(upper[drop] > 0)) drop++;
    upper = upper.subarray(drop);
    upperFrom += drop;
  }
  if (lower === column.lower && upper === column.upper) {
    return column;
  }
  if (lower.length === 0) lowerFrom = 0;
  if (upper.length === 0) upperFrom = 0;
  return { time: column.time, step, lowerFrom, lower, upperFrom, upper };
}

/** The bars `from` to `to` (exclusive) as one: their lowest low, highest high and last close; null without bars. */
function spanOf(bars: readonly Candle[], from: number, to: number): { low: number; high: number; close: number } | null {
  if (from >= to) {
    return null;
  }
  let low = bars[from].low;
  let high = bars[from].high;
  for (let i = from + 1; i < to; i++) {
    if (bars[i].low < low) low = bars[i].low;
    if (bars[i].high > high) high = bars[i].high;
  }
  return { low, high, close: bars[to - 1].close };
}

/** Index of the first bar that opens at or after the time. */
function firstAtOrAfter(bars: readonly Candle[], time: number): number {
  let low = 0;
  let high = bars.length;
  while (low < high) {
    const middle = (low + high) >> 1;
    if (bars[middle].time < time) low = middle + 1;
    else high = middle;
  }
  return low;
}

function bucketOf(price: number, step: number): number {
  return Math.floor(price / step + 1e-9);
}

/** Longs are liquidated when the price falls to them: the lowest long bucket a low reaches (its middle counts). */
function longsReachedFrom(low: number, step: number): number {
  return Math.ceil(low / step - 0.5 - 1e-9);
}

/** Shorts are liquidated when the price rises to them: the highest short bucket a high reaches. */
function shortsReachedTo(high: number, step: number): number {
  return Math.floor(high / step - 0.5 + 1e-9);
}

/** Price of the perpetual at a reading: the value of the open interest per contract. */
function readingPrice(point: OpenInterestPoint): number {
  return point.openInterest > 0 ? point.value / point.openInterest : 0;
}

/** The open levels of one side: the value per bucket, bucket `base + i` at index i. */
class Side {
  private readonly values: Float64Array;
  /** Indexes of the lowest and highest bucket with a value; first > last while there is none. */
  private first: number;
  private last = -1;

  constructor(
    private readonly base: number,
    size: number,
  ) {
    this.values = new Float64Array(size);
    this.first = size;
  }

  add(bucket: number, value: number): void {
    const index = bucket - this.base;
    if (index < 0 || index >= this.values.length || !(value > 0)) {
      return;
    }
    this.values[index] += value;
    if (index < this.first) this.first = index;
    if (index > this.last) this.last = index;
  }

  /** Removes this bucket and all above it. */
  clearFrom(bucket: number): void {
    const from = Math.max(this.first, bucket - this.base);
    if (from <= this.last) {
      this.values.fill(0, from, this.last + 1);
      this.last = from - 1;
      this.tighten();
    }
  }

  /** Removes this bucket and all below it. */
  clearUpTo(bucket: number): void {
    const to = Math.min(this.last, bucket - this.base);
    if (to >= this.first) {
      this.values.fill(0, this.first, to + 1);
      this.first = to + 1;
      this.tighten();
    }
  }

  largest(): number {
    let largest = 0;
    for (let i = this.first; i <= this.last; i++) {
      if (this.values[i] > largest) largest = this.values[i];
    }
    return largest;
  }

  /** Multiplies every level and drops those below the threshold. */
  scale(factor: number, threshold: number): void {
    for (let i = this.first; i <= this.last; i++) {
      const value = this.values[i] * factor;
      this.values[i] = value < threshold ? 0 : value;
    }
    this.tighten();
  }

  /** The lowest bucket with a value and the values from there up to the highest one. */
  snapshot(): [number, Float32Array] {
    if (this.first > this.last) {
      return [0, new Float32Array(0)];
    }
    return [this.base + this.first, new Float32Array(this.values.subarray(this.first, this.last + 1))];
  }

  private tighten(): void {
    while (this.first <= this.last && this.values[this.last] === 0) this.last--;
    while (this.first <= this.last && this.values[this.first] === 0) this.first++;
    if (this.first > this.last) {
      this.first = this.values.length;
      this.last = -1;
    }
  }
}

type Levels = { longs: Side; shorts: Side };

/** Room for every level the prices of the lookback can produce; null when they are unusable. */
function emptyLevels(points: readonly OpenInterestPoint[], candles: readonly Candle[], step: number): Levels | null {
  let lowest = Infinity;
  let highest = 0;
  for (const candle of candles) {
    if (candle.low > 0 && candle.low < lowest) lowest = candle.low;
    if (candle.high > highest) highest = candle.high;
  }
  for (const point of points) {
    const price = readingPrice(point);
    if (price > 0 && price < lowest) lowest = price;
    if (price > highest) highest = price;
  }
  const widest = Math.min(...LEVERAGE_TIERS.map((tier) => tier.leverage));
  const base = bucketOf(liquidationPrices(lowest, widest).long, step) - 1;
  const size = bucketOf(liquidationPrices(highest, widest).short, step) - base + 2;
  if (!Number.isFinite(base) || !(size > 0) || size > MAX_BUCKETS) {
    return null;
  }
  return { longs: new Side(base, size), shorts: new Side(base, size) };
}

/**
 * Opens positions worth `value` on both sides. Their entries lie between low and high, most of
 * them near the typical price (a triangular distribution), so each leverage gives a band of
 * liquidation prices as high as the bar, not one line.
 */
function openPositions(levels: Levels, value: number, low: number, typical: number, high: number, step: number): void {
  for (const { leverage, share } of LEVERAGE_TIERS) {
    const factor = liquidationPrices(1, leverage);
    spread(levels.longs, value * share, low * factor.long, typical * factor.long, high * factor.long, step);
    spread(levels.shorts, value * share, low * factor.short, typical * factor.short, high * factor.short, step);
  }
}

function spread(side: Side, value: number, low: number, peak: number, high: number, step: number): void {
  const first = bucketOf(low, step);
  const last = bucketOf(high, step);
  if (!(last > first)) {
    side.add(bucketOf(peak, step), value);
    return;
  }
  let below = 0;
  for (let bucket = first; bucket <= last; bucket++) {
    const upTo = bucket === last ? 1 : triangularShare((bucket + 1) * step, low, peak, high);
    side.add(bucket, value * (upTo - below));
    below = upTo;
  }
}

/** Share of a triangular distribution from low to high with its peak in between that lies below x. */
export function triangularShare(x: number, low: number, peak: number, high: number): number {
  if (x <= low) return 0;
  if (x >= high) return 1;
  if (x <= peak) return (x - low) ** 2 / ((high - low) * (peak - low));
  return 1 - (high - x) ** 2 / ((high - low) * (high - peak));
}

function scale(levels: Levels, factor: number): void {
  const threshold = Math.max(levels.longs.largest(), levels.shorts.largest()) * factor * NEGLIGIBLE;
  levels.longs.scale(factor, threshold);
  levels.shorts.scale(factor, threshold);
}
