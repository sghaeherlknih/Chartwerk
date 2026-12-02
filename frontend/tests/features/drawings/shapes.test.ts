import { describe, expect, it } from "vitest";
import {
  anchoredVwapValues,
  calloutBox,
  handlePoints,
  nearestBar,
  profileShape,
  regressionShape,
  vwapPath,
} from "@/features/drawings/shapes";
import { CANDLES, drawingAt, projector } from "./support";

describe("nearestBar", () => {
  it("picks the closest bar and clamps outside the data", () => {
    expect(nearestBar(CANDLES, 85)).toBe(1);
    expect(nearestBar(CANDLES, 95)).toBe(2);
    expect(nearestBar(CANDLES, -500)).toBe(0);
    expect(nearestBar(CANDLES, 99_999)).toBe(CANDLES.length - 1);
    expect(nearestBar([], 10)).toBe(-1);
  });
});

describe("regressionShape", () => {
  it("fits the closes between the anchors and spans the anchors' x range", () => {
    // Bars 1..10 close at 155, 160, …, 200: an exact line, so the band has no width.
    const drawing = drawingAt("regressionChannel", [
      { x: 50, y: 0 },
      { x: 610, y: 0 },
    ]);
    const shape = regressionShape(drawing, [
      { x: 50, y: 0 },
      { x: 610, y: 0 },
    ], projector);

    expect(shape?.center[0].x).toBe(50);
    expect(shape?.center[1].x).toBe(610);
    // Price at x = 60 is 155 (y 245), rising 5 per 60 px.
    expect(shape?.center[0].y).toBeCloseTo(245 + (10 / 60) * 5);
    expect(shape?.upper[0].y).toBeCloseTo(shape?.center[0].y ?? 0);
  });

  it("needs at least two bars", () => {
    const drawing = drawingAt("regressionChannel", [
      { x: 60, y: 0 },
      { x: 70, y: 0 },
    ]);
    expect(regressionShape(drawing, [{ x: 60, y: 0 }, { x: 70, y: 0 }], projector)).toBeNull();
  });
});

describe("anchored VWAP", () => {
  it("averages the typical price weighted by volume from the anchor bar", () => {
    const candles = [
      { time: 0, open: 10, high: 12, low: 8, close: 10, volume: 1 },
      { time: 60, open: 10, high: 22, low: 18, close: 20, volume: 3 },
    ];
    expect(anchoredVwapValues(candles, 0)).toEqual([10, (10 * 1 + 20 * 3) / 4]);
    expect(anchoredVwapValues(candles, 1)).toEqual([20]);
  });

  it("draws from the bar nearest to the anchor to the last bar", () => {
    const path = vwapPath(drawingAt("anchoredVwap", [{ x: 125, y: 0 }]), projector);
    expect(path?.[0].x).toBe(120);
    expect(path?.at(-1)?.x).toBe(780);
  });
});

describe("profileShape", () => {
  it("covers the price range of the bars between the anchors with the volume rows", () => {
    const drawing = drawingAt("volumeProfile", [
      { x: 0, y: 0 },
      { x: 120, y: 0 },
    ]);
    const shape = profileShape(drawing, [
      { x: 0, y: 0 },
      { x: 120, y: 0 },
    ], projector);

    // Bars 0..2: lows 140..150, highs 160..170 → prices 140 to 170.
    expect(shape?.top).toBeCloseTo(400 - 170);
    expect(shape?.bottom).toBeCloseTo(400 - 140);
    expect(shape?.left).toBe(0);
    expect(shape?.right).toBe(120);
    expect(shape?.rows).toHaveLength(24);
  });
});

describe("handlePoints", () => {
  it("puts the handles on the anchors for ordinary drawings and none on freehand strokes", () => {
    const points = [
      { x: 10, y: 10 },
      { x: 20, y: 20 },
    ];
    expect(handlePoints(drawingAt("trendLine", points), points, projector)).toEqual(points);
    expect(handlePoints(drawingAt("highlighter", points), points, projector)).toEqual([]);
  });

  it("puts a regression channel's handles on its centre line", () => {
    const points = [
      { x: 60, y: 10 },
      { x: 600, y: 390 },
    ];
    const handles = handlePoints(drawingAt("regressionChannel", points), points, projector);
    expect(handles[0].x).toBe(60);
    expect(handles[0].y).toBeCloseTo(245);
    expect(handles[1].x).toBe(600);
    expect(handles[1].y).toBeCloseTo(400 - 200);
  });
});

describe("calloutBox", () => {
  it("opens the box away from the point it refers to", () => {
    expect(calloutBox({ x: 0, y: 0 }, { x: 50, y: 50 }, "Hi").left).toBe(50);
    expect(calloutBox({ x: 100, y: 0 }, { x: 50, y: 50 }, "Hi").left).toBeLessThan(50);
  });
});
