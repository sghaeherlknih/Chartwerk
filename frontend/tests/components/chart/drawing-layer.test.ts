import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { DrawingLayer, type DrawingLayerState } from "@/components/chart/drawing-layer";
import type { Candle } from "@/features/chart/types";
import type { Drawing } from "@/features/drawings/types";

// Fake chart: logical index l sits at x = 10·l, price p at y = 400 − p. Bars every 60 s, so
// x = time / 6. The plot area is 800 × 400; everything right of or below it belongs to the axes.
// Like lightweight-charts, the time scale converts whole bar positions only: a fraction gives x = 0,
// and an x between two bars gives the next bar.
function setup() {
  const applyOptions = vi.fn();
  const requestUpdate = vi.fn();
  let primitive: {
    attached: (p: { requestUpdate: () => void }) => void;
    detached: () => void;
    paneViews: () => { renderer: () => { draw: (target: unknown) => void } }[];
  } | null = null;
  const series = {
    attachPrimitive: vi.fn((p: typeof primitive) => {
      primitive = p;
      p?.attached({ requestUpdate });
    }),
    detachPrimitive: vi.fn(() => {
      primitive?.detached();
      primitive = null;
    }),
    priceToCoordinate: (price: number) => 400 - price,
    coordinateToPrice: (y: number) => 400 - y,
  };
  const chart = {
    applyOptions,
    timeScale: () => ({
      logicalToCoordinate: (logical: number) => (Number.isInteger(logical) ? logical * 10 : 0),
      coordinateToLogical: (x: number) => Math.ceil(x / 10),
      width: () => 800,
    }),
    panes: () => [{ getHeight: () => 400 }],
  };
  const container = document.createElement("div");
  container.setPointerCapture = vi.fn();
  container.getBoundingClientRect = () => ({ left: 0, top: 0, right: 860, bottom: 430, width: 860, height: 430, x: 0, y: 0, toJSON: () => ({}) });
  document.body.append(container);
  const callbacks = { onCreate: vi.fn(), onChange: vi.fn(), onSelect: vi.fn() };
  const layer = new DrawingLayer(chart as never, container, callbacks, { up: "#0f0", down: "#f00", text: "#fff", background: "#000", accent: "#fa0" });
  layer.attachTo(series as never);
  const paint = () => {
    const ctx = new Proxy({} as Record<string, unknown>, {
      get: (object, key: string) => (key in object ? object[key] : () => undefined),
      set: (object, key: string, value) => ((object[key] = value), true),
    });
    const strokes = vi.fn();
    (ctx as Record<string, unknown>).stroke = strokes;
    primitive?.paneViews()[0].renderer().draw({ useMediaCoordinateSpace: (fn: (scope: { context: unknown }) => void) => fn({ context: ctx }) });
    return strokes.mock.calls.length;
  };
  return { layer, chart, series, container, callbacks, applyOptions, requestUpdate, paint };
}

const CANDLES: Candle[] = Array.from({ length: 50 }, (_, i) => ({ time: i * 60, open: 100, high: 130, low: 90, close: 120, volume: 1 }));

function state(overrides: Partial<DrawingLayerState> = {}): DrawingLayerState {
  return {
    symbol: "BTCUSDT",
    drawings: [],
    selectedId: null,
    hidden: false,
    tool: null,
    magnet: false,
    candles: CANDLES,
    barSeconds: 60,
    formatPrice: (price) => price.toFixed(2),
    labels: { target: "T", stop: "S", ratio: "R", leftShoulder: "LS", head: "H", rightShoulder: "RS", bars: String, duration: String, percent: String, angle: String },
    ...overrides,
  };
}

const LINE: Drawing = {
  id: "9a8b7c6d-5e4f-4a3b-8c2d-1e0f9a8b7c6d",
  symbol: "BTCUSDT",
  kind: "trendLine",
  // Screen (100, 300) to (200, 200).
  points: [
    { time: 600, price: 100 },
    { time: 1200, price: 200 },
  ],
  style: { color: "#f9ad2b", width: 2, lineStyle: "solid" },
  text: "",
  locked: false,
  visible: true,
};

function pointer(target: HTMLElement, type: string, x: number, y: number, pointerType = "mouse") {
  target.dispatchEvent(new PointerEvent(type, { clientX: x, clientY: y, button: 0, pointerId: 1, pointerType, bubbles: true, cancelable: true }));
}

