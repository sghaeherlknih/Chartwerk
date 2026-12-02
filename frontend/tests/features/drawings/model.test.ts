import { describe, expect, it } from "vitest";
import { appendBrushPoint, createDrawing, moveDrawing, sanitizeDrawing, setAnchor } from "@/features/drawings/model";
import { DEFAULT_STYLE, MAX_BRUSH_POINTS, MAX_TEXT_LENGTH, type Drawing } from "@/features/drawings/types";

const ID = "0b9e5f3c-7a51-4c8e-9d2a-3f6b1e2c4d5a";
const POINT = { time: 6000, price: 100 };

describe("createDrawing", () => {
  it("starts every anchor at the first point", () => {
    expect(createDrawing("trendLine", ID, "BTCUSDT", POINT, 60).points).toEqual([POINT, POINT]);
    expect(createDrawing("pitchfork", ID, "BTCUSDT", POINT, 60).points).toHaveLength(3);
    expect(createDrawing("horizontalLine", ID, "BTCUSDT", POINT, 60).points).toEqual([POINT]);
  });

  it("gives every tool its number of anchors", () => {
    expect(createDrawing("xabcd", ID, "BTCUSDT", POINT, 60).points).toHaveLength(5);
    expect(createDrawing("headShoulders", ID, "BTCUSDT", POINT, 60).points).toHaveLength(7);
    expect(createDrawing("elliottImpulse", ID, "BTCUSDT", POINT, 60).points).toHaveLength(6);
    expect(createDrawing("anchoredVwap", ID, "BTCUSDT", POINT, 60).points).toEqual([POINT]);
    expect(createDrawing("highlighter", ID, "BTCUSDT", POINT, 60).points).toEqual([POINT]);
  });

  it("uses the default style and a fresh style object", () => {
    const drawing = createDrawing("rectangle", ID, "BTCUSDT", POINT, 60);
    expect(drawing).toMatchObject({ id: ID, symbol: "BTCUSDT", kind: "rectangle", text: "", locked: false, visible: true });
    expect(drawing.style).toEqual(DEFAULT_STYLE);
    expect(drawing.style).not.toBe(DEFAULT_STYLE);
  });

  it("opens a long position with target above and stop below, 20 bars wide", () => {
    const [entry, target, stop] = createDrawing("longPosition", ID, "BTCUSDT", POINT, 60).points;
    expect(entry).toEqual(POINT);
    expect(target.time).toBe(6000 + 20 * 60);
    expect(target.price).toBeCloseTo(102);
    expect(stop.price).toBeCloseTo(99);
  });

  it("opens a short position with target below and stop above", () => {
    const [, target, stop] = createDrawing("shortPosition", ID, "BTCUSDT", POINT, 60).points;
    expect(target.price).toBeCloseTo(98);
    expect(stop.price).toBeCloseTo(101);
  });
});

describe("changing drawings", () => {
  const line = createDrawing("trendLine", ID, "BTCUSDT", POINT, 60);

  it("moves every anchor", () => {
    const moved = moveDrawing({ ...line, points: [POINT, { time: 6060, price: 110 }] }, 120, -5);
    expect(moved.points).toEqual([
      { time: 6120, price: 95 },
      { time: 6180, price: 105 },
    ]);
  });

  it("sets one anchor", () => {
    expect(setAnchor(line, 1, { time: 7000, price: 120 }).points).toEqual([POINT, { time: 7000, price: 120 }]);
  });

  it("keeps target and stop of a position on the same end time", () => {
    const position = createDrawing("longPosition", ID, "BTCUSDT", POINT, 60);
    const changed = setAnchor(position, 2, { time: 9000, price: 95 });
    expect(changed.points[1].time).toBe(9000);
    expect(changed.points[1].price).toBeCloseTo(102);
    expect(changed.points[2]).toEqual({ time: 9000, price: 95 });
    expect(setAnchor(position, 0, { time: 5000, price: 100 }).points[1].time).toBe(position.points[1].time);
  });

  it("stops adding brush points at the backend's limit", () => {
    const full: Drawing = { ...createDrawing("brush", ID, "BTCUSDT", POINT, 60), points: Array.from({ length: MAX_BRUSH_POINTS }, () => POINT) };
    expect(appendBrushPoint(full, POINT)).toBe(full);
    expect(appendBrushPoint(createDrawing("brush", ID, "BTCUSDT", POINT, 60), POINT).points).toHaveLength(2);
  });
});

describe("sanitizeDrawing", () => {
  const valid = {
    id: ID,
    symbol: "BTCUSDT",
    kind: "trendLine",
    points: [POINT, { time: 6060, price: 110 }],
    style: { color: "#26a69a", width: 3, lineStyle: "dashed" },
    text: "Widerstand",
    locked: true,
    visible: true,
    createdAt: "ignored",
  };

  it("keeps a valid drawing and drops unknown fields", () => {
    expect(sanitizeDrawing(valid)).toEqual({
      id: ID,
      symbol: "BTCUSDT",
      kind: "trendLine",
      points: valid.points,
      style: valid.style,
      text: "Widerstand",
      locked: true,
      visible: true,
    });
  });

  it.each([
    ["not an object", null],
    ["a bad id", { ...valid, id: "1" }],
    ["an unknown kind", { ...valid, kind: "smiley" }],
    ["too few points", { ...valid, points: [POINT] }],
    ["a non-finite point", { ...valid, points: [POINT, { time: Number.NaN, price: 1 }] }],
    ["a position without three points", { ...valid, kind: "longPosition" }],
    ["an XABCD pattern without five points", { ...valid, kind: "xabcd", points: [POINT, POINT, POINT, POINT] }],
    ["a highlighter stroke of one point", { ...valid, kind: "highlighter", points: [POINT] }],
  ])("rejects %s", (_name, raw) => {
    expect(sanitizeDrawing(raw)).toBeNull();
  });

  it("repairs invalid style values and over-long text", () => {
    const repaired = sanitizeDrawing({ ...valid, style: { color: "red", width: 9, lineStyle: "wavy" }, text: "x".repeat(300), locked: "yes", visible: false });
    expect(repaired?.style).toEqual(DEFAULT_STYLE);
    expect(repaired?.text).toHaveLength(MAX_TEXT_LENGTH);
    expect(repaired?.locked).toBe(false);
    expect(repaired?.visible).toBe(false);
  });
});
