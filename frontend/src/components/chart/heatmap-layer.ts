/**
 * Draws the liquidity heatmaps ("render: heatmap" indicators) behind the candles: one column per
 * period, one cell per price bucket, the stronger the value the brighter the cell. The colour of
 * a cell depends on its value alone (against the heatmap's full-strength value), so it stays the
 * same while the chart is scrolled or zoomed. Zoomed out, buckets too low to see are drawn
 * together with the strongest of them giving the colour; equal cells of neighbouring columns
 * become one rectangle. The liquidation heatmap uses one colour ramp; the order book heatmap the
 * colours of its bids and asks.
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
/** Cells weaker than this are left out. */
const MIN_INTENSITY = 0.03;
/** Intensities are rounded to this many steps, so neighbouring cells merge into one rectangle. */
const LEVELS = 24;
const MIN_ALPHA = 0.12;
const MAX_ALPHA = 0.85;
const DEFAULT_CONTRAST = 1.5;
/** Cells are at least this many pixels high; lower buckets are drawn together. */
const MIN_CELL_HEIGHT = 2;
const MAX_GROUP = 2 ** 20;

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
 * Strength of a cell from 0 to 1: its value against the value drawn at full strength. A contrast
 * above 1 lifts the weaker cells, one below 1 leaves only the strong ones.
 */
