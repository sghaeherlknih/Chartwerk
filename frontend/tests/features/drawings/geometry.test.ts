import { describe, expect, it } from "vitest";
import {
  distanceToRectBorder,
  distanceToSegment,
  ellipseRadius,
  extendLine,
  fibPrices,
  insideRect,
  measure,
  parallelThrough,
  pitchforkLines,
  rewardRisk,
  thinPath,
} from "@/features/drawings/geometry";

describe("distanceToSegment", () => {
  it("measures to the closest point of the segment", () => {
    expect(distanceToSegment({ x: 5, y: 3 }, { x: 0, y: 0 }, { x: 10, y: 0 })).toBe(3);
  });

  it("measures to the nearer end beyond the segment", () => {
    expect(distanceToSegment({ x: 13, y: 4 }, { x: 0, y: 0 }, { x: 10, y: 0 })).toBe(5);
  });

  it("handles a segment of zero length", () => {
    expect(distanceToSegment({ x: 3, y: 4 }, { x: 0, y: 0 }, { x: 0, y: 0 })).toBe(5);
  });
});

describe("extendLine", () => {
  it("runs a ray forward to the edge of the box", () => {
    expect(extendLine({ x: 10, y: 10 }, { x: 20, y: 20 }, 100, 50, false, true)).toEqual([
      { x: 10, y: 10 },
      { x: 50, y: 50 },
    ]);
  });

  it("runs an extended line to both edges", () => {
    expect(extendLine({ x: 10, y: 20 }, { x: 20, y: 20 }, 100, 50, true, true)).toEqual([
      { x: 0, y: 20 },
      { x: 100, y: 20 },
    ]);
  });

  it("keeps the segment when not extended", () => {
    expect(extendLine({ x: 10, y: 20 }, { x: 20, y: 30 }, 100, 50, false, false)).toEqual([
      { x: 10, y: 20 },
      { x: 20, y: 30 },
    ]);
  });

  it("leaves a degenerate line alone", () => {
    const point = { x: 5, y: 5 };
    expect(extendLine(point, point, 100, 50, true, true)).toEqual([point, point]);
  });
});

describe("rectangles and ellipses", () => {
  it("tests the inside of a rectangle regardless of corner order", () => {
    expect(insideRect({ x: 5, y: 5 }, { x: 10, y: 0 }, { x: 0, y: 10 })).toBe(true);
    expect(insideRect({ x: 12, y: 5 }, { x: 10, y: 0 }, { x: 0, y: 10 })).toBe(false);
    expect(insideRect({ x: 12, y: 5 }, { x: 10, y: 0 }, { x: 0, y: 10 }, 2)).toBe(true);
  });

  it("measures to the nearest rectangle border", () => {
    expect(distanceToRectBorder({ x: 5, y: 4 }, { x: 0, y: 0 }, { x: 10, y: 10 })).toBe(4);
  });

  it("gives 1 on the ellipse outline and less inside", () => {
    expect(ellipseRadius({ x: 10, y: 5 }, { x: 0, y: 0 }, { x: 10, y: 10 })).toBe(1);
    expect(ellipseRadius({ x: 5, y: 5 }, { x: 0, y: 0 }, { x: 10, y: 10 })).toBe(0);
    expect(ellipseRadius({ x: 5, y: 5 }, { x: 0, y: 0 }, { x: 10, y: 0 })).toBe(Infinity);
  });
});

describe("tool geometry", () => {
  it("puts the Fibonacci levels between the two prices", () => {
    const levels = fibPrices(200, 100);
    expect(levels.map((l) => l.level)).toEqual([0, 0.236, 0.382, 0.5, 0.618, 0.786, 1]);
    expect(levels[0].price).toBe(100);
    expect(levels[3].price).toBe(150);
    expect(levels[6].price).toBe(200);
  });

  it("draws the parallel through the third point", () => {
    expect(parallelThrough({ x: 0, y: 0 }, { x: 10, y: 10 }, { x: 5, y: 15 })).toEqual([
      { x: 0, y: 10 },
      { x: 10, y: 20 },
    ]);
  });

  it("aims the pitchfork median at the middle of the pivots", () => {
    const lines = pitchforkLines({ x: 0, y: 50 }, { x: 10, y: 40 }, { x: 10, y: 60 });
    expect(lines.median).toEqual([
      { x: 0, y: 50 },
      { x: 10, y: 50 },
    ]);
    expect(lines.upper[1]).toEqual({ x: 20, y: 40 });
    expect(lines.lower[1]).toEqual({ x: 20, y: 60 });
  });

  it("measures price, percent, bars and time", () => {
    expect(measure({ time: 0, price: 100 }, { time: 600, price: 110 }, 60)).toEqual({ priceChange: 10, percent: 10, bars: 10, seconds: 600 });
    expect(measure({ time: 0, price: 0 }, { time: 60, price: 5 }, 0)).toEqual({ priceChange: 5, percent: 0, bars: 0, seconds: 60 });
  });

  it("computes the reward-to-risk ratio", () => {
    expect(rewardRisk(100, 104, 98)).toBe(2);
    expect(rewardRisk(100, 104, 100)).toBe(0);
  });

  it("thins freehand points that are too close together", () => {
    expect(
      thinPath(
        [
          { x: 0, y: 0 },
          { x: 1, y: 0 },
          { x: 3, y: 0 },
          { x: 4, y: 0 },
          { x: 7, y: 0 },
        ],
        3,
      ),
    ).toEqual([
      { x: 0, y: 0 },
      { x: 3, y: 0 },
      { x: 7, y: 0 },
    ]);
  });
});
