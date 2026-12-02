import { describe, expect, it } from "vitest";
import { drawDrawing, type RenderOptions } from "@/features/drawings/render";
import { ANCHOR_COUNT, DRAWING_KINDS, PLACEMENT, TEXT_KINDS, type DrawingKind } from "@/features/drawings/types";
import { drawingAt, projector, ZIGZAG } from "./support";

/** Records canvas calls; jsdom has no 2D context. */
function recordingContext() {
  const calls: { name: string; args: unknown[] }[] = [];
  const target: Record<string, unknown> = {};
  const ctx = new Proxy(target, {
    get(object, property: string) {
      if (property in object) return object[property];
      return (...args: unknown[]) => {
        calls.push({ name: property, args });
      };
    },
    set(object, property: string, value) {
      object[property] = value;
      return true;
    },
  });
  return { ctx: ctx as unknown as CanvasRenderingContext2D, calls, texts: () => calls.filter((c) => c.name === "fillText").map((c) => String(c.args[0])) };
}

const OPTIONS: RenderOptions = {
  selected: false,
  theme: { up: "#26a69a", down: "#ef5350", text: "#e6e9ef", background: "#07090d", accent: "#f9ad2b" },
  labels: {
    target: "Ziel",
    stop: "Stopp",
    ratio: "CRV",
    leftShoulder: "LS",
    head: "K",
    rightShoulder: "RS",
    bars: (n) => `${n} Kerzen`,
    duration: (s) => `${s}s`,
    percent: (v) => `${v.toFixed(2)} %`,
    angle: (v) => `${v.toFixed(1)}°`,
  },
};

const SCREEN: Record<string, { x: number; y: number }[]> = {
  pair: [
    { x: 100, y: 300 },
    { x: 220, y: 150 },
  ],
  freehand: [
    { x: 100, y: 100 },
    { x: 110, y: 120 },
    { x: 125, y: 115 },
  ],
};

function screenFor(kind: DrawingKind) {
  if (kind === "longPosition" || kind === "shortPosition") {
    return [
      { x: 100, y: 200 },
      { x: 300, y: 150 },
      { x: 300, y: 230 },
    ];
  }
  if (PLACEMENT[kind] === "freehand") {
    return SCREEN.freehand;
  }
  return ZIGZAG.slice(0, ANCHOR_COUNT[kind]);
}