export function cellIntensity(value: number, reference: number, contrast: number): number {
  if (!(value > 0) || !(reference > 0)) {
    return 0;
  }
  return Math.min(1, value / reference) ** (1 / Math.max(0.1, contrast));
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

/**
 * The cells of a column as runs of equal strength, three numbers per run: the first cell, the
 * cell after the last, and level * 2 + side (side 1 is the upper one). A cell is `group` buckets;
 * cell c covers the buckets c * group up to (c + 1) * group. Lower side first, each side from
 * the lowest price up.
 */
export function columnRuns(column: HeatmapColumn, group: number, reference: number, contrast: number): Int32Array {
  const runs: number[] = [];
  const sides: [number, ArrayLike<number>][] = [
    [column.lowerFrom, column.lower],
    [column.upperFrom, column.upper],
  ];
  sides.forEach(([from, values], side) => {
    let runFrom = 0;
    let runLevel = 0;
    let cell = 0;
    let i = 0;
    while (i < values.length) {
      cell = Math.floor((from + i) / group);
      const stop = Math.min(values.length, (cell + 1) * group - from);
      let strongest = 0;
      for (; i < stop; i++) {
        if (values[i] > strongest) strongest = values[i];
      }
      const intensity = cellIntensity(strongest, reference, contrast);
      const level = intensity < MIN_INTENSITY ? 0 : Math.max(1, Math.round(intensity * LEVELS));
      if (level !== runLevel) {
        if (runLevel > 0) runs.push(runFrom, cell, runLevel * 2 + side);
        runFrom = cell;
        runLevel = level;
      }
    }
    if (runLevel > 0) runs.push(runFrom, cell + 1, runLevel * 2 + side);
  });
  return Int32Array.from(runs);
}

type Paint = (color: string, x: number, y: number, width: number, height: number) => void;
type View = { plotWidth: number; low: number; high: number };

export class HeatmapLayer {
  private series: ISeriesApi<SeriesType> | null = null;
  private requestUpdate: (() => void) | null = null;
  private indicators: RenderedIndicator[] = [];
  private candles: readonly Candle[] = [];
  private barSeconds = 60;
  private readonly primitive: ISeriesPrimitive<Time>;
  private readonly onRangeChange = () => this.requestUpdate?.();
  /** The runs of the columns drawn last, kept while zoom, scale and contrast stay the same. */
  private readonly runs = new WeakMap<HeatmapColumn, { key: string; runs: Int32Array }>();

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
    const view: View = { plotWidth, low: Math.min(top, bottom), high: Math.max(top, bottom) };
    const fill: Paint = (color, x, y, width, height) => {
      context.fillStyle = color;
      context.fillRect(x, y, width, height);
    };
    for (const indicator of this.indicators) {
      const heatmap = indicator.heatmap as Heatmap;
      const contrast = Number(indicator.config.inputs.contrast ?? DEFAULT_CONTRAST);
      let colorOf: (intensity: number, upper: boolean) => string = heatColor;
      if (indicator.config.type === "bookHeatmap") {
        const bids = indicator.config.plots.bids?.color ?? "#26a69a";
        const asks = indicator.config.plots.asks?.color ?? "#ef5350";
        colorOf = (intensity, upper) => withAlpha(upper ? asks : bids, MIN_ALPHA + (MAX_ALPHA - MIN_ALPHA) * intensity);
      }
      // One colour per level and side, indexed like the runs: level * 2 + side.
      const palette = Array.from({ length: (LEVELS + 1) * 2 }, (_, code) => colorOf((code >> 1) / LEVELS, code % 2 === 1));
      this.drawHeatmap(heatmap, view, contrast, fill, palette);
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
   * The columns in view with their left and right edges on whole pixels. A column ends where the
   * next one begins, so there are neither seams nor overlaps; columns narrower than a pixel that
   * fall between two pixel edges are left out.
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
    const x = (time: number) => Math.round(xOf(logicalOfTime(candles, this.barSeconds, time)));
    const result: { column: HeatmapColumn; left: number; right: number }[] = [];
    const columns = heatmap.columns;
    for (let i = 0; i < columns.length; i++) {
      const column = columns[i];
      if (column.time >= end) {
        break;
      }
      const isLast = i === columns.length - 1;
      const until = Math.min(isLast ? Infinity : columns[i + 1].time, column.time + heatmap.period, end);
      const left = Math.max(0, x(column.time));
      const right = Math.min(plotWidth, heatmap.extendLast && isLast ? plotWidth : x(until));
      if (right > left) {
        result.push({ column, left, right });
      }
    }
    return result;
  }

  /** How many buckets of this height make one cell at the current zoom. */
  private groupFor(step: number, view: View): number {
    const series = this.series as ISeriesApi<SeriesType>;
    const middle = (view.low + view.high) / 2;
    const from = series.priceToCoordinate(middle);
    const to = series.priceToCoordinate(middle + step);
    const height = from !== null && to !== null ? Math.abs(to - from) : 0;
    if (!(height > 0) || height >= MIN_CELL_HEIGHT) {
      return 1;
    }
    return Math.min(MAX_GROUP, 2 ** Math.ceil(Math.log2(MIN_CELL_HEIGHT / height)));
  }

  private runsOf(column: HeatmapColumn, group: number, reference: number, contrast: number): Int32Array {
    const key = `${group}|${reference}|${contrast}`;
    const known = this.runs.get(column);
    if (known?.key === key) {
      return known.runs;
    }
    const runs = columnRuns(column, group, reference, contrast);
    this.runs.set(column, { key, runs });
    return runs;
  }

  private drawHeatmap(heatmap: Heatmap, view: View, contrast: number, fill: Paint, palette: readonly string[]): void {
    const series = this.series as ISeriesApi<SeriesType>;
    if (!(heatmap.reference > 0)) {
      return;
    }
    // Rectangles still growing to the right, four numbers each: first cell, cell after the last,
    // level and side, left edge. In the order of the runs.
    let open: number[] = [];
    let openRight = 0;
    let openCell = 0;
    const close = (index: number) => {
      const yTop = series.priceToCoordinate(open[index + 1] * openCell);
      const yBottom = series.priceToCoordinate(open[index] * openCell);
      if (yTop === null || yBottom === null) {
        return;
      }
      const y = Math.round(Math.min(yTop, yBottom));
      const height = Math.max(1, Math.round(Math.max(yTop, yBottom)) - y);
      fill(palette[open[index + 2]], open[index + 3], y, openRight - open[index + 3], height);
    };
    let group = 1;
    let groupStep = 0;
    for (const { column, left, right } of this.visibleColumns(heatmap, view.plotWidth)) {
      if (column.step !== groupStep) {
        groupStep = column.step;
        group = this.groupFor(column.step, view);
      }
      const cell = column.step * group;
      if (left !== openRight || cell !== openCell) {
        for (let o = 0; o < open.length; o += 4) close(o);
        open = [];
      }
      const runs = this.runsOf(column, group, heatmap.reference, contrast);
      const firstCell = Math.floor(view.low / cell);
      const lastCell = Math.ceil(view.high / cell);
      const next: number[] = [];
      let o = 0;
      for (let r = 0; r < runs.length; r += 3) {
        const [from, to, code] = [runs[r], runs[r + 1], runs[r + 2]];
        if (to <= firstCell || from >= lastCell) {
          continue;
        }
        const side = code & 1;
        // Open rectangles that sort before this run have no counterpart in this column.
        while (o < open.length && ((open[o + 2] & 1) < side || ((open[o + 2] & 1) === side && open[o] < from))) {
          close(o);
          o += 4;
        }
        let x = left;
        if (o < open.length && open[o] === from && (open[o + 2] & 1) === side) {
          if (open[o + 1] === to && open[o + 2] === code) {
            x = open[o + 3];
          } else {
            close(o);
          }
          o += 4;
        }
        next.push(from, to, code, x);
      }
      for (; o < open.length; o += 4) close(o);
      open = next;
      openRight = right;
      openCell = cell;
    }
    for (let o = 0; o < open.length; o += 4) close(o);
  }
}
