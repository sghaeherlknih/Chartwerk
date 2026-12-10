/**
 * Draws indicators on a lightweight-charts instance: overlay indicators on the price pane, all
 * others in panes below it (their own, or the pane above when the user joined them), with guide
 * lines, fixed ranges and band fills. One indicator pane can be enlarged. Live ticks only update
 * the last value; structural changes rebuild the indicator series.
 */
import {
  HistogramSeries,
  LineSeries,
  LineStyle,
  type IChartApi,
  type IPriceLine,
  type ISeriesApi,
  type SeriesType,
  type UTCTimestamp,
} from "lightweight-charts";
import { axisPriceFormatter, axisTickmarksFormatter, axisVolumeFormatter, axisVolumeTickmarksFormatter } from "@/features/chart/format";
import type { Candle } from "@/features/chart/types";
import { BandFill, type BandPoint } from "@/features/indicators/band-fill";
import type { IndicatorConfig, IndicatorDefinition, PlotDefinition, RenderedIndicator, ValueFormat } from "@/features/indicators/types";

export type { RenderedIndicator };

type Entry = {
  id: string;
  paneIndex: number;
  dataKey: string;
  futureBars: number;
  series: Map<string, ISeriesApi<SeriesType>>;
  bands: { band: BandFill; upper: string; lower: string }[];
  priceLines: { series: ISeriesApi<SeriesType>; line: IPriceLine }[];
};

/** Height share of the price pane compared with one indicator pane. */
const PRICE_PANE_STRETCH = 3;
/** Height shares of an enlarged indicator pane and of the other indicator panes meanwhile. */
const ENLARGED_PANE_STRETCH = PRICE_PANE_STRETCH;
const SHRUNK_PANE_STRETCH = 0.25;
const LEVEL_COLOR = "#94a3b8";
/** Funding and premium are small shares: 0.0100 % is a usual funding rate. */
const PERCENT_DECIMALS = 4;

export class IndicatorLayer {
  private entries: Entry[] = [];
  private structureKey = "";
  /** The indicator whose pane is enlarged; kept across rebuilds while it is drawn. */
  private enlargedId: string | null = null;

  constructor(
    private readonly chart: IChartApi,
    private locale: string,
    private pricePrecision: number,
  ) {}

  /** The locale and the symbol's precision the axis labels are written in. */
  setNumberFormat(locale: string, precision: number): void {
    if (locale !== this.locale || precision !== this.pricePrecision) {
      this.locale = locale;
      this.pricePrecision = precision;
      this.structureKey = "";
    }
  }

  /**
   * Brings the chart in line with `indicators`. `liveTick` means only the last bar changed or one
   * bar was appended, so existing values can stay.
   */
  sync(indicators: readonly RenderedIndicator[], candles: readonly Candle[], liveTick: boolean): void {
    // Profiles are drawn by the volume profile layer, not as series.
    const visible = indicators.filter((indicator) => indicator.config.visible && (indicator.definition.render ?? "series") === "series");
    const structureKey = JSON.stringify(visible.map(({ config }) => [config.id, config.type, config.plots, config.pane, this.pricePrecision]));
    let canPatch = liveTick;
    if (structureKey !== this.structureKey) {
      this.rebuild(visible);
      this.structureKey = structureKey;
      canPatch = false;
    }
    visible.forEach((indicator, index) => this.applyData(this.entries[index], indicator, candles, canPatch));
  }

  /**
   * Enlarges the indicator pane at `paneIndex` and shrinks the other indicator panes. The enlarged
   * pane itself, or the price pane, brings all panes back to their usual heights.
   */
  toggleEnlarged(paneIndex: number): void {
    const entry = paneIndex > 0 ? this.entries.find((candidate) => candidate.paneIndex === paneIndex) : undefined;
    this.enlargedId = entry && entry.id !== this.enlargedId ? entry.id : null;
    this.applyHeights();
  }

  /** Removes every indicator series from the chart. */
  destroy(): void {
    this.clear();
  }

