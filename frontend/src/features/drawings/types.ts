/**
 * Chart drawings as stored by the backend (/api/v1/drawings) and the tools that create them.
 */

/** An anchor: bar time in Unix seconds (fractional between bars, may lie in the future) and price. */
export type DrawingPoint = { time: number; price: number };

export type LineStyleName = "solid" | "dashed" | "dotted";

export type DrawingStyle = { color: string; width: number; lineStyle: LineStyleName };

/**
 * One level of a Fibonacci tool: a share of the drawn move (a multiple of the first distance for
 * time zones), shown or hidden, with an optional colour of its own (else the drawing's colour).
 */
export type FibLevel = { value: number; visible: boolean; color?: string };

export const DRAWING_KINDS = [
  "trendLine",
  "ray",
  "extendedLine",
  "infoLine",
  "trendAngle",
  "arrow",
  "horizontalLine",
  "horizontalRay",
  "verticalLine",
  "crossLine",
  "parallelChannel",
  "regressionChannel",
  "pitchfork",
  "fibRetracement",
  "fibExtension",
  "fibTimeZone",
  "fibFan",
  "gannFan",
  "gannBox",
  "xabcd",
  "abcd",
  "headShoulders",
  "elliottImpulse",
  "elliottCorrection",
  "rectangle",
  "ellipse",
  "circle",
  "triangle",
  "brush",
  "highlighter",
  "text",
  "callout",
  "priceLabel",
  "measure",
  "priceRange",
  "dateRange",
  "longPosition",
  "shortPosition",
  "anchoredVwap",
  "volumeProfile",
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
  /** Levels of a Fibonacci tool; absent: the tool's default levels (fib-levels.ts). */
  levels?: FibLevel[];
};

/** Anchors of each kind; freehand kinds take 2 to MAX_BRUSH_POINTS. */
export const ANCHOR_COUNT: Record<DrawingKind, number> = {
  trendLine: 2,
  ray: 2,
  extendedLine: 2,
  infoLine: 2,
  trendAngle: 2,
  arrow: 2,
  horizontalLine: 1,
  horizontalRay: 1,
  verticalLine: 1,
  crossLine: 1,
  parallelChannel: 3,
  regressionChannel: 2,
  pitchfork: 3,
  fibRetracement: 2,
  fibExtension: 3,
  fibTimeZone: 2,
  fibFan: 2,
  gannFan: 2,
  gannBox: 2,
  xabcd: 5,
  abcd: 4,
  headShoulders: 7,
  elliottImpulse: 6,
  elliottCorrection: 4,
  rectangle: 2,
  ellipse: 2,
  circle: 2,
  triangle: 3,
  brush: 2,
  highlighter: 2,
  text: 1,
  callout: 2,
  priceLabel: 1,
  measure: 2,
  priceRange: 2,
  dateRange: 2,
  longPosition: 3,
  shortPosition: 3,
  anchoredVwap: 1,
  volumeProfile: 2,
};

/** How a tool places its anchors. */
export type Placement =
  /** One click places the whole drawing (positions get their target and stop automatically). */
  | "single"
  /** Click-and-drag, or click start and click end. */
  | "pair"
  /** One click per anchor. */
  | "clicks"
  /** Freehand while the pointer is down. */
  | "freehand";

const FREEHAND: readonly DrawingKind[] = ["brush", "highlighter"];
const ONE_CLICK: readonly DrawingKind[] = ["longPosition", "shortPosition"];

export const PLACEMENT: Record<DrawingKind, Placement> = Object.fromEntries(
  DRAWING_KINDS.map((kind) => {
    if (FREEHAND.includes(kind)) return [kind, "freehand"];
    if (ONE_CLICK.includes(kind) || ANCHOR_COUNT[kind] === 1) return [kind, "single"];
    return [kind, ANCHOR_COUNT[kind] === 2 ? "pair" : "clicks"];
  }),
) as Record<DrawingKind, Placement>;

/** Kinds whose text is entered right after placing them (the text is what they show). */
export const TEXT_KINDS: readonly DrawingKind[] = ["text", "callout"];

/** Kinds that mark a single price level; the properties bar offers an alert at that price. */
export const PRICE_LEVEL_KINDS: readonly DrawingKind[] = ["horizontalLine", "horizontalRay", "crossLine", "priceLabel"];

/** Toolbar groups, in display order; each opens as a menu in the tool column. */
export const TOOL_GROUPS: readonly { key: string; kinds: readonly DrawingKind[] }[] = [
  { key: "lines", kinds: ["trendLine", "ray", "extendedLine", "infoLine", "trendAngle", "arrow", "horizontalLine", "horizontalRay", "verticalLine", "crossLine"] },
  { key: "channels", kinds: ["parallelChannel", "regressionChannel", "pitchfork"] },
  { key: "fibonacci", kinds: ["fibRetracement", "fibExtension", "fibTimeZone", "fibFan", "gannFan", "gannBox"] },
  { key: "patterns", kinds: ["xabcd", "abcd", "headShoulders", "elliottImpulse", "elliottCorrection"] },
  { key: "shapes", kinds: ["rectangle", "ellipse", "circle", "triangle", "brush", "highlighter"] },
  { key: "annotations", kinds: ["text", "callout", "priceLabel"] },
  { key: "measure", kinds: ["measure", "priceRange", "dateRange", "longPosition", "shortPosition"] },
  { key: "volume", kinds: ["anchoredVwap", "volumeProfile"] },
];

export const DEFAULT_STYLE: DrawingStyle = { color: "#f9ad2b", width: 2, lineStyle: "solid" };

/** Upper bound of brush points (matches the backend). */
export const MAX_BRUSH_POINTS = 500;

export const MAX_TEXT_LENGTH = 200;
