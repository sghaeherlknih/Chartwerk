import type { IChartApi, ISeriesApi, ISeriesPrimitive, SeriesType, Time } from "lightweight-charts";
import { describe, expect, it, vi } from "vitest";
import { HEAT_RAMP, HeatmapLayer, cellIntensity, columnRuns, heatColor, logicalOfTime } from "@/components/chart/heatmap-layer";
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

describe("cellIntensity", () => {
  it("measures a value against the full-strength value", () => {
    expect(cellIntensity(50, 100, 1)).toBe(0.5);
    expect(cellIntensity(100, 100, 1)).toBe(1);
    expect(cellIntensity(900, 100, 1)).toBe(1);
  });

  it("lifts the weaker cells with a higher contrast", () => {
    expect(cellIntensity(25, 100, 2)).toBeCloseTo(0.5, 12);
    expect(cellIntensity(25, 100, 0.5)).toBeCloseTo(0.0625, 12);
    expect(cellIntensity(100, 100, 5)).toBe(1);
  });

  it("is nothing without a value or a scale", () => {
    expect(cellIntensity(0, 100, 1)).toBe(0);
    expect(cellIntensity(-5, 100, 1)).toBe(0);
    expect(cellIntensity(5, 0, 1)).toBe(0);
  });
});

// Buckets of 1: 98 is weak, 99 and 100 equally strong, 101 (above the price) the strongest; 97 is
// too weak to draw. Full strength is 2.
const column = (time: number, upper = 2): HeatmapColumn => ({ time, step: 1, lowerFrom: 97, lower: [0.04, 0.5, 1, 1], upperFrom: 101, upper: [upper] });
const REFERENCE = 2;

describe("columnRuns", () => {
  it("joins neighbouring buckets of one strength and leaves out the faint ones", () => {
    // [first cell, cell after the last, level * 2 + side]
    expect(Array.from(columnRuns(column(0), 1, REFERENCE, 1))).toEqual([98, 99, 12, 99, 101, 24, 101, 102, 49]);
  });

  it("takes the strongest bucket of a cell of several buckets", () => {
    // Cells of four buckets: 96 to 99 and 100 to 103.
    expect(Array.from(columnRuns(column(0), 4, REFERENCE, 1))).toEqual([24, 26, 24, 25, 26, 49]);
  });

  it("has no runs for an empty column", () => {
    expect(columnRuns({ time: 0, step: 1, lowerFrom: 0, lower: [], upperFrom: 0, upper: [] }, 1, REFERENCE, 1)).toHaveLength(0);
  });
});

type Rect = { color: string; x: number; y: number; width: number; height: number };

/**
 * A chart of 10 px per bar (bar i spans i*10 to i*10+10) and, unless given otherwise, 2 px per
 * price unit with price 200 at the top of a 400 px pane, and a canvas that records the rectangles
 * drawn. Like lightweight-charts, the time scale converts whole bar positions only and returns 0
 * otherwise.
 */
