import { describe, expect, it } from "vitest";
import { hitTest, hitTestAll, MOUSE_TOLERANCE } from "@/features/drawings/hit-test";
import { drawingAt, projector, ZIGZAG } from "./support";

const T = MOUSE_TOLERANCE;

describe("hitTest", () => {
  const line = drawingAt("trendLine", [
    { x: 100, y: 300 },
    { x: 200, y: 200 },
  ]);

  it("finds the line body near the segment and nothing far away", () => {
    expect(hitTest(line, projector, { x: 150, y: 252 }, T)).toEqual({ type: "body" });
    expect(hitTest(line, projector, { x: 150, y: 200 }, T)).toBeNull();
    expect(hitTest(line, projector, { x: 300, y: 100 }, T)).toBeNull();
  });

  it("prefers an anchor handle over the body", () => {
    expect(hitTest(line, projector, { x: 201, y: 199 }, T)).toEqual({ type: "handle", index: 1 });
  });

  it("follows a ray beyond its second anchor", () => {
    const ray = { ...line, kind: "ray" as const };
    expect(hitTest(ray, projector, { x: 300, y: 100 }, T)).toEqual({ type: "body" });
    expect(hitTest(ray, projector, { x: 50, y: 350 }, T)).toBeNull();
  });

  it("covers horizontal and vertical lines across the chart", () => {
    const horizontal = drawingAt("horizontalLine", [{ x: 400, y: 150 }]);
    expect(hitTest(horizontal, projector, { x: 10, y: 153 }, T)).toEqual({ type: "body" });
    const horizontalRay = drawingAt("horizontalRay", [{ x: 400, y: 150 }]);
    expect(hitTest(horizontalRay, projector, { x: 10, y: 153 }, T)).toBeNull();
    const vertical = drawingAt("verticalLine", [{ x: 400, y: 150 }]);
    expect(hitTest(vertical, projector, { x: 402, y: 10 }, T)).toEqual({ type: "body" });
  });

  it("selects shapes from inside", () => {
    const rectangle = drawingAt("rectangle", [
      { x: 100, y: 100 },
      { x: 200, y: 200 },
    ]);
    expect(hitTest(rectangle, projector, { x: 150, y: 150 }, T)).toEqual({ type: "body" });
    const ellipse = drawingAt("ellipse", [
      { x: 100, y: 100 },
      { x: 200, y: 200 },
    ]);
    expect(hitTest(ellipse, projector, { x: 150, y: 150 }, T)).toEqual({ type: "body" });
    expect(hitTest(ellipse, projector, { x: 108, y: 192 }, T)).toBeNull(); // corner of the box, outside the outline
  });

  it("selects a channel between its two lines", () => {
    const channel = drawingAt("parallelChannel", [
      { x: 100, y: 200 },
      { x: 300, y: 200 },
      { x: 200, y: 100 },
    ]);
    expect(hitTest(channel, projector, { x: 250, y: 150 }, T)).toEqual({ type: "body" });
    expect(hitTest(channel, projector, { x: 250, y: 250 }, T)).toBeNull();
  });

  it("hits Fibonacci levels only", () => {
    const fib = drawingAt("fibRetracement", [
      { x: 100, y: 300 },
      { x: 200, y: 100 },
    ]);
    expect(hitTest(fib, projector, { x: 150, y: 200 }, T)).toEqual({ type: "body" }); // 0.5 level
    expect(hitTest(fib, projector, { x: 150, y: 140 }, T)).toBeNull();
  });

  it("hits a text note on its label box", () => {
    const note = drawingAt("text", [{ x: 100, y: 100 }], { text: "Ausbruch" });
    expect(hitTest(note, projector, { x: 130, y: 102 }, T)).toEqual({ type: "body" });
    expect(hitTest(note, projector, { x: 200, y: 102 }, T)).toBeNull();
  });

  it("hits a brush stroke along its path but has no handles", () => {
    const brush = drawingAt("brush", [
      { x: 100, y: 100 },
      { x: 120, y: 110 },
      { x: 140, y: 100 },
    ]);
    expect(hitTest(brush, projector, { x: 100, y: 100 }, T)).toEqual({ type: "body" });
    expect(hitTest(brush, projector, { x: 130, y: 140 }, T)).toBeNull();
  });

  it("ignores hidden drawings and drawings off the chart", () => {
    expect(hitTest({ ...line, visible: false }, projector, { x: 150, y: 250 }, T)).toBeNull();
    expect(hitTest(line, { ...projector, toScreen: () => null }, { x: 150, y: 250 }, T)).toBeNull();
  });
});

