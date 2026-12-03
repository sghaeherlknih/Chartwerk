/**
 * Draws the liquidity heatmaps ("render: heatmap" indicators) behind the candles: one column per
 * period, one cell per price bucket, the stronger the value the brighter the cell. Colours scale
 * to the largest value in view, so the map keeps its contrast while the chart is scrolled or
 * zoomed. The liquidation heatmap uses one colour ramp; the order book heatmap the colours of its
 * bids and asks.
 */
import type { IChartApi, IPrimitivePaneRenderer, IPrimitivePaneView, ISeriesApi, ISeriesPrimitive, Logical, SeriesAttachedParameter, SeriesType, Time } from "lightweight-charts";
import type { Candle } from "@/features/chart/types";
import { withAlpha } from "@/features/indicators/band-fill";
import type { RenderedIndicator } from "@/features/indicators/types";
import type { Heatmap, HeatmapColumn } from "@/features/liquidity/types";

/** Colour ramp of the liquidation heatmap, from faint to strongest. */
export const HEAT_RAMP: readonly [number, number, number][] = [
  [68, 1, 84],
  [59, 82, 139],
  [33, 145, 140],
  [94, 201, 98],
  [253, 231, 37],
];
/** Cells weaker than this share of the strongest are left out. */
const MIN_INTENSITY = 0.03;
/** Intensities are rounded to this many steps, so neighbouring cells merge into one rectangle. */
const LEVELS = 24;
const MIN_ALPHA = 0.12;
const MAX_ALPHA = 0.85;
const DEFAULT_CONTRAST = 1.5;

/** Colour of an intensity from 0 to 1 on the heat ramp. */
export function heatColor(intensity: number): string {
  const clamped = Math.min(1, Math.max(0, intensity));
  const position = clamped * (HEAT_RAMP.length - 1);
  const index = Math.min(HEAT_RAMP.length - 2, Math.floor(position));
  const fraction = position - index;
  const [r, g, b] = HEAT_RAMP[index].map((channel, i) => Math.round(channel + (HEAT_RAMP[index + 1][i] - channel) * fraction));
  return `rgba(${r}, ${g}, ${b}, ${(MIN_ALPHA + (MAX_ALPHA - MIN_ALPHA) * clamped).toFixed(3)})`;
}

/**
 * Logical bar position (lightweight-charts' coordinate along the time axis) of a moment: bar i
 * spans i - 0.5 to i + 0.5 and opens at candles[i].time. Moments outside the bars are placed as
 * if bars of barSeconds continued.
 */
export function logicalOfTime(candles: readonly Candle[], barSeconds: number, time: number): number {
  const count = candles.length;
  if (count === 0) {
    return 0;
  }
  if (time < candles[0].time) {
    return (time - candles[0].time) / barSeconds - 0.5;
  }
  let low = 0;
  let high = count - 1;
  while (low < high) {
    const middle = (low + high + 1) >> 1;
    if (candles[middle].time <= time) low = middle;
    else high = middle - 1;
  }
  const next = low + 1 < count ? candles[low + 1].time : candles[low].time + barSeconds;
  const span = Math.max(1, next - candles[low].time);
  const fraction = low + 1 < count ? Math.min(1, (time - candles[low].time) / span) : (time - candles[low].time) / span;
  return low - 0.5 + fraction;
}

type Paint = (color: string, x: number, y: number, width: number, height: number) => void;

export class HeatmapLayer {
  private series: ISeriesApi<SeriesType> | null = null;
  private requestUpdate: (() => void) | null = null;
  private indicators: RenderedIndicator[] = [];
  private candles: readonly Candle[] = [];
  private barSeconds = 60;
  private readonly primitive: ISeriesPrimitive<Time>;
  private readonly onRangeChange = () => this.requestUpdate?.();

  constructor(private readonly chart: IChartApi) {
    const renderer: IPrimitivePaneRenderer = {
      draw: () => undefined,
      drawBackground: (target) => target.useMediaCoordinateSpace(({ context, mediaSize }) => this.paint(context, mediaSize.width, mediaSize.height)),
    };
    const view: IPrimitivePaneView = { zOrder: () => "bottom", renderer: () => renderer };
    this.primitive = {
      attached: (parameters: SeriesAttachedParameter<Time>) => {
        this.requestUpdate = parameters.requestUpdate;
      },
      detached: () => {
        this.requestUpdate = null;
      },
      paneViews: () => [view],
    };
    chart.timeScale().subscribeVisibleLogicalRangeChange(this.onRangeChange);
  }

  attachTo(series: ISeriesApi<SeriesType>): void {
    if (this.series === series) {
      return;
    }
    this.detach();
    this.series = series;
    series.attachPrimitive(this.primitive);
  }

  /** Takes the heatmaps off the price series; call before that series is removed. */
  detach(): void {
    this.series?.detachPrimitive(this.primitive);
    this.series = null;
  }

  update(indicators: readonly RenderedIndicator[], candles: readonly Candle[], barSeconds: number): void {
    this.indicators = indicators.filter((indicator) => indicator.definition.render === "heatmap" && indicator.config.visible && indicator.heatmap);
    this.candles = candles;
    this.barSeconds = barSeconds;
    this.requestUpdate?.();
  }

  destroy(): void {
    this.chart.timeScale().unsubscribeVisibleLogicalRangeChange(this.onRangeChange);
    this.detach();
  }

