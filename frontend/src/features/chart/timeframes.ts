/**
 * Candle intervals offered in the chart: presets plus custom ones such as 45m, 10H or 2W, which
 * the backend builds from the exchange's native intervals.
 */

export type Timeframe = {
  /** Interval code sent to the backend. */
  value: string;
  /** Short label shown on the toolbar. */
  label: string;
  /** Nominal length in seconds. */
  seconds: number;
  /** Shown directly on the toolbar instead of in the "more" menu. */
  primary: boolean;
};

const MINUTE = 60;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

export const TIMEFRAME_UNITS = ["s", "m", "h", "d", "w", "M"] as const;
export type TimeframeUnit = (typeof TIMEFRAME_UNITS)[number];

/** Presets in the toolbar and its menu, from short to long. */
export const TIMEFRAMES: readonly Timeframe[] = [
  { value: "1s", label: "1s", seconds: 1, primary: true },
  { value: "5s", label: "5s", seconds: 5, primary: false },
  { value: "10s", label: "10s", seconds: 10, primary: false },
  { value: "15s", label: "15s", seconds: 15, primary: false },
  { value: "30s", label: "30s", seconds: 30, primary: false },
  { value: "1m", label: "1m", seconds: MINUTE, primary: true },
  { value: "3m", label: "3m", seconds: 3 * MINUTE, primary: false },
  { value: "5m", label: "5m", seconds: 5 * MINUTE, primary: true },
  { value: "15m", label: "15m", seconds: 15 * MINUTE, primary: true },
  { value: "30m", label: "30m", seconds: 30 * MINUTE, primary: false },
  { value: "45m", label: "45m", seconds: 45 * MINUTE, primary: false },
  { value: "1h", label: "1H", seconds: HOUR, primary: true },
  { value: "2h", label: "2H", seconds: 2 * HOUR, primary: false },
  { value: "3h", label: "3H", seconds: 3 * HOUR, primary: false },
  { value: "4h", label: "4H", seconds: 4 * HOUR, primary: true },
  { value: "6h", label: "6H", seconds: 6 * HOUR, primary: false },
  { value: "8h", label: "8H", seconds: 8 * HOUR, primary: false },
  { value: "12h", label: "12H", seconds: 12 * HOUR, primary: false },
  { value: "1d", label: "1D", seconds: DAY, primary: true },
  { value: "2d", label: "2D", seconds: 2 * DAY, primary: false },
  { value: "3d", label: "3D", seconds: 3 * DAY, primary: false },
  { value: "1w", label: "1W", seconds: 7 * DAY, primary: true },
  { value: "1M", label: "1M", seconds: 30 * DAY, primary: false },
];

export const DEFAULT_TIMEFRAME = "15m";

/**
 * Rules for custom timeframes; must match the backend (internal/market/interval.go): the count
 * has to be buildable from a native interval ("bases", in units of the same kind) with at most
 * MAX_AGGREGATION_FACTOR native bars per bar.
 */
const UNIT_RULES: Record<TimeframeUnit, { seconds: number; max: number; bases: number[]; label: string }> = {
  s: { seconds: 1, max: 59, bases: [1], label: "s" },
  m: { seconds: MINUTE, max: 720, bases: [30, 15, 5, 3, 1], label: "m" },
  h: { seconds: HOUR, max: 168, bases: [12, 8, 6, 4, 2, 1], label: "H" },
  d: { seconds: DAY, max: 365, bases: [1], label: "D" },
  w: { seconds: 7 * DAY, max: 52, bases: [1], label: "W" },
  M: { seconds: 30 * DAY, max: 12, bases: [1], label: "M" },
};
const MAX_AGGREGATION_FACTOR = 60;
const CODE_PATTERN = /^([1-9][0-9]{0,2})([smhdwM])$/;

/** Largest count of a unit the backend accepts (also limited by the base rule). */
export function maxCount(unit: TimeframeUnit): number {
  const rule = UNIT_RULES[unit];
  return Math.min(rule.max, rule.bases[0] * MAX_AGGREGATION_FACTOR);
}

/** The interval code for a count and unit, e.g. 45 and "m" give "45m". */
export function intervalCode(count: number, unit: TimeframeUnit): string {
  return `${count}${unit}`;
}

/** Parses any interval code the backend can serve, preset or custom; undefined otherwise. */
export function parseInterval(value: string): Timeframe | undefined {
  const match = CODE_PATTERN.exec(value);
  if (!match) {
    return undefined;
  }
  const count = Number(match[1]);
  const unit = match[2] as TimeframeUnit;
  const rule = UNIT_RULES[unit];
  const base = rule.bases.find((candidate) => count % candidate === 0);
  if (count > rule.max || base === undefined || count / base > MAX_AGGREGATION_FACTOR) {
    return undefined;
  }
  return { value, label: `${count}${rule.label}`, seconds: count * rule.seconds, primary: false };
}

/** Returns the timeframe for an interval code (preset or custom), or undefined for invalid codes. */
export function findTimeframe(value: string): Timeframe | undefined {
  return TIMEFRAMES.find((timeframe) => timeframe.value === value) ?? parseInterval(value);
}

/** Whether a code is one of the presets (custom ones are remembered separately). */
export function isPreset(value: string): boolean {
  return TIMEFRAMES.some((timeframe) => timeframe.value === value);
}
