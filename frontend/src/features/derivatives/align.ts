/**
 * Puts the data of a perpetual on the chart's bars: one value per bar, NaN where there is none.
 * Funding is given in percent per eight hours (contracts settle every 1, 4 or 8 hours, so rates are
 * only comparable that way), the premium in percent of the index price, the open interest in units
 * of the base asset.
 */
import type { Candle } from "@/features/chart/types";
import type { OpenInterestPoint } from "@/features/liquidity/types";
import type { BasisPoint, FundingEstimate, FundingPoint, PremiumBar, SpotPremiumPoint, VenuesBar } from "./types";

const HOUR = 3600;
const FUNDING_HOURS = 8;
/** The periods the backend offers for the open interest, in seconds. */
const OPEN_INTEREST_PERIODS: readonly [string, number][] = [
  ["5m", 300],
  ["15m", 900],
  ["30m", 1800],
  ["1h", 3600],
  ["2h", 7200],
  ["4h", 14400],
  ["6h", 21600],
  ["12h", 43200],
  ["1d", 86400],
];
/** At most this many readings fit one request. */
export const MAX_OPEN_INTEREST_POINTS = 1000;

/** A stretch of time one funding rate applies to, the rate in percent per eight hours. */
type FundingPeriod = { start: number; end: number; percent: number };

/**
 * The stretches the settlements and the estimate cover: each settled rate was earned since the
 * settlement before it, the estimate since the last settlement.
 */
export function fundingPeriods(points: readonly FundingPoint[], estimate: FundingEstimate | null): FundingPeriod[] {
  const periods: FundingPeriod[] = [];
  const add = (start: number, end: number, rate: number) => {
    const hours = Math.max(1, Math.round((end - start) / HOUR));
    periods.push({ start, end, percent: ((rate * FUNDING_HOURS) / hours) * 100 });
  };
  points.forEach((point, i) => {
    // The first settlement is assumed to be as far from its predecessor as from its successor.
    const spacing = i > 0 ? point.time - points[i - 1].time : points.length > 1 ? points[1].time - point.time : FUNDING_HOURS * HOUR;
    add(point.time - spacing, point.time, point.rate);
  });
  const last = points.at(-1);
  if (estimate && last && estimate.time > last.time) {
    add(last.time, estimate.time, estimate.rate);
  }
  return periods;
}

/** The funding of each bar: the mean of the stretches it overlaps, in percent per eight hours. */
export function fundingPerBar(points: readonly FundingPoint[], estimate: FundingEstimate | null, candles: readonly Candle[], barSeconds: number): number[] {
  const periods = fundingPeriods(points, estimate);
  let first = 0;
  return candles.map((candle) => {
    const end = candle.time + barSeconds;
    while (first < periods.length && periods[first].end <= candle.time) {
      first++;
    }
    let sum = 0;
    let count = 0;
    for (let k = first; k < periods.length && periods[k].start < end; k++) {
      sum += periods[k].percent;
      count++;
    }
    return count > 0 ? sum / count : NaN;
  });
}

/** The premium of each bar at its close, in percent of the index price. */
export function premiumPerBar(bars: readonly PremiumBar[], candles: readonly Candle[]): number[] {
  return onBars(new Map(bars.map((bar) => [bar.time, bar.close * 100])), candles);
}

/** The period of the open interest readings for bars of barSeconds: the longest one not above it. */
export function openInterestPeriod(barSeconds: number): { period: string; seconds: number } {
  let chosen = OPEN_INTEREST_PERIODS[0];
  for (const candidate of OPEN_INTEREST_PERIODS) {
    if (candidate[1] <= barSeconds) {
      chosen = candidate;
    }
  }
  return { period: chosen[0], seconds: chosen[1] };
}

/** How many readings of periodSeconds cover the bars, at most one request's worth. */
export function openInterestLimit(candles: readonly Candle[], barSeconds: number, periodSeconds: number): number {
  if (candles.length === 0) {
    return 1;
  }
  const span = candles[candles.length - 1].time + barSeconds - candles[0].time;
  return Math.max(1, Math.min(MAX_OPEN_INTEREST_POINTS, Math.ceil(span / periodSeconds) + 1));
}

/** The open interest at the close of each bar, in units of the base asset. */
export function openInterestPerBar(points: readonly OpenInterestPoint[], candles: readonly Candle[], barSeconds: number, periodSeconds: number): number[] {
  return lastReadingPerBar(points, candles, barSeconds, periodSeconds, (reading) => reading.openInterest);
}

/** The annualised basis of the quarterly contract at the close of each bar, in percent. */
export function basisPerBar(points: readonly BasisPoint[], candles: readonly Candle[], barSeconds: number, periodSeconds: number): number[] {
  return lastReadingPerBar(points, candles, barSeconds, periodSeconds, (reading) => reading.annualized * 100);
}

/** How far Coinbase closed above (positive) or below Binance on each bar, in percent of Binance's close. */
export function coinbasePremiumPerBar(points: readonly SpotPremiumPoint[], candles: readonly Candle[]): number[] {
  return onBars(new Map(points.map((point) => [point.time, ((point.coinbase - point.binance) / point.binance) * 100])), candles);
}

/**
 * The value of each bar by its open time. The newest bar takes the value of the bar before it
 * until its own arrives: the data is read once a minute, so on short timeframes a new bar would
 * otherwise start empty.
 */
