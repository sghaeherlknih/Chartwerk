/**
 * Plane geometry on screen coordinates (pixels) used for drawing and hit-testing, plus the
 * derived values some tools display (Fibonacci levels, measurements, risk/reward).
 */

export type Vec = { x: number; y: number };

/** Distance from p to the segment a–b. */
export function distanceToSegment(p: Vec, a: Vec, b: Vec): number {
  const dx = b.x - a.x;
  const dy = b.y - a.y;
  const lengthSquared = dx * dx + dy * dy;
  if (lengthSquared === 0) {
    return Math.hypot(p.x - a.x, p.y - a.y);
  }
  const t = Math.max(0, Math.min(1, ((p.x - a.x) * dx + (p.y - a.y) * dy) / lengthSquared));
  return Math.hypot(p.x - (a.x + t * dx), p.y - (a.y + t * dy));
}

/**
 * Extends the line through a and b to the box [0, width] × [0, height].
 * `backward` and `forward` choose whether it runs past a and past b.
 */
export function extendLine(a: Vec, b: Vec, width: number, height: number, backward: boolean, forward: boolean): [Vec, Vec] {
  const dx = b.x - a.x;
  const dy = b.y - a.y;
  if (dx === 0 && dy === 0) {
    return [a, b];
  }
  // Parameter t along a + t·(b − a) where the line leaves the box on each side.
  const limits: number[] = [];
  if (dx !== 0) limits.push(-a.x / dx, (width - a.x) / dx);
  if (dy !== 0) limits.push(-a.y / dy, (height - a.y) / dy);
  const sorted = limits.sort((m, n) => m - n);
  const enter = dx !== 0 && dy !== 0 ? sorted[1] : sorted[0];
  const exit = dx !== 0 && dy !== 0 ? sorted[2] : sorted[1];
  const start = backward ? Math.min(enter, 0) : 0;
  const end = forward ? Math.max(exit, 1) : 1;
  return [
    { x: a.x + start * dx, y: a.y + start * dy },
    { x: a.x + end * dx, y: a.y + end * dy },
  ];
}

/** Whether p lies inside the axis-aligned rectangle spanned by a and b (with tolerance). */
export function insideRect(p: Vec, a: Vec, b: Vec, tolerance = 0): boolean {
  return (
    p.x >= Math.min(a.x, b.x) - tolerance &&
    p.x <= Math.max(a.x, b.x) + tolerance &&
    p.y >= Math.min(a.y, b.y) - tolerance &&
    p.y <= Math.max(a.y, b.y) + tolerance
  );
}

/** Distance from p to the border of the rectangle spanned by a and b. */
export function distanceToRectBorder(p: Vec, a: Vec, b: Vec): number {
  const corners = [a, { x: b.x, y: a.y }, b, { x: a.x, y: b.y }];
  return Math.min(...corners.map((corner, i) => distanceToSegment(p, corner, corners[(i + 1) % 4])));
}

/**
 * Normalised distance from the ellipse inscribed in the rectangle a–b: 1 on the outline, below 1
 * inside. Returns Infinity for a degenerate ellipse.
 */
export function ellipseRadius(p: Vec, a: Vec, b: Vec): number {
  const rx = Math.abs(b.x - a.x) / 2;
  const ry = Math.abs(b.y - a.y) / 2;
  if (rx === 0 || ry === 0) {
    return Infinity;
  }
  const cx = (a.x + b.x) / 2;
  const cy = (a.y + b.y) / 2;
  return Math.sqrt(((p.x - cx) / rx) ** 2 + ((p.y - cy) / ry) ** 2);
}

export const FIB_LEVELS = [0, 0.236, 0.382, 0.5, 0.618, 0.786, 1] as const;

/** Prices of the Fibonacci retracement levels between `from` (level 1) and `to` (level 0). */
export function fibPrices(from: number, to: number): { level: number; price: number }[] {
  return FIB_LEVELS.map((level) => ({ level, price: to + (from - to) * level }));
}

/** The line through c parallel to a–b, as a second segment spanning the same time range. */
export function parallelThrough(a: Vec, b: Vec, c: Vec): [Vec, Vec] {
  const slope = b.x === a.x ? 0 : (b.y - a.y) / (b.x - a.x);
  const offset = c.y - (a.y + slope * (c.x - a.x));
  return [
    { x: a.x, y: a.y + offset },
    { x: b.x, y: b.y + offset },
  ];
}

/** Andrews' pitchfork: median line from the handle through the midpoint of the two pivots. */
export function pitchforkLines(handle: Vec, upper: Vec, lower: Vec): { median: [Vec, Vec]; upper: [Vec, Vec]; lower: [Vec, Vec] } {
  const mid = { x: (upper.x + lower.x) / 2, y: (upper.y + lower.y) / 2 };
  const dx = mid.x - handle.x;
  const dy = mid.y - handle.y;
  return {
    median: [handle, mid],
    upper: [upper, { x: upper.x + dx, y: upper.y + dy }],
    lower: [lower, { x: lower.x + dx, y: lower.y + dy }],
  };
}

export type Measurement = { priceChange: number; percent: number; bars: number; seconds: number };

/** Difference between two anchors in price, percent, bars and time. */
export function measure(from: { time: number; price: number }, to: { time: number; price: number }, barSeconds: number): Measurement {
  const seconds = to.time - from.time;
  return {
    priceChange: to.price - from.price,
    percent: from.price === 0 ? 0 : ((to.price - from.price) / from.price) * 100,
    bars: barSeconds > 0 ? Math.round(seconds / barSeconds) : 0,
    seconds,
  };
}

/** Reward-to-risk ratio of a position; 0 when the stop equals the entry. */
export function rewardRisk(entry: number, target: number, stop: number): number {
  const risk = Math.abs(entry - stop);
  return risk === 0 ? 0 : Math.abs(target - entry) / risk;
}

/** Drops brush points closer than `minDistance` to the previous kept point. */
export function thinPath(points: readonly Vec[], minDistance: number): Vec[] {
  const kept: Vec[] = [];
  for (const point of points) {
    const last = kept.at(-1);
    if (!last || Math.hypot(point.x - last.x, point.y - last.y) >= minDistance) {
      kept.push(point);
    }
  }
  return kept;
}
