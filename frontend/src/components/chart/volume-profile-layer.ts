/**
 * Draws volume profiles ("render: profile" indicators) on the price pane: horizontal bars of
 * rising and falling volume per price row at the right edge, stronger inside the value area,
 * with a line at the point of control. The profile follows the visible bars as the chart is
 * scrolled or zoomed.
 */
import type {
  IChartApi,
  IPrimitivePaneRenderer,
  IPrimitivePaneView,
  ISeriesApi,
  ISeriesPrimitive,
  LogicalRange,
  SeriesAttachedParameter,
  SeriesType,
  Time,
} from "lightweight-charts";
import type { Candle } from "@/features/chart/types";
import { withAlpha } from "@/features/indicators/band-fill";
import type { RenderedIndicator } from "@/features/indicators/types";
import { computeVolumeProfile, visibleBars, type VolumeProfile } from "@/features/indicators/volume-profile";

const INSIDE_ALPHA = 0.5;
const OUTSIDE_ALPHA = 0.22;
/** Rows shorter than this (px) are drawn without a gap. */
const MIN_GAPPED_ROW = 4;

type Cached = { key: string; profile: VolumeProfile | null };

export class VolumeProfileLayer {
  private series: ISeriesApi<SeriesType> | null = null;
  private requestUpdate: (() => void) | null = null;
  private indicators: RenderedIndicator[] = [];
  private candles: readonly Candle[] = [];
  private readonly cache = new Map<string, Cached>();
  private readonly primitive: ISeriesPrimitive<Time>;
  private readonly onRangeChange = () => this.requestUpdate?.();

  constructor(private readonly chart: IChartApi) {
    const renderer: IPrimitivePaneRenderer = {
      draw: () => undefined,
      drawBackground: (target) => target.useMediaCoordinateSpace(({ context, mediaSize }) => this.paint(context, mediaSize.width)),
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

  /** Takes the profile off the price series; call before that series is removed. */
  detach(): void {
    this.series?.detachPrimitive(this.primitive);
    this.series = null;
  }

  update(indicators: readonly RenderedIndicator[], candles: readonly Candle[]): void {
    this.indicators = indicators.filter((indicator) => indicator.definition.render === "profile" && indicator.config.visible);
    this.candles = candles;
    const ids = new Set(this.indicators.map((indicator) => indicator.config.id));
    for (const id of this.cache.keys()) {
      if (!ids.has(id)) this.cache.delete(id);
    }
    this.requestUpdate?.();
  }

  destroy(): void {
    this.chart.timeScale().unsubscribeVisibleLogicalRangeChange(this.onRangeChange);
    this.detach();
  }

  /** The profile of an indicator for the visible bars (cached until bars or view change). */
  profileOf(indicator: RenderedIndicator, range: LogicalRange | null): VolumeProfile | null {
    const candles = this.candles;
    if (!range || candles.length === 0) {
      return null;
    }
    const { id } = indicator.config;
    const inputs = indicator.config.inputs;
    const last = candles[candles.length - 1];
    const [first, lastIndex] = visibleBars(candles.length, range.from, range.to);
    const key = [first, lastIndex, candles.length, candles[0].time, last.time, last.close, last.volume, inputs.rows, inputs.valueArea].join("|");
    const cached = this.cache.get(id);
    if (cached?.key === key) {
      return cached.profile;
    }
    const profile = computeVolumeProfile(candles, range.from, range.to, Number(inputs.rows), Number(inputs.valueArea));
    this.cache.set(id, { key, profile });
    return profile;
  }

  private paint(context: CanvasRenderingContext2D, paneWidth: number): void {
    const series = this.series;
    if (!series || this.indicators.length === 0) {
      return;
    }
    const range = this.chart.timeScale().getVisibleLogicalRange();
    const plotWidth = Math.min(paneWidth, this.chart.timeScale().width());
    for (const indicator of this.indicators) {
      const profile = this.profileOf(indicator, range);
      if (profile) {
        this.drawProfile(context, series, indicator, profile, plotWidth);
      }
    }
  }

  private drawProfile(context: CanvasRenderingContext2D, series: ISeriesApi<SeriesType>, indicator: RenderedIndicator, profile: VolumeProfile, plotWidth: number): void {
    const { plots, inputs } = indicator.config;
    const maxWidth = (plotWidth * Number(inputs.width)) / 100;
    const right = plotWidth;
    profile.rows.forEach((row, index) => {
      const top = series.priceToCoordinate(row.high);
      const bottom = series.priceToCoordinate(row.low);
      const total = row.up + row.down;
      if (top === null || bottom === null || total <= 0) {
        return;
      }
      const height = Math.abs(bottom - top);
      const gap = height >= MIN_GAPPED_ROW ? 1 : 0;
      const y = Math.min(top, bottom) + gap / 2;
      const width = (total / profile.maxVolume) * maxWidth;
      const upWidth = (width * row.up) / total;
      const alpha = index >= profile.valueAreaLow && index <= profile.valueAreaHigh ? INSIDE_ALPHA : OUTSIDE_ALPHA;
      context.fillStyle = withAlpha(plots.up?.color ?? "#26a69a", alpha);
      context.fillRect(right - upWidth, y, upWidth, Math.max(1, height - gap));
      context.fillStyle = withAlpha(plots.down?.color ?? "#ef5350", alpha);
      context.fillRect(right - width, y, width - upWidth, Math.max(1, height - gap));
    });
    const pocRow = profile.rows[profile.poc];
    const pocY = series.priceToCoordinate((pocRow.low + pocRow.high) / 2);
    if (pocY !== null) {
      context.strokeStyle = plots.poc?.color ?? "#f9ad2b";
      context.lineWidth = plots.poc?.width ?? 1;
      context.beginPath();
      context.moveTo(right - maxWidth, pocY);
      context.lineTo(right, pocY);
      context.stroke();
    }
  }
}