  private clear(): void {
    for (const entry of this.entries) {
      entry.priceLines.forEach(({ series, line }) => series.removePriceLine(line));
      for (const { band, upper } of entry.bands) {
        entry.series.get(upper)?.detachPrimitive(band);
      }
      entry.series.forEach((series) => this.chart.removeSeries(series));
    }
    this.entries = [];
    // Panes below the price pane that lost all their series are removed, so none stay empty.
    const panes = this.chart.panes();
    for (let index = panes.length - 1; index > 0; index--) {
      if (panes[index].getSeries().length === 0) {
        this.chart.removePane(index);
      }
    }
  }

  private rebuild(indicators: readonly RenderedIndicator[]): void {
    this.clear();
    let nextPane = 1;
    // A joined indicator goes into the pane of the pane indicator before it; the first has none.
    let previousPane = 0;
    for (const indicator of indicators) {
      let paneIndex = 0;
      if (indicator.definition.placement === "pane") {
        paneIndex = indicator.config.pane && previousPane > 0 ? previousPane : nextPane++;
        previousPane = paneIndex;
      }
      this.entries.push(this.createEntry(indicator, paneIndex));
    }
    this.applyHeights();
  }

  private applyHeights(): void {
    const enlargedPane = this.entries.find((entry) => entry.id === this.enlargedId)?.paneIndex;
    if (enlargedPane === undefined) {
      this.enlargedId = null;
    }
    this.chart.panes().forEach((pane, index) => {
      if (index === 0) {
        pane.setStretchFactor(PRICE_PANE_STRETCH);
      } else if (enlargedPane === undefined) {
        pane.setStretchFactor(1);
      } else {
        pane.setStretchFactor(index === enlargedPane ? ENLARGED_PANE_STRETCH : SHRUNK_PANE_STRETCH);
      }
    });
  }

  private createEntry({ config, definition }: RenderedIndicator, paneIndex: number): Entry {
    const series = new Map<string, ISeriesApi<SeriesType>>();
    for (const plot of definition.plots) {
      series.set(plot.key, this.addPlotSeries(plot, config, definition, paneIndex));
    }
    const first = series.get(definition.plots[0]?.key ?? "");
    const priceLines = (definition.levels ?? []).flatMap((price) =>
      first ? [{ series: first, line: first.createPriceLine({ price, color: LEVEL_COLOR, lineWidth: 1, lineStyle: LineStyle.Dashed, axisLabelVisible: false }) }] : [],
    );
    const bands = (definition.bands ?? []).flatMap((band) => {
      const upperSeries = series.get(band.upper);
      if (!upperSeries) {
        return [];
      }
      const colorAbove = config.plots[band.upper]?.color ?? band.color;
      const colorBelow = band.colorBelow ? (config.plots[band.lower]?.color ?? band.colorBelow) : colorAbove;
      const fill = new BandFill(colorAbove, colorBelow);
      upperSeries.attachPrimitive(fill);
      return [{ band: fill, upper: band.upper, lower: band.lower }];
    });
    return { id: config.id, paneIndex, dataKey: "", futureBars: 0, series, bands, priceLines };
  }

  private addPlotSeries(plot: PlotDefinition, config: IndicatorConfig, definition: IndicatorDefinition, paneIndex: number): ISeriesApi<SeriesType> {
    const style = config.plots[plot.key] ?? { color: plot.color, width: plot.width ?? 1 };
    // A scale of its own in a shared pane is an overlay scale without an axis; a value label would
    // sit on the other indicator's axis at a height that means something else there, so the
    // legend alone shows the values.
    const ownScale = config.pane === "aboveOwnScale" && paneIndex > 0;
    const common = {
      priceFormat: axisPriceFormat(definition.format, this.locale, this.pricePrecision),
      priceLineVisible: false,
      lastValueVisible: definition.placement === "pane" && !ownScale,
      ...(ownScale ? { priceScaleId: config.id } : {}),
      ...(definition.range ? { autoscaleInfoProvider: () => ({ priceRange: { minValue: definition.range!.min, maxValue: definition.range!.max } }) } : {}),
    };
    if (plot.style === "histogram") {
      return this.chart.addSeries(HistogramSeries, { ...common, color: style.color }, paneIndex);
    }
    const width = Math.max(1, Math.min(4, style.width)) as 1 | 2 | 3 | 4;
    if (plot.style === "dots") {
      return this.chart.addSeries(
        LineSeries,
        { ...common, color: style.color, lineVisible: false, pointMarkersVisible: true, pointMarkersRadius: width, crosshairMarkerVisible: false },
        paneIndex,
      );
    }
    return this.chart.addSeries(LineSeries, { ...common, color: style.color, lineWidth: width, crosshairMarkerVisible: false }, paneIndex);
  }

