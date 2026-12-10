import { render } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { IndicatorLayer } from "@/components/chart/indicator-layer";
import { PriceChart, type ChartDrawings } from "@/components/chart/price-chart";
import type { Candle, ChartType, ScaleMode } from "@/features/chart/types";

// lightweight-charts draws on canvas, which jsdom lacks; the fake records what the component asks of it.
const fake = vi.hoisted(() => {
  type Mock = ReturnType<typeof vi.fn>;
  type FakeSeries = {
    kind: string;
    options: Record<string, unknown>;
    setData: Mock;
    update: Mock;
    applyOptions: Mock;
    attachPrimitive: Mock;
    detachPrimitive: Mock;
    priceToCoordinate: Mock;
    coordinateToPrice: Mock;
    createPriceLine: Mock;
    removePriceLine: Mock;
  };
  const state = {
    series: [] as FakeSeries[],
    removed: [] as FakeSeries[],
    visibleRange: { from: 5, to: 50 } as { from: number; to: number } | null,
    setVisibleLogicalRange: vi.fn(),
    priceScaleOptions: vi.fn(),
    autoScale: true,
    applyOptions: vi.fn(),
    remove: vi.fn(),
    rangeHandlers: [] as ((range: { from: number; to: number } | null) => void)[],
    crosshairHandler: null as ((param: { time?: number }) => void) | null,
    clickHandler: null as ((param: { time?: number }) => void) | null,
    doubleClickHandler: null as ((param: { paneIndex?: number }) => void) | null,
    markerApis: [] as { series: unknown; setMarkers: ReturnType<typeof vi.fn> }[],
  };
  const chart = {
    addSeries: (definition: { kind: string }, options: Record<string, unknown> = {}) => {
      const series = {
        kind: definition.kind,
        options,
        setData: vi.fn(),
        update: vi.fn(),
        applyOptions: vi.fn(),
        attachPrimitive: vi.fn(),
        detachPrimitive: vi.fn(),
        priceToCoordinate: vi.fn(() => 0),
        coordinateToPrice: vi.fn(() => 0),
        createPriceLine: vi.fn((options: Record<string, unknown>) => ({ options })),
        removePriceLine: vi.fn(),
      };
      state.series.push(series);
      return series;
    },
    removeSeries: (series: FakeSeries) => state.removed.push(series),
    priceScale: () => ({
      applyOptions: (options: { mode?: number; autoScale?: boolean }) => {
        state.priceScaleOptions(options);
        if (options.autoScale !== undefined) state.autoScale = options.autoScale;
        // Like the library: the percentage mode switches auto scaling on.
        if (options.mode === 2) state.autoScale = true;
      },
      options: () => ({ autoScale: state.autoScale }),
      width: () => 0,
    }),
    panes: () => [{ setStretchFactor: vi.fn(), getSeries: () => state.series }],
    removePane: vi.fn(),
    applyOptions: state.applyOptions,
    subscribeCrosshairMove: (handler: typeof state.crosshairHandler) => (state.crosshairHandler = handler),
    unsubscribeCrosshairMove: vi.fn(),
    subscribeClick: (handler: typeof state.clickHandler) => (state.clickHandler = handler),
    unsubscribeClick: vi.fn(),
    subscribeDblClick: (handler: typeof state.doubleClickHandler) => (state.doubleClickHandler = handler),
    unsubscribeDblClick: vi.fn(),
    timeScale: () => ({
      subscribeVisibleLogicalRangeChange: (handler: (typeof state.rangeHandlers)[number]) => state.rangeHandlers.push(handler),
      unsubscribeVisibleLogicalRangeChange: vi.fn(),
      getVisibleLogicalRange: () => state.visibleRange,
      setVisibleLogicalRange: state.setVisibleLogicalRange,
      logicalToCoordinate: () => 0,
      coordinateToLogical: () => 0,
      width: () => 800,
    }),
    remove: state.remove,
  };
  return { state, chart };
});