describe("hitTestAll", () => {
  it("returns the topmost drawing", () => {
    const below = drawingAt("rectangle", [
      { x: 0, y: 0 },
      { x: 300, y: 300 },
    ]);
    const above = drawingAt("rectangle", [
      { x: 100, y: 100 },
      { x: 200, y: 200 },
    ]);
    expect(hitTestAll([below, above], projector, { x: 150, y: 150 }, T)?.drawing).toBe(above);
    expect(hitTestAll([below, above], projector, { x: 250, y: 250 }, T)?.drawing).toBe(below);
    expect(hitTestAll([below, above], projector, { x: 500, y: 350 }, T)).toBeNull();
  });
});

describe("hitTest of the extended tools", () => {
  it("finds a cross line on both of its lines", () => {
    const cross = drawingAt("crossLine", [{ x: 400, y: 150 }]);
    expect(hitTest(cross, projector, { x: 10, y: 152 }, T)).toEqual({ type: "body" });
    expect(hitTest(cross, projector, { x: 398, y: 390 }, T)).toEqual({ type: "body" });
    expect(hitTest(cross, projector, { x: 10, y: 390 }, T)).toBeNull();
  });

  it("selects circles and triangles from inside", () => {
    const circle = drawingAt("circle", [
      { x: 200, y: 200 },
      { x: 250, y: 200 },
    ]);
    expect(hitTest(circle, projector, { x: 200, y: 240 }, T)).toEqual({ type: "body" });
    expect(hitTest(circle, projector, { x: 200, y: 270 }, T)).toBeNull();
    const triangle = drawingAt("triangle", ZIGZAG.slice(0, 3));
    expect(hitTest(triangle, projector, { x: 160, y: 250 }, T)).toEqual({ type: "body" });
    expect(hitTest(triangle, projector, { x: 120, y: 200 }, T)).toBeNull();
  });

  it("finds patterns on their legs and inside the XABCD triangles", () => {
    const xabcd = drawingAt("xabcd", ZIGZAG.slice(0, 5));
    expect(hitTest(xabcd, projector, { x: 130, y: 250 }, T)).toEqual({ type: "body" });
    expect(hitTest(xabcd, projector, { x: 160, y: 240 }, T)).toEqual({ type: "body" });
    expect(hitTest(xabcd, projector, { x: 500, y: 50 }, T)).toBeNull();
    const elliott = drawingAt("elliottImpulse", ZIGZAG.slice(0, 6));
    expect(hitTest(elliott, projector, { x: 370, y: 180 }, T)).toEqual({ type: "body" });
    expect(hitTest(elliott, projector, { x: 160, y: 240 }, T)).toBeNull();
  });

  it("finds every Fibonacci time zone line", () => {
    const zones = drawingAt("fibTimeZone", [
      { x: 100, y: 300 },
      { x: 120, y: 300 },
    ]);
    expect(hitTest(zones, projector, { x: 261, y: 10 }, T)).toEqual({ type: "body" });
    expect(hitTest(zones, projector, { x: 230, y: 10 }, T)).toBeNull();
  });

  it("drags a regression channel by handles on its centre line", () => {
    const channel = drawingAt("regressionChannel", [
      { x: 60, y: 10 },
      { x: 600, y: 390 },
    ]);
    // The stored anchors are far from the line: only the computed handles count.
    expect(hitTest(channel, projector, { x: 60, y: 245 }, T)).toEqual({ type: "handle", index: 0 });
    expect(hitTest(channel, projector, { x: 60, y: 10 }, T)).toBeNull();
    expect(hitTest(channel, projector, { x: 330, y: 222 }, T)).toEqual({ type: "body" });
  });

  it("finds a callout by its box and its pointer", () => {
    const callout = drawingAt(
      "callout",
      [
        { x: 100, y: 300 },
        { x: 200, y: 200 },
      ],
      { text: "Ausbruch" },
    );
    expect(hitTest(callout, projector, { x: 230, y: 202 }, T)).toEqual({ type: "body" });
    expect(hitTest(callout, projector, { x: 150, y: 250 }, T)).toEqual({ type: "body" });
    expect(hitTest(callout, projector, { x: 150, y: 200 }, T)).toBeNull();
  });

  it("gives the highlighter its wide stroke as target", () => {
    const highlighter = drawingAt("highlighter", [
      { x: 100, y: 100 },
      { x: 200, y: 100 },
    ]);
    expect(hitTest(highlighter, projector, { x: 150, y: 112 }, T)).toEqual({ type: "body" });
    expect(hitTest(highlighter, projector, { x: 150, y: 125 }, T)).toBeNull();
  });

  it("selects a volume profile anywhere in its range", () => {
    const profile = drawingAt("volumeProfile", [
      { x: 0, y: 0 },
      { x: 120, y: 0 },
    ]);
    expect(hitTest(profile, projector, { x: 90, y: 250 }, T)).toEqual({ type: "body" });
    expect(hitTest(profile, projector, { x: 90, y: 300 }, T)).toBeNull();
  });
});
