/**
 * Screen shapes that painting and hit-testing share: the tools computed from the bars rather than
 * from their anchors alone (regression channel, anchored VWAP, fixed-range volume profile), the
 * boxes of callouts and price labels, and where each drawing shows its draggable handles.
 */
import type { Candle } from "@/features/chart/types";
import { computeVolumeProfile } from "@/features/indicators/volume-profile";
import { linearRegression, type Vec } from "./geometry";
import { LABEL_HEIGHT, labelWidth, type Projector } from "./projection";
import { PLACEMENT, type Drawing } from "./types";

/** Half-width of a regression channel in standard deviations of the closes around the line. */
export const REGRESSION_DEVIATIONS = 2;
export const PROFILE_ROWS = 24;
export const PROFILE_VALUE_AREA = 70;
/** Longest bar of a fixed-range volume profile as a share of the range's width. */
export const PROFILE_WIDTH_SHARE = 0.4;
/** Shortest level lines of a Fibonacci extension. */
export const MIN_EXTENSION_SPAN = 40;
/** Where a price label's box sits relative to its anchor. */
const PRICE_LABEL_OFFSET: Vec = { x: 8, y: -14 };

/** Stroke width of the highlighter for a drawing's line width. */
export function highlighterWidth(width: number): number {
  return 6 + width * 4;
}

/** Index of the bar whose time is closest to `time`; -1 without bars. */
export function nearestBar(candles: readonly Candle[], time: number): number {
  const lastIndex = candles.length - 1;
  if (lastIndex < 0) {
    return -1;
  }
  if (time <= candles[0].time) {
    return 0;
  }
  if (time >= candles[lastIndex].time) {
    return lastIndex;
  }
  let low = 0;
  let high = lastIndex;
  while (high - low > 1) {
    const middle = Math.floor((low + high) / 2);
    if (candles[middle].time <= time) {
      low = middle;
    } else {
      high = middle;
    }
  }
  return time - candles[low].time <= candles[high].time - time ? low : high;
}

/** First and last bar between the times of a drawing's first two anchors. */
function barSpan(drawing: Drawing, candles: readonly Candle[]): [number, number] {
  const from = nearestBar(candles, drawing.points[0].time);
  const to = nearestBar(candles, drawing.points[1].time);
  return from <= to ? [from, to] : [to, from];
}

export type RegressionShape = { center: [Vec, Vec]; upper: [Vec, Vec]; lower: [Vec, Vec] };

/**
 * Linear regression of the closes between the two anchors with a band of ±2 standard deviations,
 * reaching from the first anchor's x to the second's (so `center[i]` belongs to anchor i). Null
 * when the anchors span fewer than two bars.
 */
export function regressionShape(drawing: Drawing, points: readonly Vec[], projector: Projector): RegressionShape | null {
  const { candles } = projector;
  const [first, last] = barSpan(drawing, candles);
  if (first < 0 || last - first < 1) {
    return null;
  }
  const fit = linearRegression(candles.slice(first, last + 1).map((candle) => candle.close));
  if (!fit) {
    return null;
  }
  const startPrice = fit.intercept;
  const endPrice = fit.intercept + fit.slope * (last - first);
  const offset = REGRESSION_DEVIATIONS * fit.deviation;
  const line = (shift: number): [Vec, Vec] | null => {
    const start = projector.toScreen({ time: candles[first].time, price: startPrice + shift });
    const end = projector.toScreen({ time: candles[last].time, price: endPrice + shift });
    if (!start || !end || start.x === end.x) {
      return null;
    }
    const at = (x: number): Vec => ({ x, y: start.y + ((x - start.x) * (end.y - start.y)) / (end.x - start.x) });
    return [at(points[0].x), at(points[1].x)];
  };
  const center = line(0);
  const upper = line(offset);
  const lower = line(-offset);
  return center && upper && lower ? { center, upper, lower } : null;
}

/** Volume-weighted average of the typical price (H+L+C)/3 from bar `start` to the last bar. */
export function anchoredVwapValues(candles: readonly Candle[], start: number): number[] {
  const values: number[] = [];
  let volume = 0;
  let weighted = 0;
  for (let i = Math.max(0, start); i < candles.length; i++) {
    const candle = candles[i];
    const typical = (candle.high + candle.low + candle.close) / 3;
    volume += candle.volume;
    weighted += typical * candle.volume;
    values.push(volume > 0 ? weighted / volume : typical);
  }
  return values;
}

