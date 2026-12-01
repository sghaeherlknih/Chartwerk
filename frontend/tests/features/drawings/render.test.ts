import { describe, expect, it } from "vitest";
import { drawDrawing, type RenderOptions } from "@/features/drawings/render";
import { DRAWING_KINDS, PLACEMENT, type DrawingKind } from "@/features/drawings/types";
import { drawingAt, projector } from "./support";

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
    bars: (n) => `${n} Kerzen`,
    duration: (s) => `${s}s`,
    percent: (v) => `${v.toFixed(2)} %`,
  },
};

const SCREEN: Record<string, { x: number; y: number }[]> = {
  single: [{ x: 200, y: 200 }],
  pair: [
    { x: 100, y: 300 },
    { x: 220, y: 150 },
  ],
  triple: [
    { x: 100, y: 300 },
    { x: 200, y: 200 },
    { x: 200, y: 260 },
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
  return SCREEN[PLACEMENT[kind]];
}

describe("drawDrawing", () => {
  it.each(DRAWING_KINDS)("paints a %s and restores the context", (kind) => {
    const { ctx, calls } = recordingContext();

    drawDrawing(ctx, drawingAt(kind, screenFor(kind), { text: kind === "text" ? "Notiz" : "" }), projector, OPTIONS);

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

  it("paints nothing for a drawing the chart cannot place", () => {
    const { ctx, calls } = recordingContext();

    drawDrawing(ctx, drawingAt("trendLine", SCREEN.pair), { ...projector, toScreen: () => null }, OPTIONS);

    expect(calls).toEqual([]);
  });
});