  private paint(context: CanvasRenderingContext2D, paneWidth: number, paneHeight: number): void {
    const series = this.series;
    if (!series || this.indicators.length === 0 || this.candles.length === 0) {
      return;
    }
    const plotWidth = Math.min(paneWidth, this.chart.timeScale().width());
    const top = series.coordinateToPrice(0);
    const bottom = series.coordinateToPrice(paneHeight);
    if (top === null || bottom === null) {
      return;
    }
    const view = { plotWidth, paneHeight, low: Math.min(top, bottom), high: Math.max(top, bottom) };
    for (const indicator of this.indicators) {
      const heatmap = indicator.heatmap as Heatmap;
      const contrast = Number(indicator.config.inputs.contrast ?? DEFAULT_CONTRAST);
      const fill: Paint = (color, x, y, width, height) => {
        context.fillStyle = color;
        context.fillRect(x, y, width, height);
      };
      if (indicator.config.type === "bookHeatmap") {
        const bids = indicator.config.plots.bids?.color ?? "#26a69a";
        const asks = indicator.config.plots.asks?.color ?? "#ef5350";
        this.drawHeatmap(heatmap, view, contrast, fill, (intensity, upper) => withAlpha(upper ? asks : bids, MIN_ALPHA + (MAX_ALPHA - MIN_ALPHA) * intensity));
      } else {
        this.drawHeatmap(heatmap, view, contrast, fill, (intensity) => heatColor(intensity));
      }
    }
  }

  /**
   * Converts a logical bar position to x. lightweight-charts converts whole bar positions only (it
   * returns 0 for fractions); bars are evenly spaced, so the rest follows from two of them.
   */
  private xOfLogical(): ((logical: number) => number) | null {
    const scale = this.chart.timeScale();
    const origin = scale.logicalToCoordinate(0 as Logical);
    const next = scale.logicalToCoordinate(1 as Logical);
    if (origin === null || next === null) {
      return null;
    }
    const spacing = next - origin;
    return (logical) => origin + logical * spacing;
  }

  /**
   * The columns in view with their left and right edges, rounded to whole pixels so neighbouring
   * columns leave no seams; narrow columns are thinned out.
   */
  private visibleColumns(heatmap: Heatmap, plotWidth: number): { column: HeatmapColumn; left: number; right: number }[] {
    const xOf = this.xOfLogical();
    if (!xOf) {
      return [];
    }
    const candles = this.candles;
    const lastBar = candles[candles.length - 1];
    // During a replay the bars end early: no column after them.
    const end = lastBar.time + this.barSeconds;
    const result: { column: HeatmapColumn; left: number; right: number }[] = [];
    const columns = heatmap.columns;
    let nextLeft = -Infinity;
    for (let i = 0; i < columns.length; i++) {
      const column = columns[i];
      if (column.time >= end) {
        break;
      }
      const isLast = i === columns.length - 1;
      const left = Math.round(xOf(logicalOfTime(candles, this.barSeconds, column.time)));
      const right = heatmap.extendLast && isLast ? plotWidth : Math.round(xOf(logicalOfTime(candles, this.barSeconds, Math.min(column.time + heatmap.period, end))));
      if (right < 0 || left > plotWidth || left < nextLeft) {
        continue;
      }
      const clippedRight = Math.min(plotWidth, Math.max(right, left + 1));
      result.push({ column, left: Math.max(0, left), right: clippedRight });
      nextLeft = clippedRight - 0.01;
    }
    return result;
  }

  private drawHeatmap(heatmap: Heatmap, view: { plotWidth: number; paneHeight: number; low: number; high: number }, contrast: number, fill: Paint, colorOf: (intensity: number, upper: boolean) => string): void {
    const series = this.series as ISeriesApi<SeriesType>;
    const columns = this.visibleColumns(heatmap, view.plotWidth);
    let largest = 0;
    for (const { column } of columns) {
      forEachVisibleBucket(column, view.low, view.high, (_bucket, value) => {
        largest = Math.max(largest, value);
      });
    }
    if (largest <= 0) {
      return;
    }
    const scaleBy = contrast / largest;
    for (const { column, left, right } of columns) {
      const width = right - left;
      // Runs of neighbouring buckets of one colour become one rectangle.
      let run: { level: number; upper: boolean; from: number; to: number } | null = null;
      const flush = () => {
        if (!run) return;
        const y1 = series.priceToCoordinate((run.to + 1) * column.step);
        const y2 = series.priceToCoordinate(run.from * column.step);
        if (y1 !== null && y2 !== null) {
          const [y, yEnd] = [Math.round(Math.min(y1, y2)), Math.round(Math.max(y1, y2))];
          fill(colorOf(run.level / LEVELS, run.upper), left, y, width, Math.max(1, yEnd - y));
        }
        run = null;
      };
      forEachVisibleBucket(column, view.low, view.high, (bucket, value, upper) => {
        const intensity = Math.min(1, value * scaleBy);
        if (intensity < MIN_INTENSITY) {
          flush();
          return;
        }
        const level = Math.max(1, Math.round(intensity * LEVELS));
        if (run && run.level === level && run.upper === upper && run.to === bucket - 1) {
          run.to = bucket;
        } else {
          flush();
          run = { level, upper, from: bucket, to: bucket };
        }
      });
      flush();
    }
  }
}

/** Calls back for every bucket of a column with a value that lies (partly) between low and high, lower side first, each from the lowest price up. */
function forEachVisibleBucket(column: HeatmapColumn, low: number, high: number, callback: (bucket: number, value: number, upper: boolean) => void): void {
  const first = Math.floor(low / column.step) - 1;
  const last = Math.ceil(high / column.step) + 1;
  const sides: [number, ArrayLike<number>, boolean][] = [
    [column.lowerFrom, column.lower, false],
    [column.upperFrom, column.upper, true],
  ];
  for (const [from, values, upper] of sides) {
    const start = Math.max(0, first - from);
    const stop = Math.min(values.length - 1, last - from);
    for (let i = start; i <= stop; i++) {
      const value = values[i];
      if (value > 0) callback(from + i, value, upper);
    }
  }
}
