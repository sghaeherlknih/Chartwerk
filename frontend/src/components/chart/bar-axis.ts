/**
 * Conversions between x and bar positions with fractions (a moment between two bars).
 * lightweight-charts converts whole bar positions only: logicalToCoordinate returns 0 for a
 * fraction and coordinateToLogical rounds up to the next bar. Bars are evenly spaced, so both
 * directions follow from the x of two whole positions.
 */
import type { ITimeScaleApi, Logical, Time } from "lightweight-charts";

export type BarAxis = {
  /** x of a logical bar position; bar i is centred on toX(i). */
  toX: (logical: number) => number;
  /** Logical bar position at x, with its fraction. */
  toLogical: (x: number) => number;
};

/** The axis at the time scale's current scroll position and zoom, or null while the chart is empty. */
export function barAxis(timeScale: Pick<ITimeScaleApi<Time>, "logicalToCoordinate">): BarAxis | null {
  const origin = timeScale.logicalToCoordinate(0 as Logical);
  const next = timeScale.logicalToCoordinate(1 as Logical);
  if (origin === null || next === null || next === origin) {
    return null;
  }
  const spacing = next - origin;
  return { toX: (logical) => origin + logical * spacing, toLogical: (x) => (x - origin) / spacing };
}
