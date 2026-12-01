/**
 * Candle intervals offered in the chart, matching the backend's supported intervals.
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

export const TIMEFRAMES: readonly Timeframe[] = [
  { value: "1s", label: "1s", seconds: 1, primary: true },
  { value: "1m", label: "1m", seconds: MINUTE, primary: true },
  { value: "3m", label: "3m", seconds: 3 * MINUTE, primary: false },
  { value: "5m", label: "5m", seconds: 5 * MINUTE, primary: true },
  { value: "15m", label: "15m", seconds: 15 * MINUTE, primary: true },
  { value: "30m", label: "30m", seconds: 30 * MINUTE, primary: false },
  { value: "1h", label: "1H", seconds: HOUR, primary: true },
  { value: "2h", label: "2H", seconds: 2 * HOUR, primary: false },
  { value: "4h", label: "4H", seconds: 4 * HOUR, primary: true },
  { value: "6h", label: "6H", seconds: 6 * HOUR, primary: false },
  { value: "8h", label: "8H", seconds: 8 * HOUR, primary: false },
  { value: "12h", label: "12H", seconds: 12 * HOUR, primary: false },
  { value: "1d", label: "1D", seconds: DAY, primary: true },
  { value: "3d", label: "3D", seconds: 3 * DAY, primary: false },
  { value: "1w", label: "1W", seconds: 7 * DAY, primary: true },
  { value: "1M", label: "1M", seconds: 30 * DAY, primary: false },
];

export const DEFAULT_TIMEFRAME = "15m";

/** Returns the timeframe for an interval code, or undefined for unknown codes. */
export function findTimeframe(value: string): Timeframe | undefined {
  return TIMEFRAMES.find((timeframe) => timeframe.value === value);
}
