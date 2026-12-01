/**
 * Chart primitive that fills the area between two lines, e.g. Bollinger bands or the Ichimoku
 * cloud. It draws behind the series and only for the visible bars.
 */
import type {
  IChartApi,
  IPrimitivePaneRenderer,
  IPrimitivePaneView,
  ISeriesApi,
  ISeriesPrimitive,
  SeriesAttachedParameter,
  SeriesType,
  Time,
  UTCTimestamp,
} from "lightweight-charts";

export type BandPoint = { time: number; upper: number; lower: number };

/** Turns "#rrggbb" into an rgba() string with the given opacity. */
export function withAlpha(hex: string, alpha: number): string {
  const value = Number.parseInt(hex.slice(1), 16);
  const red = (value >> 16) & 255; // channel extraction from a 24-bit colour value
  const green = (value >> 8) & 255;
  const blue = value & 255;
  return `rgba(${red}, ${green}, ${blue}, ${alpha})`;
}

const FILL_ALPHA = 0.12;

export class BandFill implements ISeriesPrimitive<Time> {
  private chart: IChartApi | null = null;
  private series: ISeriesApi<SeriesType> | null = null;
  private requestUpdate: (() => void) | null = null;
  private points: BandPoint[] = [];
  private readonly fillAbove: string;
  private readonly fillBelow: string;
  private readonly view: IPrimitivePaneView;

  constructor(colorAbove: string, colorBelow: string = colorAbove) {
    this.fillAbove = withAlpha(colorAbove, FILL_ALPHA);
    this.fillBelow = withAlpha(colorBelow, FILL_ALPHA);
    const renderer: IPrimitivePaneRenderer = {
      draw: () => undefined,
      drawBackground: (target) => target.useMediaCoordinateSpace(({ context }) => this.paint(context)),
    };
    this.view = { zOrder: () => "bottom", renderer: () => renderer };
  }

  attached(parameters: SeriesAttachedParameter<Time>): void {
    this.chart = parameters.chart as IChartApi;
    this.series = parameters.series as ISeriesApi<SeriesType>;
    this.requestUpdate = parameters.requestUpdate;
  }

  detached(): void {
    this.chart = null;
    this.series = null;
    this.requestUpdate = null;
  }

  paneViews(): readonly IPrimitivePaneView[] {
    return [this.view];
  }

  setPoints(points: BandPoint[]): void {
    this.points = points;
    this.requestUpdate?.();
  }

  private paint(context: CanvasRenderingContext2D): void {
    const chart = this.chart;
    const series = this.series;
    if (!chart || !series || this.points.length < 2) {
      return;
    }
    const timeScale = chart.timeScale();
    const visible = timeScale.getVisibleRange();
    if (!visible) {
      return;
    }
    // Only the visible bars (plus one on each side, so the fill reaches the edges) are painted.
    const first = Math.max(0, firstIndexAtOrAfter(this.points, Number(visible.from)) - 1);
    const last = Math.min(this.points.length - 1, firstIndexAtOrAfter(this.points, Number(visible.to)) + 1);
    let previous: { x: number; upper: number; lower: number; above: boolean } | null = null;
    for (const point of this.points.slice(first, last + 1)) {
      const x = timeScale.timeToCoordinate(point.time as UTCTimestamp);
      const upper = series.priceToCoordinate(point.upper);
      const lower = series.priceToCoordinate(point.lower);
      if (x === null || upper === null || lower === null) {
        previous = null;
        continue;
      }
      const current = { x, upper, lower, above: point.upper >= point.lower };
      if (previous) {
        context.fillStyle = current.above ? this.fillAbove : this.fillBelow;
        context.beginPath();
        context.moveTo(previous.x, previous.upper);
        context.lineTo(current.x, current.upper);
        context.lineTo(current.x, current.lower);
        context.lineTo(previous.x, previous.lower);
        context.closePath();
        context.fill();
      }
      previous = current;
    }
  }
}

/** Index of the first point whose time is at or after `time` (points are sorted by time). */
function firstIndexAtOrAfter(points: readonly BandPoint[], time: number): number {
  let low = 0;
  let high = points.length;
  while (low < high) {
    const middle = Math.floor((low + high) / 2);
    if (points[middle].time < time) {
      low = middle + 1;
    } else {
      high = middle;
    }
  }
  return low;
}