function onBars(byTime: ReadonlyMap<number, number>, candles: readonly Candle[]): number[] {
  const values = candles.map((candle) => byTime.get(candle.time) ?? NaN);
  const last = values.length - 1;
  if (last > 0 && Number.isNaN(values[last])) {
    values[last] = values[last - 1];
  }
  return values;
}

/**
 * A value at the close of each bar: that of the last reading before the bar ends. A reading older
 * than one period (or bar) before the bar's start is too old to stand for it.
 */
function lastReadingPerBar<T extends { time: number }>(
  points: readonly T[],
  candles: readonly Candle[],
  barSeconds: number,
  periodSeconds: number,
  value: (reading: T) => number,
): number[] {
  const stale = Math.max(barSeconds, periodSeconds);
  let next = 0;
  return candles.map((candle) => {
    const end = candle.time + barSeconds;
    while (next < points.length && points[next].time < end) {
      next++;
    }
    const reading = next > 0 ? points[next - 1] : undefined;
    return reading && reading.time >= candle.time - stale ? value(reading) : NaN;
  });
}

/** The venues the backend records, in the order the indicators show them. */
export const VENUES = ["binance", "bybit", "okx", "hyperliquid", "deribit"] as const;
/** A recorded bar stands for later chart bars this long: readings come every five minutes, older ones hourly. */
const VENUES_STALE = 3900;

/** The recorded bar of each chart bar: the last one up to the bar's time that is not too old, else null. */
export function venuesPerBar(bars: readonly VenuesBar[], candles: readonly Candle[]): (VenuesBar | null)[] {
  let next = 0;
  return candles.map((candle) => {
    while (next < bars.length && bars[next].time <= candle.time) {
      next++;
    }
    const bar = next > 0 ? bars[next - 1] : undefined;
    return bar && bar.time >= candle.time - VENUES_STALE ? bar : null;
  });
}

/**
 * The venues that reported on an earlier bar but not on the newest one, in the order of VENUES:
 * an outage (or a contract a venue dropped), which makes the sum drop.
 */
export function missingVenues(rows: readonly (VenuesBar | null)[]): string[] {
  const newest = rows.findLast((row) => row !== null);
  if (!newest) {
    return [];
  }
  const seen = new Set<string>();
  for (const row of rows) {
    Object.keys(row?.venues ?? {}).forEach((venue) => seen.add(venue));
  }
  return VENUES.filter((venue) => seen.has(venue) && !(venue in newest.venues));
}

/**
 * How the open interest changed from the bar before, summed over the venues that reported on both:
 * a venue joining or dropping out would otherwise look like positions opened or closed. NaN where
 * one of the two bars has no reading; bars that share one reading change by 0.
 */
export function openInterestChanges(rows: readonly (VenuesBar | null)[]): number[] {
  return rows.map((row, i) => {
    const before = i > 0 ? rows[i - 1] : null;
    if (!row || !before) {
      return NaN;
    }
    let change = 0;
    let shared = false;
    for (const [venue, value] of Object.entries(row.venues)) {
      const earlier = before.venues[venue];
      if (earlier !== undefined) {
        change += value - earlier;
        shared = true;
      }
    }
    return shared ? change : NaN;
  });
}

/**
 * The open-interest-weighted average price (OIWAP) of each bar: the mean typical price of the last
 * length bars, each weighted by how much open interest was opened or closed on it (the size of
 * openInterestChanges). NaN while no bar of the window changed it.
 */
export function openInterestWeightedPrices(rows: readonly (VenuesBar | null)[], candles: readonly Candle[], length: number): number[] {
  const weights = openInterestChanges(rows).map((change) => (Number.isNaN(change) ? 0 : Math.abs(change)));
  const prices = candles.map((candle) => (candle.high + candle.low + candle.close) / 3);
  let weighted = 0;
  let total = 0;
  // Counted apart from the sums, which keep rounding remainders when weights leave the window.
  let weightedBars = 0;
  return candles.map((_, i) => {
    weighted += weights[i] * prices[i];
    total += weights[i];
    weightedBars += weights[i] > 0 ? 1 : 0;
    if (i >= length) {
      weighted -= weights[i - length] * prices[i - length];
      total -= weights[i - length];
      weightedBars -= weights[i - length] > 0 ? 1 : 0;
    }
    return weightedBars > 0 ? weighted / total : NaN;
  });
}

/** The mean of each value and those of the length − 1 bars before it, skipping bars without one; NaN where the bar has none. */
export function smoothed(values: readonly number[], length: number): number[] {
  let sum = 0;
  let count = 0;
  return values.map((value, i) => {
    if (!Number.isNaN(value)) {
      sum += value;
      count++;
    }
    const leaving = i >= length ? values[i - length] : NaN;
    if (!Number.isNaN(leaving)) {
      sum -= leaving;
      count--;
    }
    return Number.isNaN(value) ? NaN : sum / count;
  });
}

/** Older entries followed by fresh ones; a fresh entry replaces the older one of the same time. */
export function mergeByTime<T extends { time: number }>(older: readonly T[], fresh: readonly T[]): T[] {
  if (fresh.length === 0) {
    return [...older];
  }
  const cut = fresh[0].time;
  return [...older.filter((entry) => entry.time < cut), ...fresh];
}