vi.mock("lightweight-charts", () => ({
  createChart: () => fake.chart,
  createSeriesMarkers: (series: unknown) => {
    const api = { series, setMarkers: vi.fn() };
    fake.state.markerApis.push(api);
    return api;
  },
  CandlestickSeries: { kind: "Candlestick" },
  BarSeries: { kind: "Bar" },
  LineSeries: { kind: "Line" },
  AreaSeries: { kind: "Area" },
  BaselineSeries: { kind: "Baseline" },
  HistogramSeries: { kind: "Histogram" },
  CrosshairMode: { Normal: 0 },
  LineType: { WithSteps: 1 },
  LineStyle: { Solid: 0, Dotted: 1, Dashed: 2 },
  PriceScaleMode: { Normal: 0, Logarithmic: 1, Percentage: 2 },
}));

function bar(time: number, close = 100): Candle {
  return { time, open: 100, high: 110, low: 90, close, volume: 3 };
}

type Props = {
  onClick?: (time: number | null) => void;
  onAutoScale?: (autoScale: boolean) => void;
  autoScale?: boolean;
  candles: Candle[];
  chartType?: ChartType;
  scaleMode?: ScaleMode;
  onHover?: (t: number | null) => void;
  onEdge?: () => void;
  levels?: { id: string; price: number; title: string; color?: string; style?: "solid" | "dashed" | "dotted" }[];
  markers?: { time: number; position: "aboveBar" | "belowBar"; shape: "arrowUp" | "arrowDown" | "circle"; color: string; text?: string }[];
};

const DRAWINGS: ChartDrawings = {
  symbol: "BTCUSDT",
  items: [],
  selectedId: null,
  hidden: false,
  tool: null,
  magnet: false,
  barSeconds: 60,
  labels: { target: "T", stop: "S", ratio: "R", leftShoulder: "LS", head: "H", rightShoulder: "RS", bars: String, duration: String, percent: String, angle: String },
  onCreate: () => {},
  onChange: () => {},
  onSelect: () => {},
};

function ui({ candles, chartType = "candles", scaleMode = "normal", onHover = () => {}, onEdge = () => {}, levels, markers, onClick, onAutoScale, autoScale = true }: Props) {
  return (
    <NextIntlClientProvider locale="de" messages={{}}>
      <PriceChart
        candles={candles}
        drawings={DRAWINGS}
        levels={levels}
        markers={markers}
        onChartClick={onClick}
        onAutoScaleChange={onAutoScale}
        chartType={chartType}
        scaleMode={scaleMode}
        autoScale={autoScale}
        pricePrecision={2}
        showSeconds={false}
        onHover={onHover}
        indicators={[]}
        onReachHistoryEdge={onEdge}
      />
    </NextIntlClientProvider>
  );
}

const mainSeries = () => fake.state.series.filter((series) => series.kind !== "Histogram").at(-1)!;
const volumeSeries = () => fake.state.series.find((series) => series.kind === "Histogram")!;

// jsdom does not resolve the page's CSS variables, so the design tokens are supplied here.
const TOKENS: Record<string, string> = {
  "--market-up": "#26a69a",
  "--market-down": "#ef5350",
  "--primary": "#f9ad2b",
  "--border": "#1c2430",
  "--muted-foreground": "#8a94a4",
  "--background": "#07090d",
};

