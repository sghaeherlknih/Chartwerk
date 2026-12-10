import { beforeEach, describe, expect, it, vi } from "vitest";
import { barTimes, IndicatorLayer } from "@/components/chart/indicator-layer";
import type { Candle } from "@/features/chart/types";
import { createIndicatorConfig, findIndicator } from "@/features/indicators/registry";
import type { RenderedIndicator } from "@/features/indicators/types";

vi.mock("lightweight-charts", () => ({
  LineSeries: { kind: "Line" },
  HistogramSeries: { kind: "Histogram" },
  LineStyle: { Dashed: 2 },
}));

type FakeSeries = {
  kind: string;
  pane: number;
  options: Record<string, unknown>;
  setData: ReturnType<typeof vi.fn>;
  update: ReturnType<typeof vi.fn>;
  createPriceLine: ReturnType<typeof vi.fn>;
  removePriceLine: ReturnType<typeof vi.fn>;
  attachPrimitive: ReturnType<typeof vi.fn>;
  detachPrimitive: ReturnType<typeof vi.fn>;
};

function fakeChart() {
  const series: FakeSeries[] = [];
  const removed: FakeSeries[] = [];
  const stretch = vi.fn();
  /** The last height share set per pane. */
  const heights = new Map<number, number>();
  const removePane = vi.fn();
  const chart = {
    addSeries: (definition: { kind: string }, options: Record<string, unknown>, pane: number) => {
      const created: FakeSeries = {
        kind: definition.kind,
        pane,
        options,
        setData: vi.fn(),
        update: vi.fn(),
        createPriceLine: vi.fn((line: unknown) => line),
        removePriceLine: vi.fn(),
        attachPrimitive: vi.fn(),
        detachPrimitive: vi.fn(),
      };
      series.push(created);
      return created;
    },
    removeSeries: (target: FakeSeries) => {
      removed.push(target);
      series.splice(series.indexOf(target), 1);
    },
    panes: () => {
      const count = Math.max(1, ...series.map((s) => s.pane + 1));
      return Array.from({ length: count }, (_, index) => ({
        setStretchFactor: (factor: number) => {
          stretch(factor);
          heights.set(index, factor);
        },
        getSeries: () => series.filter((s) => s.pane === index),
      }));
    },
    removePane,
  };
  const paneHeights = () => Array.from({ length: Math.max(1, ...series.map((s) => s.pane + 1)) }, (_, index) => heights.get(index));
  return { chart, series, removed, stretch, paneHeights, removePane };
}

function bars(count: number): Candle[] {
  return Array.from({ length: count }, (_, i) => ({ time: 1000 + i * 60, open: 100 + i, high: 102 + i, low: 98 + i, close: 101 + i, volume: 5 }));
}

function rendered(type: string, candles: Candle[], overrides: Partial<RenderedIndicator["config"]> = {}): RenderedIndicator {
  const definition = findIndicator(type)!;
  const config = { ...createIndicatorConfig(definition, `${type}-id`), ...overrides };
  return { config, definition, output: definition.compute(candles, config.inputs) };
}

