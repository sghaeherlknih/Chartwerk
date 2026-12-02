/**
 * Finds what lies under the pointer: an anchor handle of a drawing, or the drawing's body.
 */
import {
  distanceToPolyline,
  distanceToRectBorder,
  distanceToSegment,
  ellipseRadius,
  extendLine,
  fibExtensionPrices,
  fibFanTargets,
  fibPrices,
  fibTimeZoneXs,
  gannFanTargets,
  insidePolygon,
  insideRect,
  parallelThrough,
  pitchforkLines,
  type Vec,
} from "./geometry";
import { shownFibLevels } from "./fib-levels";
import { LABEL_HEIGHT, labelWidth, screenPoints, type Projector } from "./projection";
import { calloutBox, handlePoints, highlighterWidth, insideBox, MIN_EXTENSION_SPAN, priceLabelBox, profileShape, regressionShape, vwapPath } from "./shapes";
import type { Drawing } from "./types";

export type Hit = { type: "handle"; index: number } | { type: "body" };

/** Pointer tolerance in pixels; touch input uses a larger one. */
export const MOUSE_TOLERANCE = 6;
export const TOUCH_TOLERANCE = 14;

/** What of `drawing` lies at `p`, handles taking precedence; null when nothing does. */
export function hitTest(drawing: Drawing, projector: Projector, p: Vec, tolerance: number): Hit | null {
  const points = screenPoints(drawing, projector);
  if (!points || !drawing.visible) {
    return null;
  }
  const handleIndex = handlePoints(drawing, points, projector).findIndex((anchor) => Math.hypot(p.x - anchor.x, p.y - anchor.y) <= tolerance + 2);
  if (handleIndex !== -1) {
    return { type: "handle", index: handleIndex };
  }
  return BODY_TESTS[drawing.kind](p, points, drawing, projector, tolerance) ? { type: "body" } : null;
}

/** The topmost hit among drawings (later drawings are painted on top). */
export function hitTestAll(drawings: readonly Drawing[], projector: Projector, p: Vec, tolerance: number): { drawing: Drawing; hit: Hit } | null {
  for (let i = drawings.length - 1; i >= 0; i--) {
    const hit = hitTest(drawings[i], projector, p, tolerance);
    if (hit) {
      return { drawing: drawings[i], hit };
    }
  }
  return null;
}

type BodyTest = (p: Vec, points: Vec[], drawing: Drawing, projector: Projector, tolerance: number) => boolean;

const nearSegment = (p: Vec, [a, b]: [Vec, Vec], tolerance: number) => distanceToSegment(p, a, b) <= tolerance;
const nearPath = (p: Vec, points: readonly Vec[], tolerance: number) => distanceToPolyline(p, points) <= tolerance;
const nearRay = (p: Vec, from: Vec, through: Vec, pr: Projector, tolerance: number) => nearSegment(p, extendLine(from, through, pr.width, pr.height, false, true), tolerance);

/** Near one of the horizontal price levels between left and right. */
function nearLevel(p: Vec, prices: readonly number[], left: number, right: number, d: Drawing, pr: Projector, tolerance: number): boolean {
  if (p.x < left - tolerance || p.x > right + tolerance) {
    return false;
  }
  return prices.some((price) => {
    const y = pr.toScreen({ time: d.points[0].time, price })?.y;
    return y !== undefined && Math.abs(p.y - y) <= tolerance;
  });
}

const segment: BodyTest = (p, [a, b], _d, _pr, t) => nearSegment(p, [a, b], t);

/** Values of the levels a Fibonacci drawing shows. */
const levelValues = (d: Drawing) => shownFibLevels(d).map((level) => level.value);
const polyline: BodyTest = (p, points, _d, _pr, t) => nearPath(p, points, t);
const box: BodyTest = (p, [a, b], _d, _pr, t) => insideRect(p, a, b, t);
const positionBody: BodyTest = (p, [entry, target, stop], _d, _pr, t) => insideRect(p, entry, target, t) || insideRect(p, { x: entry.x, y: entry.y }, { x: target.x, y: stop.y }, t);

