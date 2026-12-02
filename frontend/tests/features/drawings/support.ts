/**
 * A simple chart mapping for drawing tests: one pixel per second on x and 400 - price on y, with
 * a bar every 60 seconds (x = 0, 60, …, 780) whose close rises by 5 per bar.
 */
import type { Candle } from "@/features/chart/types";
import type { Projector } from "@/features/drawings/projection";
import { DEFAULT_STYLE, type Drawing, type DrawingKind, type DrawingPoint } from "@/features/drawings/types";

export const CANDLES: Candle[] = Array.from({ length: 14 }, (_, i) => {
  const close = 150 + i * 5;
  return { time: i * 60, open: close - 3, high: close + 10, low: close - 10, close, volume: 10 + i };
});

export const projector: Projector = {
  toScreen: (point) => ({ x: point.time, y: 400 - point.price }),
  width: 800,
  height: 400,
  formatPrice: (price) => price.toFixed(2),
  barSeconds: 60,
  candles: CANDLES,
};

/** Seven zigzag screen points; a drawing of n anchors takes the first n. */
export const ZIGZAG = [
  { x: 100, y: 300 },
  { x: 160, y: 200 },
  { x: 220, y: 260 },
  { x: 280, y: 150 },
  { x: 340, y: 240 },
  { x: 400, y: 120 },
  { x: 460, y: 220 },
];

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