describe("IndicatorLayer", () => {
  let fake: ReturnType<typeof fakeChart>;
  let layer: IndicatorLayer;

  beforeEach(() => {
    fake = fakeChart();
    layer = new IndicatorLayer(fake.chart as never, "de", 2);
  });

  it("draws overlays on the price pane and each oscillator in its own pane", () => {
    const candles = bars(60);

    layer.sync([rendered("sma", candles), rendered("rsi", candles), rendered("macd", candles)], candles, false);

    expect(fake.series.filter((s) => s.pane === 0)).toHaveLength(1);
    expect(fake.series.filter((s) => s.pane === 1).map((s) => s.kind)).toEqual(["Line"]);
    expect(fake.series.filter((s) => s.pane === 2).map((s) => s.kind)).toEqual(["Histogram", "Line", "Line"]);
    expect(fake.stretch).toHaveBeenCalledWith(3);
  });

  it("puts joined indicators into the pane of the pane indicator before them", () => {
    const candles = bars(60);

    layer.sync(
      [
        rendered("funding", candles, { pane: "above" }),
        rendered("rsi", candles),
        rendered("sma", candles),
        rendered("premium", candles, { pane: "above" }),
        rendered("macd", candles),
        rendered("cvd", candles, { pane: "aboveOwnScale" }),
      ],
      candles,
      false,
    );

    const byPane = (pane: number) => fake.series.filter((s) => s.pane === pane);
    expect(byPane(1), "the first has no pane above to join").toHaveLength(1);
    expect(byPane(2), "RSI and premium; the overlay in between does not count").toHaveLength(2);
    expect(byPane(3).map((s) => s.options.priceScaleId)).toEqual([undefined, undefined, undefined, "cvd-id"]);
    expect(byPane(3).map((s) => s.options.lastValueVisible), "no label on the other indicator's axis").toEqual([true, true, true, false]);
    expect(byPane(2).map((s) => s.options.priceScaleId), "same scale").toEqual([undefined, undefined]);
  });

  it("enlarges a pane, shrinks the others and brings them back", () => {
    const candles = bars(60);
    const indicators = [rendered("rsi", candles), rendered("macd", candles), rendered("funding", candles)];
    layer.sync(indicators, candles, false);

    layer.toggleEnlarged(2);
    expect(fake.paneHeights()).toEqual([3, 0.25, 3, 0.25]);

    layer.toggleEnlarged(2);
    expect(fake.paneHeights(), "the enlarged pane again").toEqual([3, 1, 1, 1]);

    layer.toggleEnlarged(3);
    layer.toggleEnlarged(0);
    expect(fake.paneHeights(), "the price pane").toEqual([3, 1, 1, 1]);
  });

  it("keeps a pane enlarged across rebuilds while its indicator is drawn", () => {
    const candles = bars(60);
    layer.sync([rendered("rsi", candles), rendered("macd", candles)], candles, false);
    layer.toggleEnlarged(2);

    layer.sync([rendered("rsi", candles, { visible: false }), rendered("macd", candles)], candles, false);
    expect(fake.paneHeights(), "MACD moved up a pane").toEqual([3, 3]);

    layer.sync([rendered("rsi", candles)], candles, false);
    expect(fake.paneHeights()).toEqual([3, 1]);
  });

  it("adds guide lines and a fixed value range for bounded oscillators", () => {
    const candles = bars(60);

    layer.sync([rendered("rsi", candles)], candles, false);

    const rsi = fake.series[0];
    expect(rsi.createPriceLine.mock.calls.map(([line]) => (line as { price: number }).price)).toEqual([30, 70]);
    const provider = rsi.options.autoscaleInfoProvider as () => { priceRange: { minValue: number; maxValue: number } };
    expect(provider().priceRange).toEqual({ minValue: 0, maxValue: 100 });
  });

  it("fills bands between their lines", () => {
    const candles = bars(60);

    layer.sync([rendered("bollinger", candles)], candles, false);

    const upper = fake.series[0];
    expect(upper.attachPrimitive).toHaveBeenCalledTimes(1);
  });

  it("writes whitespace for warm-up bars and values afterwards", () => {
    const candles = bars(30);

    layer.sync([rendered("sma", candles)], candles, false);

    const data = fake.series[0].setData.mock.calls[0][0] as { time: number; value?: number }[];
    expect(data).toHaveLength(30);
    expect(data[0]).toEqual({ time: 1000 });
    expect(data[19].value).toBeCloseTo(110.5);
  });

  it("only updates the last value on live ticks", () => {
    const candles = bars(30);
    layer.sync([rendered("sma", candles)], candles, false);
    const next = [...candles.slice(0, -1), { ...candles[29], close: 200 }];

    layer.sync([rendered("sma", next)], next, true);

    const sma = fake.series[0];
    expect(sma.setData).toHaveBeenCalledTimes(1);
    expect(sma.update).toHaveBeenCalledTimes(1);
  });

  it("redraws everything when the inputs change, even on a live tick", () => {
    const candles = bars(30);
    layer.sync([rendered("sma", candles)], candles, false);

    layer.sync([rendered("sma", candles, { inputs: { length: 5, source: "close" } })], candles, true);

    expect(fake.series[0].setData).toHaveBeenCalledTimes(2);
  });

  it("redraws everything when data from the backend arrived, even on a live tick", () => {
    const candles = bars(30);
    const funding = rendered("funding", candles);
    layer.sync([{ ...funding, output: { plots: { value: candles.map(() => 0.01) }, revision: "1" } }], candles, false);

    layer.sync([{ ...funding, output: { plots: { value: candles.map(() => 0.02) }, revision: "2" } }], candles, true);

    const series = fake.series[0];
    expect(series.setData).toHaveBeenCalledTimes(2);
    expect(series.update).not.toHaveBeenCalled();
    expect((series.setData.mock.calls[1][0] as { value: number }[])[0].value).toBe(0.02);
  });

  it("gives funding and premium a price scale with steps of 0.0001 % and labels with two significant digits", () => {
    const candles = bars(5);
    layer.sync([rendered("funding", candles)], candles, false);

    const format = fake.series[0].options.priceFormat as { minMove: number; formatter: (value: number) => string; tickmarksFormatter: (values: number[]) => string[] };
    expect(format.minMove).toBe(0.0001);
    expect(format.formatter(0.0031)).toBe("0,0031");
    expect(format.formatter(4.648)).toBe("4,65");
    expect(format.tickmarksFormatter([0.01, 0.005, 0])).toEqual(["0,010", "0,005", "0,000"]);
  });

  it("labels the axis of amounts compactly, so values in dollars keep the axis narrow", () => {
    const candles = bars(5);
    layer.sync([rendered("openInterestAll", candles)], candles, false);

    const format = fake.series[0].options.priceFormat as { formatter: (value: number) => string; tickmarksFormatter: (values: number[]) => string[] };
    expect(format.formatter(12_512_323_346.78)).toBe("12,51\u00a0Mrd.");
    expect(format.formatter(260_104.05)).toBe("260.104,05");
    expect(format.tickmarksFormatter([12_500_000_000, 12_520_000_000])).toEqual(["12,50\u00a0Mrd.", "12,52\u00a0Mrd."]);
    expect(format.tickmarksFormatter([-2_000_000, 0, 2_000_000])).toEqual(["-2\u00a0Mio.", "0", "2\u00a0Mio."]);
  });

  it("labels the price axis in the symbol's precision and redraws in another one", () => {
    const candles = bars(30);
    layer.sync([rendered("sma", candles)], candles, false);
    expect((fake.series[0].options.priceFormat as { formatter: (value: number) => string }).formatter(48111.6)).toBe("48.111,60");

    layer.setNumberFormat("en", 4);
    layer.sync([rendered("sma", candles)], candles, false);

    expect((fake.series.at(-1)!.options.priceFormat as { formatter: (value: number) => string }).formatter(48111.6)).toBe("48,111.6000");
  });

  it("rebuilds when the style changes and skips hidden indicators", () => {
    const candles = bars(30);
    layer.sync([rendered("sma", candles)], candles, false);
    const first = fake.series[0];

    layer.sync([rendered("sma", candles, { visible: false })], candles, false);

    expect(fake.removed).toContain(first);
    expect(fake.series).toHaveLength(0);
  });

  it("removes all its series and empty panes on destroy", () => {
    const candles = bars(60);
    layer.sync([rendered("rsi", candles)], candles, false);

    layer.destroy();

    expect(fake.series).toHaveLength(0);
    expect(fake.removed[0].removePriceLine).toHaveBeenCalledTimes(2);
  });
});

describe("barTimes", () => {
  it("continues the bar spacing into the future", () => {
    expect(barTimes(bars(3), 2)).toEqual([1000, 1060, 1120, 1180, 1240]);
    expect(barTimes(bars(3), 0)).toEqual([1000, 1060, 1120]);
  });
});