/** Anchored VWAP from the bar nearest to the anchor on, as a screen path; null without bars. */
export function vwapPath(drawing: Drawing, projector: Projector): Vec[] | null {
  const { candles } = projector;
  const start = nearestBar(candles, drawing.points[0].time);
  if (start < 0) {
    return null;
  }
  const path: Vec[] = [];
  anchoredVwapValues(candles, start).forEach((price, i) => {
    const point = projector.toScreen({ time: candles[start + i].time, price });
    if (point) path.push(point);
  });
  return path.length > 0 ? path : null;
}

export type ProfileRowShape = { top: number; bottom: number; up: number; down: number; inValueArea: boolean };

export type ProfileShape = {
  left: number;
  right: number;
  top: number;
  bottom: number;
  rows: ProfileRowShape[];
  /** y of the point of control (row with the most volume). */
  poc: number;
  maxVolume: number;
};

/** Volume profile of the bars between the two anchors, spanning their x range; null without volume. */
export function profileShape(drawing: Drawing, points: readonly Vec[], projector: Projector): ProfileShape | null {
  const { candles } = projector;
  const [first, last] = barSpan(drawing, candles);
  if (first < 0) {
    return null;
  }
  const profile = computeVolumeProfile(candles, first, last, PROFILE_ROWS, PROFILE_VALUE_AREA);
  if (!profile) {
    return null;
  }
  // The first anchor is on screen (its points projected), so its time always places a price.
  const time = drawing.points[0].time;
  const y = (price: number) => projector.toScreen({ time, price })?.y ?? Number.NaN;
  const rows = profile.rows.map((row, i) => ({
    top: y(row.high),
    bottom: y(row.low),
    up: row.up,
    down: row.down,
    inValueArea: i >= profile.valueAreaLow && i <= profile.valueAreaHigh,
  }));
  if (rows.some((row) => Number.isNaN(row.top) || Number.isNaN(row.bottom))) {
    return null;
  }
  const poc = profile.rows[profile.poc];
  return {
    left: Math.min(points[0].x, points[1].x),
    right: Math.max(points[0].x, points[1].x),
    top: Math.min(...rows.map((row) => row.top)),
    bottom: Math.max(...rows.map((row) => row.bottom)),
    rows,
    poc: y((poc.low + poc.high) / 2),
    maxVolume: profile.maxVolume,
  };
}

export type Box = { left: number; top: number; width: number; height: number };

/** The text box of a callout at b, on the side away from the point a it refers to. */
export function calloutBox(a: Vec, b: Vec, text: string): Box {
  const width = labelWidth(text || "…");
  return { left: b.x >= a.x ? b.x : b.x - width, top: b.y - LABEL_HEIGHT / 2, width, height: LABEL_HEIGHT };
}

/** The box of a price label, up and to the right of its anchor. */
export function priceLabelBox(a: Vec, text: string): Box {
  return { left: a.x + PRICE_LABEL_OFFSET.x, top: a.y + PRICE_LABEL_OFFSET.y - LABEL_HEIGHT / 2, width: labelWidth(text), height: LABEL_HEIGHT };
}

export function insideBox(p: Vec, box: Box, tolerance = 0): boolean {
  return p.x >= box.left - tolerance && p.x <= box.left + box.width + tolerance && p.y >= box.top - tolerance && p.y <= box.top + box.height + tolerance;
}

/**
 * Where the drawing's draggable handles are, one per anchor (index i drags anchor i). Freehand
 * strokes have none. Computed tools show theirs on the computed line, since the anchor's price
 * plays no part there.
 */
export function handlePoints(drawing: Drawing, points: Vec[], projector: Projector): Vec[] {
  if (PLACEMENT[drawing.kind] === "freehand") {
    return [];
  }
  switch (drawing.kind) {
    case "regressionChannel":
      return regressionShape(drawing, points, projector)?.center ?? points;
    case "anchoredVwap": {
      const path = vwapPath(drawing, projector);
      return path ? [path[0]] : points;
    }
    case "volumeProfile": {
      const shape = profileShape(drawing, points, projector);
      return shape ? points.map((point) => ({ x: point.x, y: (shape.top + shape.bottom) / 2 })) : points;
    }
    default:
      return points;
  }
}