describe("PriceChart", () => {
  beforeEach(() => {
    fake.state.series = [];
    fake.state.removed = [];
    fake.state.visibleRange = { from: 5, to: 50 };
    fake.state.rangeHandlers = [];
    fake.state.markerApis = [];
    fake.state.autoScale = true;
    vi.clearAllMocks();
    vi.spyOn(window, "getComputedStyle").mockReturnValue({
      getPropertyValue: (name: string) => TOKENS[name] ?? "",
    } as CSSStyleDeclaration);
  });

  it("draws candles and volume with the full series first", () => {
    render(ui({ candles: [bar(60), bar(120, 95)] }));

    expect(mainSeries().kind).toBe("Candlestick");
    expect(mainSeries().setData).toHaveBeenCalledWith([
      { time: 60, open: 100, high: 110, low: 90, close: 100 },
      { time: 120, open: 100, high: 110, low: 90, close: 95 },
    ]);
    const volumes = volumeSeries().setData.mock.calls[0][0] as { value: number; color: string }[];
    expect(volumes.map((point) => point.value)).toEqual([3, 3]);
    expect(volumes[0].color).toBe("#26a69a55");
    expect(volumes[1].color).toBe("#ef535055");
  });

  it("updates only the last bar for live ticks", () => {
    const { rerender } = render(ui({ candles: [bar(60), bar(120)] }));

    rerender(ui({ candles: [bar(60), bar(120, 105)] }));
    rerender(ui({ candles: [bar(60), bar(120, 105), bar(180, 106)] }));

    expect(mainSeries().setData).toHaveBeenCalledTimes(1);
    expect(mainSeries().update).toHaveBeenNthCalledWith(1, { time: 120, open: 100, high: 110, low: 90, close: 105 });
    expect(mainSeries().update).toHaveBeenNthCalledWith(2, { time: 180, open: 100, high: 110, low: 90, close: 106 });
  });

  it("redraws instead of updating when newer bars disappear (replay going back)", () => {
    const { rerender } = render(ui({ candles: [bar(60), bar(120), bar(180)] }));

    rerender(ui({ candles: [bar(60), bar(120)] }));
    rerender(ui({ candles: [bar(60), bar(120, 101)] }));

    expect(mainSeries().update).toHaveBeenCalledTimes(1);
    expect(mainSeries().update).toHaveBeenCalledWith({ time: 120, open: 100, high: 110, low: 90, close: 101 });
    expect(mainSeries().setData).toHaveBeenCalledTimes(2);
    expect(mainSeries().setData).toHaveBeenLastCalledWith([
      { time: 60, open: 100, high: 110, low: 90, close: 100 },
      { time: 120, open: 100, high: 110, low: 90, close: 100 },
    ]);
  });

  it("keeps the view on the same bars when older history is prepended", () => {
    const { rerender } = render(ui({ candles: [bar(120), bar(180)] }));

    rerender(ui({ candles: [bar(0), bar(60), bar(120), bar(180)] }));

    expect(mainSeries().setData).toHaveBeenCalledTimes(2);
    expect(fake.state.setVisibleLogicalRange).toHaveBeenCalledWith({ from: 7, to: 52 });
  });

  it("swaps the series when the chart style changes", () => {
    const { rerender } = render(ui({ candles: [bar(60)] }));
    const candles = mainSeries();

    rerender(ui({ candles: [bar(60)], chartType: "line" }));

    expect(fake.state.removed).toContain(candles);
    expect(mainSeries().kind).toBe("Line");
    expect(mainSeries().setData).toHaveBeenCalledWith([{ time: 60, value: 100 }]);
  });

  it("keeps volume profiles, heatmaps and drawings on the main series when the chart style changes", () => {
    const { rerender } = render(ui({ candles: [bar(60)] }));
    const candles = mainSeries();
    const primitives = candles.attachPrimitive.mock.calls.map(([primitive]) => primitive);
    expect(primitives).toHaveLength(3);

    rerender(ui({ candles: [bar(60)], chartType: "area" }));

    expect(candles.detachPrimitive.mock.calls.map(([primitive]) => primitive)).toEqual(expect.arrayContaining(primitives));
    expect(mainSeries().attachPrimitive.mock.calls.map(([primitive]) => primitive)).toEqual(primitives);
    expect(volumeSeries().attachPrimitive).not.toHaveBeenCalled();
  });

  it("draws active alerts as dashed price lines and keeps them on a new series", () => {
    const levels = [{ id: "a", price: 105, title: "Alarm" }];
    const { rerender } = render(ui({ candles: [bar(60)], levels: [...levels, { id: "p", price: 99, title: "Position", color: "#38bdf8", style: "solid" as const }] }));
    const candles = mainSeries();
    expect(candles.createPriceLine).toHaveBeenCalledWith({ price: 105, color: "#f9ad2b", lineWidth: 1, lineStyle: 2, axisLabelVisible: true, title: "Alarm" });
    expect(candles.createPriceLine).toHaveBeenCalledWith({ price: 99, color: "#38bdf8", lineWidth: 1, lineStyle: 0, axisLabelVisible: true, title: "Position" });

    rerender(ui({ candles: [bar(60)], chartType: "line", levels }));
    expect(mainSeries().createPriceLine).toHaveBeenCalledTimes(1);
    expect(candles.removePriceLine).not.toHaveBeenCalled();

    const line = mainSeries().createPriceLine.mock.results[0].value;
    rerender(ui({ candles: [bar(60)], chartType: "line", levels: [] }));
    expect(mainSeries().removePriceLine).toHaveBeenCalledWith(line);
  });

  it("draws Heikin Ashi bars instead of raw candles", () => {
    render(ui({ candles: [bar(60, 110)], chartType: "heikinAshi" }));

    const [point] = mainSeries().setData.mock.calls[0][0] as { close: number }[];
    expect(point.close).toBe((100 + 110 + 90 + 110) / 4);
  });

  it("applies the price scale mode", () => {
    render(ui({ candles: [bar(60)], scaleMode: "log" }));

    expect(fake.state.priceScaleOptions).toHaveBeenCalledWith({ mode: 1, autoScale: true });
  });

  it("reports hover times and the history edge", () => {
    const onHover = vi.fn();
    const onEdge = vi.fn();
    render(ui({ candles: [bar(60)], onHover, onEdge }));

    fake.state.crosshairHandler?.({ time: 60 });
    fake.state.crosshairHandler?.({});
    fake.state.rangeHandlers.forEach((handler) => handler({ from: 100, to: 200 }));
    fake.state.rangeHandlers.forEach((handler) => handler({ from: 3, to: 80 }));

    expect(onHover).toHaveBeenNthCalledWith(1, 60);
    expect(onHover).toHaveBeenNthCalledWith(2, null);
    expect(onEdge).toHaveBeenCalledTimes(1);
  });

  it("shows bar markers and keeps them on a new series", () => {
    const markers = [{ time: 60, position: "belowBar" as const, shape: "arrowUp" as const, color: "#26a69a", text: "Long" }];
    const { rerender } = render(ui({ candles: [bar(60)], markers }));

    expect(fake.state.markerApis).toHaveLength(1);
    expect(fake.state.markerApis[0].series).toBe(mainSeries());
    expect(fake.state.markerApis[0].setMarkers).toHaveBeenLastCalledWith([{ time: 60, position: "belowBar", shape: "arrowUp", color: "#26a69a", text: "Long" }]);

    rerender(ui({ candles: [bar(60)], chartType: "line", markers }));
    expect(fake.state.markerApis).toHaveLength(2);
    expect(fake.state.markerApis[1].series).toBe(mainSeries());
    rerender(ui({ candles: [bar(60)], chartType: "line", markers: [] }));
    expect(fake.state.markerApis[1].setMarkers).toHaveBeenLastCalledWith([]);
  });

  it("reports chart clicks with the bar time", () => {
    const onClick = vi.fn();
    render(ui({ candles: [bar(60)], onClick }));

    fake.state.clickHandler?.({ time: 60 });
    fake.state.clickHandler?.({});

    expect(onClick).toHaveBeenNthCalledWith(1, 60);
    expect(onClick).toHaveBeenNthCalledWith(2, null);
  });

  it("enlarges the indicator pane that was double clicked or tapped", () => {
    const toggle = vi.spyOn(IndicatorLayer.prototype, "toggleEnlarged");
    render(ui({ candles: [bar(60)] }));

    fake.state.doubleClickHandler?.({ paneIndex: 2 });
    fake.state.doubleClickHandler?.({});

    expect(toggle).toHaveBeenCalledExactlyOnceWith(2);
    toggle.mockRestore();
  });

  it("turns auto scaling on when the candles arrive after it was switched off while loading", () => {
    const onAutoScale = vi.fn();
    // The page renders with the defaults first; the saved "off" arrives before the candles.
    const { rerender } = render(ui({ candles: [], autoScale: true, onAutoScale }));
    rerender(ui({ candles: [], autoScale: false, onAutoScale }));
    expect(onAutoScale).not.toHaveBeenCalled();

    rerender(ui({ candles: [bar(60), bar(120)], autoScale: false, onAutoScale }));

    expect(fake.state.priceScaleOptions).toHaveBeenLastCalledWith({ autoScale: true });
    expect(onAutoScale).toHaveBeenCalledExactlyOnceWith(true);
  });

  it("starts every new main series with auto scaling, because a manual price range is not kept", () => {
    const onAutoScale = vi.fn();
    const { rerender } = render(ui({ candles: [bar(60)], autoScale: false, onAutoScale }));

    // Without a range the candles and the price axis would stay empty, so auto scaling comes first.
    const enabled = fake.state.priceScaleOptions.mock.calls.findIndex(([options]) => options.autoScale === true && !("mode" in options));
    expect(enabled).toBeGreaterThanOrEqual(0);
    expect(fake.state.priceScaleOptions.mock.invocationCallOrder[enabled]).toBeLessThan(mainSeries().setData.mock.invocationCallOrder[0]);
    expect(onAutoScale).toHaveBeenCalledTimes(1);
    expect(onAutoScale).toHaveBeenCalledWith(true);

    // The parent takes it over; switching it off again keeps it off for live data.
    rerender(ui({ candles: [bar(60)], autoScale: true, onAutoScale }));
    rerender(ui({ candles: [bar(60)], autoScale: false, onAutoScale }));
    rerender(ui({ candles: [bar(60), bar(120)], autoScale: false, onAutoScale }));
    expect(fake.state.priceScaleOptions).toHaveBeenLastCalledWith({ autoScale: false });
    expect(onAutoScale).toHaveBeenCalledTimes(1);

    // Another chart type replaces the series, which loses the manual range.
    rerender(ui({ candles: [bar(60), bar(120)], chartType: "line", autoScale: false, onAutoScale }));
    expect(fake.state.priceScaleOptions).toHaveBeenLastCalledWith({ autoScale: true });
    expect(onAutoScale).toHaveBeenCalledTimes(2);
  });

  it("sets the scale mode only when it changes and reports when the library turned auto scaling on", () => {
    const onAutoScale = vi.fn();
    const { rerender } = render(ui({ candles: [bar(60)], onAutoScale }));
    rerender(ui({ candles: [bar(60)], autoScale: false, onAutoScale }));
    expect(fake.state.priceScaleOptions).toHaveBeenLastCalledWith({ autoScale: false });

    rerender(ui({ candles: [bar(60)], autoScale: false, scaleMode: "percent", onAutoScale }));

    expect(fake.state.priceScaleOptions).toHaveBeenLastCalledWith({ mode: 2, autoScale: false });
    expect(onAutoScale).toHaveBeenLastCalledWith(true);
  });

  it("reports when an axis gesture switched auto scaling off or on", async () => {
    const onAutoScale = vi.fn();
    const { container } = render(ui({ candles: [bar(60)], onAutoScale }));
    const chartElement = container.firstElementChild!;

    fake.state.autoScale = false;
    chartElement.dispatchEvent(new Event("pointerup", { bubbles: true }));
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(onAutoScale).toHaveBeenLastCalledWith(false);

    fake.state.autoScale = true;
    chartElement.dispatchEvent(new Event("dblclick", { bubbles: true }));
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(onAutoScale).toHaveBeenLastCalledWith(true);

    chartElement.dispatchEvent(new Event("pointerup", { bubbles: true }));
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(onAutoScale).toHaveBeenCalledTimes(2);
  });

  it("removes the chart on unmount", () => {
    const { unmount } = render(ui({ candles: [bar(60)] }));

    unmount();

    expect(fake.state.remove).toHaveBeenCalled();
  });
});