const BODY_TESTS: Record<Drawing["kind"], BodyTest> = {
  trendLine: segment,
  infoLine: segment,
  trendAngle: segment,
  arrow: segment,
  ray: (p, [a, b], _d, pr, t) => nearRay(p, a, b, pr, t),
  extendedLine: (p, [a, b], _d, pr, t) => nearSegment(p, extendLine(a, b, pr.width, pr.height, true, true), t),
  horizontalLine: (p, [a], _d, _pr, t) => Math.abs(p.y - a.y) <= t,
  horizontalRay: (p, [a], _d, _pr, t) => Math.abs(p.y - a.y) <= t && p.x >= a.x - t,
  verticalLine: (p, [a], _d, _pr, t) => Math.abs(p.x - a.x) <= t,
  crossLine: (p, [a], _d, _pr, t) => Math.abs(p.y - a.y) <= t || Math.abs(p.x - a.x) <= t,
  parallelChannel: (p, [a, b, c], _d, _pr, t) => {
    const [a2, b2] = parallelThrough(a, b, c);
    if (nearSegment(p, [a, b], t) || nearSegment(p, [a2, b2], t)) {
      return true;
    }
    const inRange = p.x >= Math.min(a.x, b.x) && p.x <= Math.max(a.x, b.x);
    const ratio = b.x === a.x ? 0 : (p.x - a.x) / (b.x - a.x);
    const lineY = a.y + ratio * (b.y - a.y);
    const otherY = a2.y + ratio * (b2.y - a2.y);
    return inRange && p.y >= Math.min(lineY, otherY) && p.y <= Math.max(lineY, otherY);
  },
  regressionChannel: (p, [a, b], d, pr, t) => {
    const shape = regressionShape(d, [a, b], pr);
    if (!shape) {
      return nearSegment(p, [a, b], t);
    }
    return (
      nearSegment(p, shape.upper, t) ||
      nearSegment(p, shape.lower, t) ||
      nearSegment(p, shape.center, t) ||
      insidePolygon(p, [shape.upper[0], shape.upper[1], shape.lower[1], shape.lower[0]])
    );
  },
  pitchfork: (p, [handle, upper, lower], _d, pr, t) => {
    const lines = pitchforkLines(handle, upper, lower);
    return [lines.median, lines.upper, lines.lower].some((part) => nearSegment(p, extendLine(...part, pr.width, pr.height, false, true), t));
  },
  // Every Fibonacci tool can also be picked at its dashed connection, which stays when all levels
  // are hidden.
  fibRetracement: (p, [a, b], d, pr, t) =>
    nearSegment(p, [a, b], t) ||
    nearLevel(
      p,
      fibPrices(d.points[0].price, d.points[1].price, levelValues(d)).map((level) => level.price),
      Math.min(a.x, b.x),
      Math.max(a.x, b.x),
      d,
      pr,
      t,
    ),
  fibExtension: (p, [a, b, c], d, pr, t) => {
    if (nearPath(p, [a, b, c], t)) {
      return true;
    }
    const span = Math.max(Math.abs(b.x - a.x), MIN_EXTENSION_SPAN);
    const prices = fibExtensionPrices(d.points[0].price, d.points[1].price, d.points[2].price, levelValues(d)).map((level) => level.price);
    return nearLevel(p, prices, c.x, c.x + span, d, pr, t);
  },
  fibTimeZone: (p, [a, b], d, pr, t) => nearSegment(p, [a, b], t) || fibTimeZoneXs(a.x, b.x, pr.width, levelValues(d)).some(({ x }) => Math.abs(p.x - x) <= t),
  fibFan: (p, [a, b], d, pr, t) =>
    nearSegment(p, [{ x: b.x, y: a.y }, b], t) || fibFanTargets(a, b, levelValues(d)).some(({ point }) => nearRay(p, a, point, pr, t)),
  gannFan: (p, [a, b], _d, pr, t) => gannFanTargets(a, b).some(({ point }) => nearRay(p, a, point, pr, t)),
  gannBox: box,
  xabcd: (p, points, _d, _pr, t) => {
    const [x, a, b, c, end] = points;
    return nearPath(p, points, t) || insidePolygon(p, [x, a, b]) || insidePolygon(p, [b, c, end]);
  },
  abcd: polyline,
  headShoulders: (p, points, _d, _pr, t) => {
    const [start, leftShoulder, neck1, head, neck2, rightShoulder, end] = points;
    return (
      nearPath(p, points, t) ||
      insidePolygon(p, [start, leftShoulder, neck1]) ||
      insidePolygon(p, [neck1, head, neck2]) ||
      insidePolygon(p, [neck2, rightShoulder, end])
    );
  },
  elliottImpulse: polyline,
  elliottCorrection: polyline,
  rectangle: (p, [a, b], _d, _pr, t) => insideRect(p, a, b, t) || distanceToRectBorder(p, a, b) <= t,
  ellipse: (p, [a, b], _d, _pr, t) => {
    const smallest = Math.max(1, Math.min(Math.abs(b.x - a.x), Math.abs(b.y - a.y)) / 2);
    return ellipseRadius(p, a, b) <= 1 + t / smallest;
  },
  circle: (p, [a, b], _d, _pr, t) => Math.hypot(p.x - a.x, p.y - a.y) <= Math.hypot(b.x - a.x, b.y - a.y) + t,
  triangle: (p, [a, b, c], _d, _pr, t) => insidePolygon(p, [a, b, c]) || nearPath(p, [a, b, c, a], t),
  brush: (p, points, _d, _pr, t) => points.length > 1 && nearPath(p, points, t),
  highlighter: (p, points, d, _pr, t) => points.length > 1 && nearPath(p, points, t + highlighterWidth(d.style.width) / 2),
  text: (p, [a], d) => insideRect(p, { x: a.x, y: a.y - LABEL_HEIGHT / 2 }, { x: a.x + labelWidth(d.text || "…"), y: a.y + LABEL_HEIGHT / 2 }, 2),
  callout: (p, [a, b], d, _pr, t) => insideBox(p, calloutBox(a, b, d.text), 2) || nearSegment(p, [a, b], t),
  priceLabel: (p, [a], d, pr, t) => insideBox(p, priceLabelBox(a, pr.formatPrice(d.points[0].price)), 2) || Math.hypot(p.x - a.x, p.y - a.y) <= t,
  measure: box,
  priceRange: box,
  dateRange: box,
  longPosition: positionBody,
  shortPosition: positionBody,
  anchoredVwap: (p, _points, d, pr, t) => {
    const path = vwapPath(d, pr);
    return path !== null && nearPath(p, path, t);
  },
  volumeProfile: (p, points, d, pr, t) => {
    const shape = profileShape(d, points, pr);
    if (!shape) {
      return nearSegment(p, [points[0], points[1]], t);
    }
    return insideRect(p, { x: shape.left, y: shape.top }, { x: shape.right, y: shape.bottom }, t);
  },
};