function paint(indicator: RenderedIndicator, candles: Candle[], barSeconds = 60, scale = { top: 200, pixelsPerUnit: 2 }): Rect[] {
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
    priceToCoordinate: (price: number) => (scale.top - price) * scale.pixelsPerUnit,
    coordinateToPrice: (y: number) => scale.top - y / scale.pixelsPerUnit,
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

function heatmapIndicator(type: string, heatmap: Omit<Heatmap, "reference">): RenderedIndicator {
  const definition = findIndicator(type)!;
  const config = createIndicatorConfig(definition, "heat");
  return { config: { ...config, inputs: { ...config.inputs, contrast: 1 } }, definition, output: { plots: {} }, heatmap: { ...heatmap, reference: REFERENCE } };
}

describe("HeatmapLayer", () => {
  it("draws one rectangle per run of equally strong buckets, across equal columns and on to the edge", () => {
    const rects = paint(heatmapIndicator("liqHeatmap", { columns: [column(0), column(60)], period: 60, extendLast: true }), [bar(0), bar(60), bar(120)]);

    expect(rects).toHaveLength(3);
    const [weak, merged, strongest] = rects;
    expect(weak).toMatchObject({ x: 0, width: 400, y: 202, height: 2, color: heatColor(6 / 24) });
    expect(merged).toMatchObject({ x: 0, width: 400, y: 198, height: 4, color: heatColor(12 / 24) });
    expect(strongest).toMatchObject({ x: 0, width: 400, y: 196, height: 2, color: heatColor(1) });
  });

  it("starts a new rectangle only where a cell changes", () => {
    const rects = paint(heatmapIndicator("liqHeatmap", { columns: [column(0), column(60, 1)], period: 60, extendLast: false }), [bar(0), bar(60), bar(120)]);

    expect(rects.filter((rect) => rect.y === 196).map((rect) => [rect.x, rect.width, rect.color])).toEqual([
      [0, 10, heatColor(1)],
      [10, 10, heatColor(12 / 24)],
    ]);
    expect(rects.filter((rect) => rect.y !== 196).map((rect) => [rect.x, rect.width])).toEqual([
      [0, 20],
      [0, 20],
    ]);
  });

  it("keeps the colour of a cell whatever part is in view", () => {
    const heatmap = { columns: [column(0)], period: 60, extendLast: false };
    // Zoomed in on 97 to 100.9: the strongest cell (101) is out of view.
    const rects = paint(heatmapIndicator("liqHeatmap", heatmap), [bar(0), bar(60)], 60, { top: 100.9, pixelsPerUnit: 100 });

    expect(rects.map((rect) => rect.color)).toEqual([heatColor(6 / 24), heatColor(12 / 24)]);
  });

  it("draws buckets too low to see together, coloured by the strongest of them", () => {
    // Half a pixel per bucket: cells of four buckets, 96 to 99 and 100 to 103.
    const rects = paint(heatmapIndicator("liqHeatmap", { columns: [column(0)], period: 60, extendLast: false }), [bar(0), bar(60)], 60, { top: 200, pixelsPerUnit: 0.5 });

    expect(rects).toEqual([
      { color: heatColor(12 / 24), x: 0, width: 10, y: 48, height: 4 },
      { color: heatColor(1), x: 0, width: 10, y: 48, height: 2 },
    ]);
  });

  it("fills a bar with the shorter columns inside it, edge to edge on whole pixels", () => {
    const quarters = [0, 900, 1800, 2700].map((time, index) => column(time, index % 2 === 0 ? 2 : 1));
    const rects = paint(heatmapIndicator("liqHeatmap", { columns: quarters, period: 900, extendLast: false }), [bar(0), bar(3600)], 3600);

    const strongest = rects.filter((rect) => rect.y === 196);
    expect(strongest.map((rect) => [rect.x, rect.width])).toEqual([
      [0, 3],
      [3, 2],
      [5, 3],
      [8, 2],
    ]);
  });

  it("stretches the open levels to the edge even when columns are narrower than a pixel", () => {
    // One-minute columns in hourly bars of 10 px: six columns share a pixel.
    const minutes = Array.from({ length: 62 }, (_, index) => column(index * 60, index % 2 === 0 ? 2 : 1));
    const rects = paint(heatmapIndicator("liqHeatmap", { columns: minutes, period: 60, extendLast: true }), [bar(0), bar(3600)], 3600);

    const strongest = rects.filter((rect) => rect.y === 196).sort((a, b) => a.x - b.x);
    expect(strongest[0].x).toBe(0);
    for (let i = 1; i < strongest.length; i++) {
      expect(strongest[i].x, "neither seam nor overlap").toBe(strongest[i - 1].x + strongest[i - 1].width);
    }
    const last = strongest[strongest.length - 1];
    expect(last.x + last.width).toBe(400);
    expect(last.color, "the open levels are those of the newest column").toBe(heatColor(12 / 24));
  });

  it("ends a column where the next one begins", () => {
    // The second column begins 20 seconds into the first one's minute.
    const rects = paint(heatmapIndicator("liqHeatmap", { columns: [column(0), column(20, 1)], period: 60, extendLast: false }), [bar(0), bar(60)], 60);

    expect(rects.filter((rect) => rect.y === 196).map((rect) => [rect.x, rect.width])).toEqual([
      [0, 3],
      [3, 10],
    ]);
  });

  it("draws no column after the last bar during a replay", () => {
    const rects = paint(heatmapIndicator("liqHeatmap", { columns: [column(0), column(60), column(120)], period: 60, extendLast: true }), [bar(0), bar(60)]);

    expect(rects).toHaveLength(3);
    expect(rects.every((rect) => rect.x === 0 && rect.width === 20)).toBe(true);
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
