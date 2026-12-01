import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { VolumeProfileLayer } from "@/components/chart/volume-profile-layer";
import type { Candle } from "@/features/chart/types";
import { createIndicatorConfig, findIndicator } from "@/features/indicators/registry";
import type { RenderedIndicator } from "@/features/indicators/types";

// Fake chart: plot 800 px wide, price p at y = 400 - p, a settable visible range.
function setup() {
  const state = { range: { from: 0, to: 9 } as { from: number; to: number } | null, rangeHandlers: [] as (() => void)[] };
  const requestUpdate = vi.fn();
  let primitive: {
    attached: (p: { requestUpdate: () => void }) => void;
    paneViews: () => { zOrder: () => string; renderer: () => { drawBackground: (target: unknown) => void } }[];
  } | null = null;
  const series = {
    attachPrimitive: vi.fn((p: typeof primitive) => {
      primitive = p;
      p?.attached({ requestUpdate });
    }),
    detachPrimitive: vi.fn(),
    priceToCoordinate: (price: number) => 400 - price,
  };
  const timeScale = {
    getVisibleLogicalRange: () => state.range,
    width: () => 800,
    subscribeVisibleLogicalRangeChange: (handler: () => void) => state.rangeHandlers.push(handler),
    unsubscribeVisibleLogicalRangeChange: vi.fn(),
  };
  const chart = { timeScale: () => timeScale };
  const layer = new VolumeProfileLayer(chart as never);
  layer.attachTo(series as never);
  const paint = () => {
    const fills: { style: string; rect: number[] }[] = [];
    const strokes: number[][] = [];
    let fillStyle = "";
    const ctx = {
      set fillStyle(value: string) {
        fillStyle = value;
      },
      fillRect: (...rect: number[]) => fills.push({ style: fillStyle, rect }),
      strokeStyle: "",
      lineWidth: 1,
      beginPath: () => undefined,
      moveTo: (x: number, y: number) => strokes.push([x, y]),
      lineTo: (x: number, y: number) => strokes.push([x, y]),
      stroke: () => undefined,
    };
    const view = primitive!.paneViews()[0];
    view.renderer().drawBackground({ useMediaCoordinateSpace: (fn: (scope: unknown) => void) => fn({ context: ctx, mediaSize: { width: 800, height: 400 } }) });
    return { fills, strokes, zOrder: view.zOrder() };
  };
  return { layer, state, series, timeScale, requestUpdate, paint };
}

const CANDLES: Candle[] = Array.from({ length: 10 }, (_, i) => ({ time: i * 60, open: 100, high: 110, low: 100, close: 110, volume: 10 }));

function profileIndicator(overrides: Partial<{ rows: number; width: number; visible: boolean }> = {}): RenderedIndicator {
  const definition = findIndicator("vrvp")!;
  const config = createIndicatorConfig(definition, "vp");
  config.inputs = { ...config.inputs, rows: overrides.rows ?? 5, width: overrides.width ?? 25 };
  config.visible = overrides.visible ?? true;
  return { config, definition, output: { plots: {} } };
}

describe("VolumeProfileLayer", () => {
  let env: ReturnType<typeof setup>;

  beforeEach(() => {
    env = setup();
  });

  afterEach(() => {
    env.layer.destroy();
  });

  it("draws one bar per price row at the right edge, behind the candles", () => {
    env.layer.update([profileIndicator()], CANDLES);

    const { fills, strokes, zOrder } = env.paint();

    expect(zOrder).toBe("bottom");
    // Rising bars only: per row one up segment and an empty down segment.
    const up = fills.filter((_, i) => i % 2 === 0);
    expect(up).toHaveLength(5);
    for (const { rect } of up) {
      const [x, , width] = rect;
      expect(x + width).toBe(800);
      expect(width).toBe(200); // equal rows, 25 % of 800 px
    }
    // Point of control line across the profile width.
    expect(strokes[0][0]).toBe(600);
    expect(strokes[1][0]).toBe(800);
  });

  it("follows the visible range", () => {
    const candles = [...CANDLES.slice(0, 5), ...CANDLES.slice(5).map((c) => ({ ...c, low: 200, high: 210, open: 200, close: 210 }))];
    env.layer.update([profileIndicator({ rows: 2 })], candles);

    env.state.range = { from: 5, to: 9 };
    env.state.rangeHandlers.forEach((handler) => handler());
    const { fills } = env.paint();

    expect(env.requestUpdate).toHaveBeenCalled();
    // Rows span only the visible prices 200-210 (y 190-200).
    const ys = fills.map(({ rect }) => rect[1]);
    expect(Math.min(...ys)).toBeGreaterThanOrEqual(190);
    expect(Math.max(...ys)).toBeLessThan(200);
  });

  it("draws nothing for hidden profiles, other indicators or without a range", () => {
    const sma = findIndicator("sma")!;
    env.layer.update([profileIndicator({ visible: false }), { config: createIndicatorConfig(sma, "s"), definition: sma, output: { plots: {} } }], CANDLES);
    expect(env.paint().fills).toEqual([]);

    env.layer.update([profileIndicator()], CANDLES);
    env.state.range = null;
    expect(env.paint().fills).toEqual([]);
  });

  it("caches the profile until bars or view change", () => {
    const indicator = profileIndicator();
    env.layer.update([indicator], CANDLES);

    const first = env.layer.profileOf(indicator, { from: 0, to: 9 } as never);
    expect(env.layer.profileOf(indicator, { from: 0, to: 9 } as never)).toBe(first);
    expect(env.layer.profileOf(indicator, { from: 2, to: 9 } as never)).not.toBe(first);
  });

  it("lets go of the chart on destroy", () => {
    env.layer.destroy();

    expect(env.timeScale.unsubscribeVisibleLogicalRangeChange).toHaveBeenCalled();
    expect(env.series.detachPrimitive).toHaveBeenCalled();
  });
});
