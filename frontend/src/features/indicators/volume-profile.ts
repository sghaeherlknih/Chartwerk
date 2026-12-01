/**
 * Volume profile of a range of bars: traded volume per price row, split into volume of rising
 * and falling bars, with the point of control (row with the most volume) and the value area (the
 * rows around it that hold a given share of all volume).
 *
 * Bars carry no volume-at-price data, so each bar's volume is spread evenly over its high-low
 * range - the usual approximation without tick data.
 */
import type { Candle } from "@/features/chart/types";

export type VolumeProfileRow = { low: number; high: number; up: number; down: number };

export type VolumeProfile = {
  rows: VolumeProfileRow[];
  /** Index of the row with the most volume. */
  poc: number;
  /** First and last row index of the value area (inclusive). */
  valueAreaLow: number;
  valueAreaHigh: number;
  /** Largest row volume, for scaling. */
  maxVolume: number;
  totalVolume: number;
};

/**
 * Profile of the bars in the logical range from..to with `rowCount` price rows; null when the
 * range holds no volume. A bar counts when its centre (its logical index) is visible, i.e. lies
 * at most half a bar outside the range.
 */
export function computeVolumeProfile(candles: readonly Candle[], from: number, to: number, rowCount: number, valueAreaPercent: number): VolumeProfile | null {
  const [first, last] = visibleBars(candles.length, from, to);
  if (last < first || rowCount < 1) {
    return null;
  }
  let low = Infinity;
  let high = -Infinity;
  for (let i = first; i <= last; i++) {
    low = Math.min(low, candles[i].low);
    high = Math.max(high, candles[i].high);
  }
  const count = high > low ? rowCount : 1;
  const step = high > low ? (high - low) / count : 1;
  const rows: VolumeProfileRow[] = Array.from({ length: count }, (_, i) => ({ low: low + i * step, high: i === count - 1 ? Math.max(high, low + step) : low + (i + 1) * step, up: 0, down: 0 }));
  const rowOf = (price: number) => Math.min(count - 1, Math.max(0, Math.floor((price - low) / step)));

  for (let i = first; i <= last; i++) {
    const candle = candles[i];
    if (!(candle.volume > 0)) {
      continue;
    }
    const side = candle.close >= candle.open ? "up" : "down";
    const range = candle.high - candle.low;
    if (range <= 0) {
      rows[rowOf(candle.close)][side] += candle.volume;
      continue;
    }
    for (let r = rowOf(candle.low); r <= rowOf(candle.high); r++) {
      const overlap = Math.min(candle.high, rows[r].high) - Math.max(candle.low, rows[r].low);
      if (overlap > 0) {
        rows[r][side] += (candle.volume * overlap) / range;
      }
    }
  }

  const totals = rows.map((row) => row.up + row.down);
  const totalVolume = totals.reduce((sum, value) => sum + value, 0);
  if (totalVolume <= 0) {
    return null;
  }
  const maxVolume = Math.max(...totals);
  const poc = totals.indexOf(maxVolume);

  // Value area: grow from the point of control towards the heavier neighbouring row.
  const target = (totalVolume * Math.min(100, Math.max(0, valueAreaPercent))) / 100;
  let valueAreaLow = poc;
  let valueAreaHigh = poc;
  let covered = totals[poc];
  while (covered < target && (valueAreaLow > 0 || valueAreaHigh < count - 1)) {
    const below = valueAreaLow > 0 ? totals[valueAreaLow - 1] : -1;
    const above = valueAreaHigh < count - 1 ? totals[valueAreaHigh + 1] : -1;
    if (above >= below) {
      valueAreaHigh += 1;
      covered += above;
    } else {
      valueAreaLow -= 1;
      covered += below;
    }
  }
  return { rows, poc, valueAreaLow, valueAreaHigh, maxVolume, totalVolume };
}

/** First and last index of the bars visible in a logical range, clamped to the data. */
export function visibleBars(count: number, from: number, to: number): [number, number] {
  return [Math.max(0, Math.ceil(from - 0.5)), Math.min(count - 1, Math.floor(to + 0.5))];
}
