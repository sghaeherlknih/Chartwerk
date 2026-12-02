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

/** Prices of Fibonacci retracement levels between `from` (level 1) and `to` (level 0). */
export function fibPrices(from: number, to: number, levels: readonly number[] = FIB_LEVELS): { level: number; price: number }[] {
  return levels.map((level) => ({ level, price: to + (from - to) * level }));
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

/** Distance from p to the polyline through `points`. */
export function distanceToPolyline(p: Vec, points: readonly Vec[]): number {
  if (points.length === 1) {
    return Math.hypot(p.x - points[0].x, p.y - points[0].y);
  }
  let best = Infinity;
  for (let i = 1; i < points.length; i++) {
    best = Math.min(best, distanceToSegment(p, points[i - 1], points[i]));
  }
  return best;
}

/** Whether p lies inside the polygon (even-odd rule). */
export function insidePolygon(p: Vec, polygon: readonly Vec[]): boolean {
  let inside = false;
  for (let i = 0, j = polygon.length - 1; i < polygon.length; j = i++) {
    const a = polygon[i];
    const b = polygon[j];
    if (a.y > p.y !== b.y > p.y && p.x < ((b.x - a.x) * (p.y - a.y)) / (b.y - a.y) + a.x) {
      inside = !inside;
    }
  }
  return inside;
}

/** Angle of a→b in degrees as seen on screen: counter-clockwise from the x axis, −180 to 180. */
export function screenAngle(a: Vec, b: Vec): number {
  return (Math.atan2(a.y - b.y, b.x - a.x) * 180) / Math.PI;
}

export const FIB_EXTENSION_LEVELS = [0, 0.236, 0.382, 0.5, 0.618, 0.786, 1, 1.272, 1.618, 2, 2.618] as const;

/** Trend-based Fibonacci extension: the move a→b projected from c (level 1 = c + (b − a)). */
export function fibExtensionPrices(a: number, b: number, c: number, levels: readonly number[] = FIB_EXTENSION_LEVELS): { level: number; price: number }[] {
  return levels.map((level) => ({ level, price: c + (b - a) * level }));
}

export const FIB_TIME_ZONES = [0, 1, 2, 3, 5, 8, 13, 21, 34, 55, 89, 144, 233] as const;

/**
 * x positions of Fibonacci time zones (ascending): zone 0 at a, zone 1 at b, then the Fibonacci
 * numbers of that distance. Stops at the edge of the area [0, width] in the direction of b.
 */
export function fibTimeZoneXs(a: number, b: number, width: number, zoneNumbers: readonly number[] = FIB_TIME_ZONES): { zone: number; x: number }[] {
  const step = b - a;
  if (step === 0) {
    return zoneNumbers.length > 0 ? [{ zone: zoneNumbers[0], x: a }] : [];
  }
  const zones: { zone: number; x: number }[] = [];
  for (const zone of zoneNumbers) {
    const x = a + zone * step;
    if ((step > 0 && x > width) || (step < 0 && x < 0)) {
      break;
    }
    zones.push({ zone, x });
  }
  return zones;
}

export const FIB_FAN_LEVELS = [0, 0.236, 0.382, 0.5, 0.618, 0.786, 1] as const;

/** Fibonacci speed fan: rays from a through b's time at each level of the a–b height (0 = through b). */
export function fibFanTargets(a: Vec, b: Vec, levels: readonly number[] = FIB_FAN_LEVELS): { level: number; point: Vec }[] {
  return levels.map((level) => ({ level, point: { x: b.x, y: b.y + (a.y - b.y) * level } }));
}

/** Gann angles as price units per time unit relative to the 1×1 line through b. */
export const GANN_ANGLES = [
  { label: "8×1", ratio: 8 },
  { label: "4×1", ratio: 4 },
  { label: "3×1", ratio: 3 },
  { label: "2×1", ratio: 2 },
  { label: "1×1", ratio: 1 },
  { label: "1×2", ratio: 1 / 2 },
  { label: "1×3", ratio: 1 / 3 },
  { label: "1×4", ratio: 1 / 4 },
  { label: "1×8", ratio: 1 / 8 },
] as const;

/** Gann fan: rays from a whose 1×1 line runs through b. */
export function gannFanTargets(a: Vec, b: Vec): { label: string; point: Vec }[] {
  return GANN_ANGLES.map(({ label, ratio }) => ({ label, point: { x: b.x, y: a.y + (b.y - a.y) * ratio } }));
}

/** Subdivisions of a Gann box, in both price and time. */
export const GANN_BOX_LEVELS = [0, 0.25, 0.382, 0.5, 0.618, 0.75, 1] as const;

/** |to − from| as a share of |from − origin|, e.g. how far B retraces the X→A leg; null when that leg is flat. */
export function legRatio(origin: number, from: number, to: number): number | null {
  const leg = Math.abs(from - origin);
  return leg === 0 ? null : Math.abs(to - from) / leg;
}

export type Regression = { slope: number; intercept: number; deviation: number };

/**
 * Least-squares line through `values` at x = 0, 1, … plus the standard deviation of the
 * residuals; null for fewer than two values.
 */
export function linearRegression(values: readonly number[]): Regression | null {
  const n = values.length;
  if (n < 2) {
    return null;
  }
  const meanX = (n - 1) / 2;
  const meanY = values.reduce((sum, value) => sum + value, 0) / n;
  let sxy = 0;
  let sxx = 0;
  values.forEach((value, x) => {
    sxy += (x - meanX) * (value - meanY);
    sxx += (x - meanX) ** 2;
  });
  const slope = sxy / sxx;
  const intercept = meanY - slope * meanX;
  const variance = values.reduce((sum, value, x) => sum + (value - (intercept + slope * x)) ** 2, 0) / n;
  return { slope, intercept, deviation: Math.sqrt(variance) };
}
