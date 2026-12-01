/**
 * Chart drawings as stored by the backend (/api/v1/drawings) and the tools that create them.
 */

/** An anchor: bar time in Unix seconds (fractional between bars, may lie in the future) and price. */
export type DrawingPoint = { time: number; price: number };

export type LineStyleName = "solid" | "dashed" | "dotted";

export type DrawingStyle = { color: string; width: number; lineStyle: LineStyleName };

export const DRAWING_KINDS = [
  "trendLine",
  "ray",
  "extendedLine",
  "arrow",
  "horizontalLine",
  "horizontalRay",
  "verticalLine",
  "parallelChannel",
  "pitchfork",
  "fibRetracement",
  "rectangle",
  "ellipse",
  "brush",
  "text",
  "measure",
  "longPosition",
  "shortPosition",
] as const;

export type DrawingKind = (typeof DRAWING_KINDS)[number];

export type Drawing = {
  id: string;
  symbol: string;
  kind: DrawingKind;
  points: DrawingPoint[];
  style: DrawingStyle;
  text: string;
  locked: boolean;
  visible: boolean;
};

/** How a tool places its anchors. */
export type Placement =
  /** One click places the whole drawing. */
  | "single"
  /** Click-and-drag, or click start and click end. */
  | "pair"
  /** Three clicks. */
  | "triple"
  /** Freehand while the pointer is down. */
  | "freehand";

export const PLACEMENT: Record<DrawingKind, Placement> = {
  trendLine: "pair",
  ray: "pair",
  extendedLine: "pair",
  arrow: "pair",
  horizontalLine: "single",
  horizontalRay: "single",
  verticalLine: "single",
  parallelChannel: "triple",
  pitchfork: "triple",
  fibRetracement: "pair",
  rectangle: "pair",
  ellipse: "pair",
  brush: "freehand",
  text: "single",
  measure: "pair",
  longPosition: "single",
  shortPosition: "single",
};

/** Toolbar groups, in display order. */
export const TOOL_GROUPS: readonly { key: string; kinds: readonly DrawingKind[] }[] = [
  { key: "lines", kinds: ["trendLine", "ray", "extendedLine", "arrow", "horizontalLine", "horizontalRay", "verticalLine"] },
  { key: "channels", kinds: ["parallelChannel", "pitchfork", "fibRetracement"] },
  { key: "shapes", kinds: ["rectangle", "ellipse", "brush", "text"] },
  { key: "measure", kinds: ["measure", "longPosition", "shortPosition"] },
];

export const DEFAULT_STYLE: DrawingStyle = { color: "#f9ad2b", width: 2, lineStyle: "solid" };

/** Upper bound of brush points (matches the backend). */
export const MAX_BRUSH_POINTS = 500;

export const MAX_TEXT_LENGTH = 200;