  private applyData(entry: Entry, indicator: RenderedIndicator, candles: readonly Candle[], liveTick: boolean): void {
    const { output, config } = indicator;
    const futureBars = output.futureBars ?? 0;
    const times = barTimes(candles, futureBars);
    const dataKey = JSON.stringify([config.inputs, output.revision ?? ""]);
    const patch = liveTick && entry.dataKey === dataKey && futureBars === 0 && entry.futureBars === 0 && times.length > 0;
    entry.series.forEach((series, plotKey) => {
      const values = output.plots[plotKey] ?? [];
      const colors = output.colors?.[plotKey];
      if (patch) {
        const last = times.length - 1;
        series.update(toPoint(times[last], values[last], colors?.[last]));
        return;
      }
      series.setData(times.map((time, i) => toPoint(time, values[i], colors?.[i])));
    });
    for (const { band, upper, lower } of entry.bands) {
      band.setPoints(bandPoints(times, output.plots[upper] ?? [], output.plots[lower] ?? []));
    }
    entry.dataKey = dataKey;
    entry.futureBars = futureBars;
  }
}

function toPoint(time: number, value: number | undefined, color: string | undefined) {
  const stamp = time as UTCTimestamp;
  if (value === undefined || !Number.isFinite(value)) {
    return { time: stamp };
  }
  return color ? { time: stamp, value, color } : { time: stamp, value };
}

/** Bar times plus `futureBars` times continuing the last bar spacing. */
export function barTimes(candles: readonly Candle[], futureBars: number): number[] {
  const times = candles.map((candle) => candle.time);
  if (futureBars <= 0 || candles.length < 2) {
    return times;
  }
  const step = candles[candles.length - 1].time - candles[candles.length - 2].time;
  const last = candles[candles.length - 1].time;
  for (let k = 1; k <= futureBars; k++) {
    times.push(last + k * step);
  }
  return times;
}

function bandPoints(times: readonly number[], upper: readonly number[], lower: readonly number[]): BandPoint[] {
  const points: BandPoint[] = [];
  times.forEach((time, i) => {
    if (Number.isFinite(upper[i]) && Number.isFinite(lower[i])) {
      points.push({ time, upper: upper[i], lower: lower[i] });
    }
  });
  return points;
}

/**
 * How a series labels its price axis. Every series formats its own axis, because the chart's one
 * global formatter would apply to every pane alike: prices in the symbol's precision, percentages
 * and other numbers with two decimals (both with more for small values), amounts compactly. The
 * step lets the scale place fine ticks.
 */
export function axisPriceFormat(format: ValueFormat, locale: string, precision: number) {
  if (format === "volume") {
    return { type: "custom" as const, formatter: axisVolumeFormatter(locale), tickmarksFormatter: axisVolumeTickmarksFormatter(locale), minMove: 0.01 };
  }
  const labelDecimals = format === "price" ? precision : 2;
  const step = format === "price" ? precision : format === "percent" ? PERCENT_DECIMALS : 2;
  return {
    type: "custom" as const,
    formatter: axisPriceFormatter(locale, labelDecimals),
    tickmarksFormatter: axisTickmarksFormatter(locale, labelDecimals),
    minMove: 1 / 10 ** step,
  };
}
