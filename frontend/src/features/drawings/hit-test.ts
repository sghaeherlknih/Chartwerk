/**
 * Finds what lies under the pointer: an anchor handle of a drawing, or the drawing's body.
 */
import { distanceToRectBorder, distanceToSegment, ellipseRadius, extendLine, fibPrices, insideRect, parallelThrough, pitchforkLines, type Vec } from "./geometry";
import { LABEL_HEIGHT, labelWidth, screenPoints, type Projector } from "./projection";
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
  const handleIndex = drawing.kind === "brush" ? -1 : points.findIndex((anchor) => Math.hypot(p.x - anchor.x, p.y - anchor.y) <= tolerance + 2);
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

const BODY_TESTS: Record<Drawing["kind"], BodyTest> = {
  trendLine: (p, [a, b], _d, _pr, t) => nearSegment(p, [a, b], t),
  arrow: (p, [a, b], _d, _pr, t) => nearSegment(p, [a, b], t),
  ray: (p, [a, b], _d, pr, t) => nearSegment(p, extendLine(a, b, pr.width, pr.height, false, true), t),
  extendedLine: (p, [a, b], _d, pr, t) => nearSegment(p, extendLine(a, b, pr.width, pr.height, true, true), t),
  horizontalLine: (p, [a], _d, _pr, t) => Math.abs(p.y - a.y) <= t,
  horizontalRay: (p, [a], _d, _pr, t) => Math.abs(p.y - a.y) <= t && p.x >= a.x - t,
  verticalLine: (p, [a], _d, _pr, t) => Math.abs(p.x - a.x) <= t,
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
  pitchfork: (p, [handle, upper, lower], _d, pr, t) => {
    const lines = pitchforkLines(handle, upper, lower);
    return [lines.median, lines.upper, lines.lower].some((segment) => nearSegment(p, extendLine(...segment, pr.width, pr.height, false, true), t));
  },
  fibRetracement: (p, [a, b], d, pr, t) => {
    if (p.x < Math.min(a.x, b.x) - t || p.x > Math.max(a.x, b.x) + t) {
      return false;
    }
    return fibPrices(d.points[0].price, d.points[1].price).some(({ price }) => {
      const y = pr.toScreen({ time: d.points[0].time, price })?.y;
      return y !== undefined && Math.abs(p.y - y) <= t;
    });
  },
  rectangle: (p, [a, b], _d, _pr, t) => insideRect(p, a, b, t) || distanceToRectBorder(p, a, b) <= t,
  ellipse: (p, [a, b], _d, _pr, t) => {
    const smallest = Math.max(1, Math.min(Math.abs(b.x - a.x), Math.abs(b.y - a.y)) / 2);
    return ellipseRadius(p, a, b) <= 1 + t / smallest;
  },
  brush: (p, points, _d, _pr, t) => points.some((point, i) => i > 0 && nearSegment(p, [points[i - 1], point], t)),
  text: (p, [a], d) => insideRect(p, { x: a.x, y: a.y - LABEL_HEIGHT / 2 }, { x: a.x + labelWidth(d.text || "…"), y: a.y + LABEL_HEIGHT / 2 }, 2),
  measure: (p, [a, b], _d, _pr, t) => insideRect(p, a, b, t),
  longPosition: (p, [entry, target, stop], _d, _pr, t) => insideRect(p, entry, target, t) || insideRect(p, { x: entry.x, y: entry.y }, { x: target.x, y: stop.y }, t),
  shortPosition: (p, [entry, target, stop], _d, _pr, t) => insideRect(p, entry, target, t) || insideRect(p, { x: entry.x, y: entry.y }, { x: target.x, y: stop.y }, t),
};