describe("drawDrawing", () => {
  it.each(DRAWING_KINDS)("paints a %s and restores the context", (kind) => {
    const { ctx, calls } = recordingContext();

    drawDrawing(ctx, drawingAt(kind, screenFor(kind), { text: TEXT_KINDS.includes(kind) ? "Notiz" : "" }), projector, OPTIONS);

    const names = calls.map((c) => c.name);
    expect(names.some((name) => ["stroke", "fill", "fillRect", "strokeRect", "fillText"].includes(name))).toBe(true);
    expect(names.filter((name) => name === "save").length).toBe(names.filter((name) => name === "restore").length);
  });

  it("draws handles only for the selected drawing", () => {
    const line = drawingAt("trendLine", SCREEN.pair);
    const plain = recordingContext();
    const selected = recordingContext();

    drawDrawing(plain.ctx, line, projector, OPTIONS);
    drawDrawing(selected.ctx, line, projector, { ...OPTIONS, selected: true });

    const rects = (calls: { name: string }[]) => calls.filter((c) => c.name === "fillRect").length;
    expect(rects(selected.calls) - rects(plain.calls)).toBe(2);
  });

  it("labels a position with target, stop and reward-to-risk", () => {
    const { ctx, texts } = recordingContext();

    drawDrawing(ctx, drawingAt("longPosition", screenFor("longPosition")), projector, OPTIONS);

    // Entry 200, target 250 (+25 %), stop 170 (-15 %): reward 50 / risk 30.
    expect(texts()).toEqual(expect.arrayContaining(["Ziel 250.00 (25.00 %)", "Stopp 170.00 (-15.00 %)", "CRV 1.67"]));
  });

  it("shows the measurement with bars and duration", () => {
    const { ctx, texts } = recordingContext();

    drawDrawing(ctx, drawingAt("measure", SCREEN.pair), projector, OPTIONS);

    expect(texts().join(" ")).toContain("2 Kerzen · 120s");
  });

  it("splits the measurement over two lines on a narrow chart", () => {
    const { ctx, texts } = recordingContext();

    drawDrawing(ctx, drawingAt("measure", SCREEN.pair), { ...projector, width: 160 }, OPTIONS);

    expect(texts()).toEqual(["+150.00 (150.00 %)", "2 Kerzen · 120s"]);
  });

  it("writes the caption of any drawing", () => {
    const { ctx, texts } = recordingContext();

    drawDrawing(ctx, drawingAt("rectangle", SCREEN.pair, { text: "Zone" }), projector, OPTIONS);

    expect(texts()).toContain("Zone");
  });

  it.each(DRAWING_KINDS)("paints a %s while its anchors still lie on one spot (being placed)", (kind) => {
    const { ctx } = recordingContext();
    const spot = Array.from({ length: screenFor(kind).length }, () => ({ x: 200, y: 200 }));

    expect(() => drawDrawing(ctx, drawingAt(kind, spot), projector, { ...OPTIONS, selected: true })).not.toThrow();
  });

  it("names the XABCD points and shows the leg ratios", () => {
    const { ctx, texts } = recordingContext();

    drawDrawing(ctx, drawingAt("xabcd", ZIGZAG.slice(0, 5)), projector, OPTIONS);

    // Prices X 100, A 200, B 140, C 250, D 160: AB/XA 0.6, BC/AB 1.833, CD/BC 0.818, AD/XA 0.4.
    expect(texts()).toEqual(expect.arrayContaining(["0.600", "1.833", "0.818", "0.400", "X", "A", "B", "C", "D"]));
  });

  it("names shoulders and head of a head-and-shoulders pattern", () => {
    const { ctx, texts } = recordingContext();

    drawDrawing(ctx, drawingAt("headShoulders", ZIGZAG), projector, OPTIONS);

    expect(texts()).toEqual(["LS", "K", "RS"]);
  });

  it("numbers Elliott waves", () => {
    const impulse = recordingContext();
    const correction = recordingContext();

    drawDrawing(impulse.ctx, drawingAt("elliottImpulse", ZIGZAG.slice(0, 6)), projector, OPTIONS);
    drawDrawing(correction.ctx, drawingAt("elliottCorrection", ZIGZAG.slice(0, 4)), projector, OPTIONS);

    expect(impulse.texts()).toEqual(["(0)", "(1)", "(2)", "(3)", "(4)", "(5)"]);
    expect(correction.texts()).toEqual(["(0)", "(A)", "(B)", "(C)"]);
  });

  it("shows change, bars and angle on an info line", () => {
    const { ctx, texts } = recordingContext();

    drawDrawing(
      ctx,
      drawingAt("infoLine", [
        { x: 100, y: 300 },
        { x: 220, y: 180 },
      ]),
      projector,
      OPTIONS,
    );

    expect(texts()).toEqual(["+120.00 (120.00 %)", "2 Kerzen · 120s · 45.0°"]);
  });

  it("projects the trend-based Fibonacci extension from the third point", () => {
    const { ctx, texts } = recordingContext();

    drawDrawing(ctx, drawingAt("fibExtension", ZIGZAG.slice(0, 3)), projector, OPTIONS);

    // Move 100 → 200 projected from 140: level 1 at 240, 1.618 at 301.8.
    expect(texts()).toEqual(expect.arrayContaining(["1 (240.00)", "1.618 (301.80)"]));
  });

  it("draws the regression band from the bars between the anchors", () => {
    const { ctx, calls } = recordingContext();

    drawDrawing(
      ctx,
      drawingAt("regressionChannel", [
        { x: 60, y: 200 },
        { x: 600, y: 200 },
      ]),
      projector,
      OPTIONS,
    );

    expect(calls.filter((c) => c.name === "stroke")).toHaveLength(3);
  });

  it("labels the anchored VWAP and draws a volume profile of the range", () => {
    const vwap = recordingContext();
    const profile = recordingContext();

    drawDrawing(vwap.ctx, drawingAt("anchoredVwap", [{ x: 120, y: 200 }]), projector, OPTIONS);
    drawDrawing(
      profile.ctx,
      drawingAt("volumeProfile", [
        { x: 0, y: 200 },
        { x: 600, y: 200 },
      ]),
      projector,
      OPTIONS,
    );

    expect(vwap.texts()).toEqual(["VWAP"]);
    expect(profile.calls.filter((c) => c.name === "fillRect").length).toBeGreaterThan(10);
  });

  it("shows a callout's text in its box and not again as a caption", () => {
    const { ctx, texts } = recordingContext();

    drawDrawing(ctx, drawingAt("callout", SCREEN.pair, { text: "Hinweis" }), projector, OPTIONS);

    expect(texts()).toEqual(["Hinweis"]);
  });

  it("paints the highlighter as a wide translucent stroke without handles", () => {
    const { ctx, calls } = recordingContext();
    const widths: unknown[] = [];
    const recording = new Proxy(ctx, {
      set(object, property, value) {
        if (property === "lineWidth") widths.push(value);
        return Reflect.set(object, property, value);
      },
    });

    drawDrawing(recording, drawingAt("highlighter", SCREEN.freehand), projector, { ...OPTIONS, selected: true });

    expect(widths).toContain(14);
    expect(calls.filter((c) => c.name === "fillRect")).toHaveLength(0);
  });

  it("paints nothing for a drawing the chart cannot place", () => {
    const { ctx, calls } = recordingContext();

    drawDrawing(ctx, drawingAt("trendLine", SCREEN.pair), { ...projector, toScreen: () => null }, OPTIONS);

    expect(calls).toEqual([]);
  });
});
