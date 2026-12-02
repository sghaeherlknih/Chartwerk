/**
 * What drawing and hit-testing need to know about the chart: how to put an anchor on screen, how
 * large the drawing area is, and the bars (for the tools computed from them).
 */
import type { Candle } from "@/features/chart/types";
import type { Vec } from "./geometry";
import type { Drawing, DrawingPoint } from "./types";

export type Projector = {
  /** Screen position of an anchor, or null when the chart cannot place it yet. */
  toScreen: (point: DrawingPoint) => Vec | null;
  width: number;
  height: number;
  /** Formats a price with the symbol's precision. */
  formatPrice: (price: number) => string;
  /** Nominal length of one bar in seconds (for measurements). */
  barSeconds: number;
  /** The chart's bars, oldest first (regression channel, anchored VWAP, volume profile). */
  candles: readonly Candle[];
};

/** Screen positions of all anchors; null if any anchor cannot be placed. */
export function screenPoints(drawing: Drawing, projector: Projector): Vec[] | null {
  const points: Vec[] = [];
  for (const anchor of drawing.points) {
    const point = projector.toScreen(anchor);
    if (!point) {
      return null;
    }
    points.push(point);
  }
  return points;
}

/** Approximate width of monospace label text at the label font size. */
export function labelWidth(text: string): number {
  return text.length * LABEL_CHAR_WIDTH + 2 * LABEL_PADDING;
}

export const LABEL_FONT = "11px 'JetBrains Mono Variable', ui-monospace, monospace";
export const LABEL_CHAR_WIDTH = 6.8;
export const LABEL_PADDING = 4;
export const LABEL_HEIGHT = 16;
