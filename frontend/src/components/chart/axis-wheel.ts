/**
 * Mouse wheel over a price axis: lightweight-charts zooms the time scale wherever the wheel turns,
 * so over the price axis the whole picture moved sideways. Here the wheel over a pane's right price
 * axis stretches or squeezes only that axis (around the middle of its visible range, like dragging
 * the axis). Over the plot and the time axis the library keeps zooming the time scale.
 */
import { PriceScaleMode, type IChartApi, type IPriceScaleApi, type IRange } from "lightweight-charts";

/** Scale change per pixel of wheel travel: one notch (100 px) widens or narrows the range by about 16 %. */
const ZOOM_PER_PIXEL = 0.0015;
/** Largest wheel travel used for one event, so a fast trackpad flick does not jump. */
const MAX_PIXELS = 300;
const LINE_PIXELS = 16;
/** Smallest visible range relative to its middle; deeper zoom shows no further detail. */
const MIN_RELATIVE_SPAN = 1e-9;

/** How lightweight-charts maps prices onto a logarithmic scale (see its toLog / logFormulaForPriceRange). */
export type LogFormula = { logicalOffset: number; coordOffset: number };

/**
 * Every formula the library can pick: the default, and one per decimal digit when the visible price
 * range is narrower than 1 (cheap coins).
 */
export const LOG_FORMULAS: readonly LogFormula[] = [
  { logicalOffset: 4, coordOffset: 0.0001 },
  ...Array.from({ length: 14 }, (_, digit) => ({ logicalOffset: 5 + digit, coordOffset: 10 ** -(5 + digit) })),
];

export function toLog(price: number, formula: LogFormula): number {
  const magnitude = Math.abs(price);
  if (magnitude < 1e-15) {
    return 0;
  }
  const value = Math.log10(magnitude + formula.coordOffset) + formula.logicalOffset;
  return price < 0 ? -value : value;
}

export function fromLog(value: number, formula: LogFormula): number {
  const magnitude = Math.abs(value);
  if (magnitude < 1e-15) {
    return 0;
  }
  const price = 10 ** (magnitude - formula.logicalOffset) - formula.coordOffset;
  return value < 0 ? -price : price;
}

/** Scales a range around its middle; a factor above 1 widens it (zoom out), below 1 narrows it. */
export function scaleRange(range: IRange<number>, factor: number): IRange<number> {
  const middle = (range.from + range.to) / 2;
  const minHalf = Math.max(Math.abs(middle) * MIN_RELATIVE_SPAN, Number.MIN_VALUE);
  const half = Math.max(((range.to - range.from) / 2) * factor, minHalf);
  return { from: middle - half, to: middle + half };
}

/** Wheel travel in pixels, whatever unit the browser reports, capped per event. */
export function wheelPixels(event: Pick<WheelEvent, "deltaY" | "deltaMode">, pageHeight: number): number {
  const unit = event.deltaMode === 1 ? LINE_PIXELS : event.deltaMode === 2 ? pageHeight : 1;
  return Math.max(-MAX_PIXELS, Math.min(MAX_PIXELS, event.deltaY * unit));
}

/** Wheel down (positive travel) zooms out, wheel up stretches the candles. */
export function zoomFactor(pixels: number): number {
  return Math.exp(pixels * ZOOM_PER_PIXEL);
}

/**
 * Zooms one price scale and switches its auto scaling off. Returns whether the range changed.
 */
export function zoomPriceScale(scale: IPriceScaleApi, factor: number): boolean {
  if (!Number.isFinite(factor) || factor <= 0) {
    return false;
  }
  return transformPriceScale(scale, (range) => scaleRange(range, factor));
}

/**
 * Sets a price scale to `transform` of a visible range (by default the current one; a gesture
 * passes the range it started from) and switches its auto scaling off. The transform works on the
 * scale's own units: prices, percentages, or log values, so a shift by a share of the span moves
 * every mode by the same distance on screen. Returns whether the range changed.
 *
 * In normal and percentage mode the visible range is read and written in the same units. In log
 * mode lightweight-charts 5.3 reports prices but expects its internal log values when setting, and
 * the log formula depends on the data. Each candidate formula is tried and checked by reading the
 * range back; a wrong one is off by a factor of ten or more, so the check is unambiguous.
 */
export function transformPriceScale(
  scale: IPriceScaleApi,
  transform: (range: IRange<number>) => IRange<number>,
  visible: IRange<number> | null = scale.getVisibleRange(),
): boolean {
  if (!visible || !(visible.to > visible.from)) {
    return false;
  }
  if (scale.options().mode !== PriceScaleMode.Logarithmic) {
    scale.setVisibleRange(transform(visible));
    return true;
  }
  for (const formula of LOG_FORMULAS) {
    const internal = transform({ from: toLog(visible.from, formula), to: toLog(visible.to, formula) });
    const expected = { from: fromLog(internal.from, formula), to: fromLog(internal.to, formula) };
    scale.setVisibleRange(internal);
    const actual = scale.getVisibleRange();
    const tolerance = Math.abs(expected.to - expected.from) * 0.05;
    if (actual && Math.abs(actual.from - expected.from) <= tolerance && Math.abs(actual.to - expected.to) <= tolerance) {
      return true;
    }
  }
  // No formula fitted (should not happen): fall back to a fitted view instead of a broken one.
  scale.setAutoScale(true);
  return false;
}

/** The right price scale of the pane whose price axis is under the point, or null. */
export function priceAxisAt(chart: IChartApi, clientX: number, clientY: number): { scale: IPriceScaleApi; paneIndex: number; height: number } | null {
  const axisWidth = chart.priceScale("right").width();
  if (axisWidth <= 0) {
    return null;
  }
  for (const pane of chart.panes()) {
    const rect = pane.getHTMLElement()?.getBoundingClientRect();
    if (!rect || clientY < rect.top || clientY >= rect.bottom) {
      continue;
    }
    if (clientX >= rect.right - axisWidth && clientX <= rect.right) {
      return { scale: pane.priceScale("right"), paneIndex: pane.paneIndex(), height: rect.height };
    }
    return null;
  }
  return null;
}

function wheelScalingEnabled(chart: IChartApi): boolean {
  const option = chart.options().handleScale as boolean | { mouseWheel: boolean };
  return typeof option === "boolean" ? option : option.mouseWheel;
}

/**
 * Takes over the wheel above the price axes of `chart`. `onZoom` gets the index of the pane whose
 * axis changed. Returns the function that removes the listener.
 */
export function attachAxisWheel(chart: IChartApi, container: HTMLElement, onZoom: (paneIndex: number) => void): () => void {
  const handle = (event: WheelEvent) => {
    const axis = priceAxisAt(chart, event.clientX, event.clientY);
    if (!axis) {
      return;
    }
    // Keep the event from the library (time zoom) and from the page (scrolling).
    event.preventDefault();
    event.stopPropagation();
    if (!wheelScalingEnabled(chart)) {
      return;
    }
    const pixels = wheelPixels(event, axis.height);
    if (pixels !== 0 && zoomPriceScale(axis.scale, zoomFactor(pixels))) {
      onZoom(axis.paneIndex);
    }
  };
  container.addEventListener("wheel", handle, { capture: true, passive: false });
  return () => container.removeEventListener("wheel", handle, { capture: true });
}
