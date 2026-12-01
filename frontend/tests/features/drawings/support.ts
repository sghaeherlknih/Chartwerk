/**
 * A simple chart mapping for drawing tests: one pixel per second on x and 400 - price on y.
 */
import type { Projector } from "@/features/drawings/projection";
import { DEFAULT_STYLE, type Drawing, type DrawingKind, type DrawingPoint } from "@/features/drawings/types";

export const projector: Projector = {
  toScreen: (point) => ({ x: point.time, y: 400 - point.price }),
  width: 800,
  height: 400,
  formatPrice: (price) => price.toFixed(2),
  barSeconds: 60,
};

let counter = 0;

/** A drawing whose anchors are given as screen points under `projector`. */
export function drawingAt(kind: DrawingKind, screen: { x: number; y: number }[], overrides: Partial<Drawing> = {}): Drawing {
  const points: DrawingPoint[] = screen.map(({ x, y }) => ({ time: x, price: 400 - y }));
  return {
    id: `00000000-0000-4000-8000-${String(++counter).padStart(12, "0")}`,
    symbol: "BTCUSDT",
    kind,
    points,
    style: { ...DEFAULT_STYLE },
    text: "",
    locked: false,
    visible: true,
    ...overrides,
  };
}