describe("DrawingLayer", () => {
  let env: ReturnType<typeof setup>;

  beforeEach(() => {
    vi.stubGlobal("crypto", { randomUUID: () => "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee" });
    env = setup();
  });

  afterEach(() => {
    env.layer.destroy();
    env.container.remove();
    vi.unstubAllGlobals();
  });

  it("places a trend line by click-and-drag and pauses chart scrolling meanwhile", () => {
    env.layer.update(state({ tool: "trendLine" }));

    pointer(env.container, "pointerdown", 100, 300);
    expect(env.applyOptions).toHaveBeenLastCalledWith({ handleScroll: false, handleScale: false });
    pointer(env.container, "pointermove", 200, 200);
    pointer(env.container, "pointerup", 200, 200);

    expect(env.callbacks.onCreate).toHaveBeenCalledTimes(1);
    expect(env.callbacks.onCreate.mock.calls[0][0]).toMatchObject({
      kind: "trendLine",
      symbol: "BTCUSDT",
      points: [
        { time: 600, price: 100 },
        { time: 1200, price: 200 },
      ],
    });
    expect(env.applyOptions).toHaveBeenLastCalledWith({ handleScroll: true, handleScale: true });
  });

  it("places a trend line with two taps", () => {
    env.layer.update(state({ tool: "trendLine" }));

    pointer(env.container, "pointerdown", 100, 300, "touch");
    pointer(env.container, "pointerup", 100, 300, "touch");
    expect(env.callbacks.onCreate).not.toHaveBeenCalled();
    pointer(env.container, "pointerdown", 300, 100, "touch");

    expect(env.callbacks.onCreate.mock.calls[0][0].points).toEqual([
      { time: 600, price: 100 },
      { time: 1800, price: 300 },
    ]);
  });

  it("places a pitchfork with three clicks", () => {
    env.layer.update(state({ tool: "pitchfork" }));

    for (const [x, y] of [
      [100, 300],
      [200, 200],
      [200, 250],
    ]) {
      pointer(env.container, "pointerdown", x, y);
      pointer(env.container, "pointerup", x, y);
    }

    expect(env.callbacks.onCreate.mock.calls[0][0].points).toEqual([
      { time: 600, price: 100 },
      { time: 1200, price: 200 },
      { time: 1200, price: 150 },
    ]);
  });

  it("places a five-point pattern: a drag fixes the second point, clicks the rest", () => {
    env.layer.update(state({ tool: "xabcd" }));

    pointer(env.container, "pointerdown", 100, 300);
    pointer(env.container, "pointermove", 150, 200);
    pointer(env.container, "pointerup", 150, 200);
    for (const [x, y] of [
      [200, 260],
      [250, 150],
    ]) {
      pointer(env.container, "pointerdown", x, y);
      pointer(env.container, "pointerup", x, y);
    }
    expect(env.callbacks.onCreate).not.toHaveBeenCalled();
    pointer(env.container, "pointerdown", 300, 240);

    expect(env.callbacks.onCreate.mock.calls[0][0].points).toEqual([
      { time: 600, price: 100 },
      { time: 900, price: 200 },
      { time: 1200, price: 140 },
      { time: 1500, price: 250 },
      { time: 1800, price: 160 },
    ]);
  });

  it("finishes single-click tools at once and snaps to the bar with the magnet", () => {
    env.layer.update(state({ tool: "horizontalLine", magnet: true }));

    pointer(env.container, "pointerdown", 102, 275); // near bar 10, price 125 → high 130

    expect(env.callbacks.onCreate.mock.calls[0][0].points).toEqual([{ time: 600, price: 130 }]);
  });

  it("places an anchor where the pointer is, also between two bars", () => {
    env.layer.update(state({ tool: "horizontalLine" }));

    pointer(env.container, "pointerdown", 103, 300); // three tenths of a bar past bar 10

    const [point] = env.callbacks.onCreate.mock.calls[0][0].points;
    expect(point.time).toBeCloseTo(618, 6);
    expect(point.price).toBe(100);
  });

  it("draws an anchor between two bars where its time lies", () => {
    env.layer.update(state());

    // 630 s is halfway between bars 10 and 11, as for a line drawn on a shorter timeframe.
    expect(env.layer.projector()?.toScreen({ time: 630, price: 100 })).toEqual({ x: 105, y: 300 });
    expect(env.layer.projector()?.toScreen({ time: 600, price: 100 })).toEqual({ x: 100, y: 300 });
  });

  it("records a freehand stroke", () => {
    env.layer.update(state({ tool: "brush" }));

    pointer(env.container, "pointerdown", 100, 100);
    pointer(env.container, "pointermove", 110, 105);
    pointer(env.container, "pointermove", 111, 105); // too close, skipped
    pointer(env.container, "pointermove", 120, 110);
    pointer(env.container, "pointerup", 120, 110);

    expect(env.callbacks.onCreate.mock.calls[0][0].points).toHaveLength(3);
  });

  it("selects a drawing and moves it by its body", () => {
    env.layer.update(state({ drawings: [LINE] }));

    pointer(env.container, "pointerdown", 150, 250);
    pointer(env.container, "pointermove", 160, 240);
    pointer(env.container, "pointerup", 160, 240);

    expect(env.callbacks.onSelect).toHaveBeenCalledWith(LINE.id);
    expect(env.callbacks.onChange.mock.calls[0][0].points).toEqual([
      { time: 660, price: 110 },
      { time: 1260, price: 210 },
    ]);
  });

  it("reshapes a drawing by one of its handles", () => {
    env.layer.update(state({ drawings: [LINE], selectedId: LINE.id }));

    pointer(env.container, "pointerdown", 200, 200);
    pointer(env.container, "pointermove", 250, 150);
    pointer(env.container, "pointerup", 250, 150);

    expect(env.callbacks.onChange.mock.calls[0][0].points).toEqual([
      { time: 600, price: 100 },
      { time: 1500, price: 250 },
    ]);
  });

  it("only selects a locked drawing and a plain click does not change it", () => {
    env.layer.update(state({ drawings: [{ ...LINE, locked: true }] }));
    pointer(env.container, "pointerdown", 150, 250);
    pointer(env.container, "pointermove", 180, 220);
    pointer(env.container, "pointerup", 180, 220);

    env.layer.update(state({ drawings: [LINE] }));
    pointer(env.container, "pointerdown", 150, 250);
    pointer(env.container, "pointerup", 150, 250);

    expect(env.callbacks.onSelect).toHaveBeenCalledTimes(2);
    expect(env.callbacks.onChange).not.toHaveBeenCalled();
  });

  it("leaves chart scrolling on after selecting a locked drawing", () => {
    env.layer.update(state({ drawings: [{ ...LINE, locked: true }] }));

    pointer(env.container, "pointerdown", 150, 250);
    pointer(env.container, "pointerup", 150, 250);

    expect(env.callbacks.onSelect).toHaveBeenCalledWith(LINE.id);
    expect(env.applyOptions).not.toHaveBeenCalledWith({ handleScroll: false, handleScale: false });
  });

  it("clears the selection on empty chart space and ignores the axes", () => {
    env.layer.update(state({ drawings: [LINE], selectedId: LINE.id, tool: null }));

    pointer(env.container, "pointerdown", 500, 50);
    expect(env.callbacks.onSelect).toHaveBeenCalledWith(null);

    env.layer.update(state({ tool: "horizontalLine" }));
    pointer(env.container, "pointerdown", 830, 200); // price axis
    pointer(env.container, "pointerdown", 300, 420); // time axis
    expect(env.callbacks.onCreate).not.toHaveBeenCalled();
  });

  it("abandons a drawing in progress when the tool changes", () => {
    env.layer.update(state({ tool: "trendLine" }));
    pointer(env.container, "pointerdown", 100, 300);
    pointer(env.container, "pointerup", 100, 300);

    env.layer.update(state({ tool: null }));
    pointer(env.container, "pointerdown", 500, 50);

    expect(env.callbacks.onCreate).not.toHaveBeenCalled();
    expect(env.applyOptions).toHaveBeenLastCalledWith({ handleScroll: true, handleScale: true });
  });

  it("paints visible drawings and nothing when hidden", () => {
    env.layer.update(state({ drawings: [LINE, { ...LINE, id: "x", visible: false }] }));
    expect(env.paint()).toBe(1);

    env.layer.update(state({ drawings: [LINE], hidden: true }));
    expect(env.paint()).toBe(0);
  });

  it("moves to a new price series and lets go on destroy", () => {
    const next = { ...env.series, attachPrimitive: vi.fn(), detachPrimitive: vi.fn() };

    env.layer.attachTo(next as never);
    expect(env.series.detachPrimitive).toHaveBeenCalled();
    expect(next.attachPrimitive).toHaveBeenCalled();

    env.layer.destroy();
    expect(next.detachPrimitive).toHaveBeenCalled();
    env.layer.update(state({ tool: "horizontalLine" }));
    pointer(env.container, "pointerdown", 100, 100);
    expect(env.callbacks.onCreate).not.toHaveBeenCalled();
  });
});
