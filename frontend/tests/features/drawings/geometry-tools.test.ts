import { describe, expect, it } from "vitest";
import {
  distanceToPolyline,
  fibExtensionPrices,
  fibFanTargets,
  fibTimeZoneXs,
  gannFanTargets,
  insidePolygon,
  legRatio,
  linearRegression,
  screenAngle,
} from "@/features/drawings/geometry";

describe("polylines and polygons", () => {
  const path = [
    { x: 0, y: 0 },
    { x: 10, y: 0 },
    { x: 10, y: 10 },
  ];

  it("measures to the closest segment of a polyline", () => {
    expect(distanceToPolyline({ x: 5, y: 2 }, path)).toBe(2);
    expect(distanceToPolyline({ x: 13, y: 5 }, path)).toBe(3);
    expect(distanceToPolyline({ x: 3, y: 4 }, [{ x: 0, y: 0 }])).toBe(5);
  });

  it("tells inside from outside of a triangle", () => {
    const triangle = [
      { x: 0, y: 0 },
      { x: 10, y: 0 },
      { x: 0, y: 10 },
    ];
    expect(insidePolygon({ x: 2, y: 2 }, triangle)).toBe(true);
    expect(insidePolygon({ x: 8, y: 8 }, triangle)).toBe(false);
  });
});

describe("screenAngle", () => {
  it("counts counter-clockwise on screen, where y points down", () => {
    expect(screenAngle({ x: 0, y: 0 }, { x: 10, y: -10 })).toBeCloseTo(45);
    expect(screenAngle({ x: 0, y: 0 }, { x: 10, y: 10 })).toBeCloseTo(-45);
    expect(screenAngle({ x: 0, y: 0 }, { x: -10, y: 0 })).toBeCloseTo(180);
  });
});

describe("Fibonacci tools", () => {
  it("projects the a→b move from c for the extension", () => {
    const levels = fibExtensionPrices(100, 200, 150);
    expect(levels.find((level) => level.level === 0)?.price).toBe(150);
    expect(levels.find((level) => level.level === 1)?.price).toBe(250);
    expect(levels.find((level) => level.level === 1.618)?.price).toBeCloseTo(311.8);
  });

  it("places time zones at Fibonacci multiples and stops at the chart edge", () => {
    expect(fibTimeZoneXs(100, 120, 300)).toEqual([
      { zone: 0, x: 100 },
      { zone: 1, x: 120 },
      { zone: 2, x: 140 },
      { zone: 3, x: 160 },
      { zone: 5, x: 200 },
      { zone: 8, x: 260 },
    ]);
    expect(fibTimeZoneXs(100, 80, 300).map((zone) => zone.x)).toEqual([100, 80, 60, 40, 0]);
    expect(fibTimeZoneXs(100, 100, 300)).toEqual([{ zone: 0, x: 100 }]);
  });

  it("aims the fan rays at b's time, from b itself (0) down to a's level (1)", () => {
    const targets = fibFanTargets({ x: 0, y: 100 }, { x: 50, y: 0 });
    expect(targets[0]).toEqual({ level: 0, point: { x: 50, y: 0 } });
    expect(targets.find((target) => target.level === 0.5)?.point).toEqual({ x: 50, y: 50 });
    expect(targets.at(-1)).toEqual({ level: 1, point: { x: 50, y: 100 } });
  });
});

describe("gannFanTargets", () => {
  it("runs the 1×1 line through b and scales the others by their ratio", () => {
    const targets = gannFanTargets({ x: 0, y: 100 }, { x: 40, y: 60 });
    expect(targets.find((target) => target.label === "1×1")?.point).toEqual({ x: 40, y: 60 });
    expect(targets.find((target) => target.label === "2×1")?.point).toEqual({ x: 40, y: 20 });
    expect(targets.find((target) => target.label === "1×2")?.point).toEqual({ x: 40, y: 80 });
    expect(targets).toHaveLength(9);
  });
});

describe("legRatio", () => {
  it("relates a leg to the one before it", () => {
    expect(legRatio(100, 200, 138.2)).toBeCloseTo(0.618);
    expect(legRatio(100, 100, 150)).toBeNull();
  });
});

describe("linearRegression", () => {
  it("fits a straight line exactly", () => {
    expect(linearRegression([1, 3, 5, 7])).toEqual({ slope: 2, intercept: 1, deviation: 0 });
  });

  it("reports the spread around the line", () => {
    // Values 0, 2, 0, 2: line 0.4x + 0.4, residuals −0.4, 1.2, −1.2, 0.4.
    const fit = linearRegression([0, 2, 0, 2]);
    expect(fit?.slope).toBeCloseTo(0.4);
    expect(fit?.intercept).toBeCloseTo(0.4);
    expect(fit?.deviation).toBeCloseTo(Math.sqrt((0.16 + 1.44 + 1.44 + 0.16) / 4));
  });

  it("needs two values", () => {
    expect(linearRegression([5])).toBeNull();
  });
});
