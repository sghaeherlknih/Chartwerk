import type { IChartApi, ISeriesApi, ISeriesPrimitive, SeriesType, Time } from "lightweight-charts";
import { describe, expect, it, vi } from "vitest";
import { HEAT_RAMP, HeatmapLayer, heatColor, logicalOfTime } from "@/components/chart/heatmap-layer";
import type { Candle } from "@/features/chart/types";
import { createIndicatorConfig, findIndicator } from "@/features/indicators/registry";
import type { RenderedIndicator } from "@/features/indicators/types";
import type { Heatmap, HeatmapColumn } from "@/features/liquidity/types";

const bar = (time: number): Candle => ({ time, open: 100, high: 101, low: 99, close: 100, volume: 1 });

describe("logicalOfTime", () => {
  const candles = [bar(0), bar(60), bar(120)];

  it("places a moment within its bar, which opens at the bar's left edge", () => {
    expect(logicalOfTime(candles, 60, 0)).toBe(-0.5);
    expect(logicalOfTime(candles, 60, 30)).toBe(0);
    expect(logicalOfTime(candles, 60, 60)).toBe(0.5);
  });

  it("continues the bars before the first and after the last one", () => {
    expect(logicalOfTime(candles, 60, -60)).toBe(-1.5);
    expect(logicalOfTime(candles, 60, 150)).toBe(2);
    expect(logicalOfTime(candles, 60, 300)).toBe(4.5);
  });

  it("spreads a gap between two bars over the space between them", () => {
    expect(logicalOfTime([bar(0), bar(60), bar(600)], 60, 330)).toBeCloseTo(1, 9);
  });
});

describe("heatColor", () => {
  it("runs from a faint dark colour to an opaque bright one", () => {
    const [first, last] = [HEAT_RAMP[0], HEAT_RAMP[HEAT_RAMP.length - 1]];
    expect(heatColor(0)).toBe(`rgba(${first.join(", ")}, 0.120)`);
    expect(heatColor(1)).toBe(`rgba(${last.join(", ")}, 0.850)`);
    expect(heatColor(3)).toBe(heatColor(1));
  });
});

type Rect = { color: string; x: number; y: number; width: number; height: number };

/**
 * A chart of 10 px per bar (bar i spans i*10 to i*10+10) and 2 px per price unit (price 200 at the
 * top, 0 at the bottom of a 400 px pane), and a canvas that records the rectangles drawn. Like
 * lightweight-charts, the time scale converts whole bar positions only and returns 0 otherwise.
 */
function paint(indicator: RenderedIndicator, candles: Candle[], barSeconds = 60): Rect[] {
  const timeScale = {
    width: () => 400,
    logicalToCoordinate: (logical: number) => (Number.isInteger(logical) ? (logical + 0.5) * 10 : 0),
    subscribeVisibleLogicalRangeChange: vi.fn(),
    unsubscribeVisibleLogicalRangeChange: vi.fn(),
  };
  const chart = { timeScale: () => timeScale } as unknown as IChartApi;
  let primitive: ISeriesPrimitive<Time> | null = null;
  const series = {
    attachPrimitive: (attached: ISeriesPrimitive<Time>) => {
      primitive = attached;
    },
    detachPrimitive: vi.fn(),
    priceToCoordinate: (price: number) => (200 - price) * 2,
    coordinateToPrice: (y: number) => 200 - y / 2,
  } as unknown as ISeriesApi<SeriesType>;
  const layer = new HeatmapLayer(chart);
  layer.attachTo(series);
  layer.update([indicator], candles, barSeconds);

  const rects: Rect[] = [];
  const context = {
    fillStyle: "",
    fillRect(x: number, y: number, width: number, height: number) {
      rects.push({ color: this.fillStyle, x, y, width, height });
    },
  };
  const view = (primitive as unknown as ISeriesPrimitive<Time>).paneViews!()[0];
  const renderer = view.renderer()!;
  renderer.drawBackground!({
    useMediaCoordinateSpace: (draw: (scope: { context: typeof context; mediaSize: { width: number; height: number } }) => void) =>
      draw({ context, mediaSize: { width: 400, height: 400 } }),
  } as never);
  return rects;
}

function heatmapIndicator(type: string, heatmap: Heatmap): RenderedIndicator {
  const definition = findIndicator(type)!;
  const config = createIndicatorConfig(definition, "heat");
  return { config: { ...config, inputs: { ...config.inputs, contrast: 1 } }, definition, output: { plots: {} }, heatmap };
}

// Buckets of 1: 98 is weak, 99 and 100 equally strong, 101 (above the price) the strongest; 97 is
// too weak to draw.
const column = (time: number): HeatmapColumn => ({ time, step: 1, lowerFrom: 97, lower: [0.04, 0.5, 1, 1], upperFrom: 101, upper: [2] });

describe("HeatmapLayer", () => {
  it("draws one rectangle per run of equally strong buckets and stretches the open levels to the edge", () => {
    const rects = paint(heatmapIndicator("liqHeatmap", { columns: [column(0), column(60)], period: 60, extendLast: true }), [bar(0), bar(60), bar(120)]);

    expect(rects).toHaveLength(6);
    const [weak, merged, strongest] = rects;
    expect(weak).toMatchObject({ x: 0, width: 10, y: 202, height: 2, color: heatColor(6 / 24) });
    expect(merged).toMatchObject({ x: 0, width: 10, y: 198, height: 4, color: heatColor(12 / 24) });
    expect(strongest).toMatchObject({ x: 0, width: 10, y: 196, height: 2, color: heatColor(1) });
    expect(rects.slice(3).every((rect) => rect.x === 10 && rect.width === 390)).toBe(true);
  });

  it("fills a bar with the shorter columns inside it, edge to edge on whole pixels", () => {
    const quarters = [0, 900, 1800, 2700].map(column);
    const rects = paint(heatmapIndicator("liqHeatmap", { columns: quarters, period: 900, extendLast: false }), [bar(0), bar(3600)], 3600);

    const strongest = rects.filter((rect) => rect.y === 196);
    expect(strongest.map((rect) => [rect.x, rect.width])).toEqual([
      [0, 3],
      [3, 2],
      [5, 3],
      [8, 2],
    ]);
  });

  it("draws no column after the last bar during a replay", () => {
    const rects = paint(heatmapIndicator("liqHeatmap", { columns: [column(0), column(60), column(120)], period: 60, extendLast: true }), [bar(0), bar(60)]);

    expect(rects).toHaveLength(6);
    expect(rects.slice(3).every((rect) => rect.x === 10 && rect.width === 10)).toBe(true);
  });

  it("colours the order book's bids and asks with their plot colours", () => {
    const rects = paint(heatmapIndicator("bookHeatmap", { columns: [column(0)], period: 60, extendLast: false }), [bar(0), bar(60)]);

    expect(rects.map((rect) => rect.color.slice(0, rect.color.lastIndexOf(",")))).toEqual(["rgba(38, 166, 154", "rgba(38, 166, 154", "rgba(239, 83, 80"]);
  });

  it("draws nothing without data", () => {
    const definition = findIndicator("liqHeatmap")!;
    const indicator: RenderedIndicator = { config: createIndicatorConfig(definition, "heat"), definition, output: { plots: {} } };

    expect(paint(indicator, [bar(0)])).toEqual([]);
  });
});
