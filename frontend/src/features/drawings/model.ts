/**
 * Creating and changing drawings, and checking drawings loaded from the backend.
 */
import { sanitizeFibLevels } from "./fib-levels";
import { ANCHOR_COUNT, DEFAULT_STYLE, DRAWING_KINDS, MAX_BRUSH_POINTS, MAX_TEXT_LENGTH, PLACEMENT, type Drawing, type DrawingKind, type DrawingPoint, type DrawingStyle } from "./types";

/** Default size of a new long/short position: width in bars and target/stop distance in percent. */
const POSITION_BARS = 20;
const POSITION_TARGET_PERCENT = 2;
const POSITION_STOP_PERCENT = 1;

/** A new drawing anchored at `point`; tools placed with several clicks start with all anchors there. */
export function createDrawing(kind: DrawingKind, id: string, symbol: string, point: DrawingPoint, barSeconds: number, style: DrawingStyle = DEFAULT_STYLE): Drawing {
  return { id, symbol, kind, points: initialPoints(kind, point, barSeconds), style: { ...style }, text: "", locked: false, visible: true };
}

function initialPoints(kind: DrawingKind, point: DrawingPoint, barSeconds: number): DrawingPoint[] {
  if (kind === "longPosition" || kind === "shortPosition") {
    const direction = kind === "longPosition" ? 1 : -1;
    const end = point.time + POSITION_BARS * barSeconds;
    return [
      point,
      { time: end, price: point.price * (1 + (direction * POSITION_TARGET_PERCENT) / 100) },
      { time: end, price: point.price * (1 - (direction * POSITION_STOP_PERCENT) / 100) },
    ];
  }
  if (PLACEMENT[kind] === "freehand") {
    return [point];
  }
  return Array.from({ length: ANCHOR_COUNT[kind] }, () => ({ ...point }));
}

/** Moves every anchor by a time and price difference. */
export function moveDrawing(drawing: Drawing, deltaTime: number, deltaPrice: number): Drawing {
  return { ...drawing, points: drawing.points.map((p) => ({ time: p.time + deltaTime, price: p.price + deltaPrice })) };
}

/**
 * Sets one anchor. For positions, target and stop share the end time, so moving one also moves
 * the other horizontally.
 */
export function setAnchor(drawing: Drawing, index: number, point: DrawingPoint): Drawing {
  const points = drawing.points.map((p, i) => (i === index ? point : p));
  if ((drawing.kind === "longPosition" || drawing.kind === "shortPosition") && index > 0) {
    const other = index === 1 ? 2 : 1;
    points[other] = { ...points[other], time: point.time };
  }
  return { ...drawing, points };
}

/** Appends a freehand point, respecting the backend's limit. */
export function appendBrushPoint(drawing: Drawing, point: DrawingPoint): Drawing {
  if (drawing.points.length >= MAX_BRUSH_POINTS) {
    return drawing;
  }
  return { ...drawing, points: [...drawing.points, point] };
}

const COLOR_PATTERN = /^#[0-9a-fA-F]{6}$/;
const ID_PATTERN = /^[0-9a-f-]{36}$/;
/** Allowed number of anchors: fixed per kind, 2 up to the limit for freehand strokes. */
function pointRange(kind: DrawingKind): [number, number] {
  return PLACEMENT[kind] === "freehand" ? [2, MAX_BRUSH_POINTS] : [ANCHOR_COUNT[kind], ANCHOR_COUNT[kind]];
}

/** Accepts a drawing from the backend only if it has the expected shape; otherwise null. */
export function sanitizeDrawing(raw: unknown): Drawing | null {
  if (typeof raw !== "object" || raw === null) {
    return null;
  }
  const d = raw as Partial<Drawing>;
  if (typeof d.id !== "string" || !ID_PATTERN.test(d.id) || typeof d.symbol !== "string") {
    return null;
  }
  if (!(DRAWING_KINDS as readonly unknown[]).includes(d.kind) || !Array.isArray(d.points)) {
    return null;
  }
  const kind = d.kind as DrawingKind;
  const [min, max] = pointRange(kind);
  const points = d.points.filter((p): p is DrawingPoint => Number.isFinite(p?.time) && Number.isFinite(p?.price));
  if (points.length !== d.points.length || points.length < min || points.length > max) {
    return null;
  }
  const style = d.style ?? DEFAULT_STYLE;
  const levels = sanitizeFibLevels(kind, d.levels);
  return {
    id: d.id,
    symbol: d.symbol,
    kind,
    points: points.map((p) => ({ time: p.time, price: p.price })),
    style: {
      color: COLOR_PATTERN.test(style.color) ? style.color : DEFAULT_STYLE.color,
      width: Number.isInteger(style.width) && style.width >= 1 && style.width <= 4 ? style.width : DEFAULT_STYLE.width,
      lineStyle: ["solid", "dashed", "dotted"].includes(style.lineStyle) ? style.lineStyle : DEFAULT_STYLE.lineStyle,
    },
    text: typeof d.text === "string" ? d.text.slice(0, MAX_TEXT_LENGTH) : "",
    locked: d.locked === true,
    visible: d.visible !== false,
    ...(levels ? { levels } : {}),
  };
}
