"use client";

/**
 * Canvas price chart built on lightweight-charts: one main series in the chosen style, a volume
 * histogram in the lower fifth, crosshair, live updates, history paging at the left edge, the
 * indicator panes (a double click or tap enlarges one), volume profiles, the liquidity heatmaps
 * and the drawing layer.
 * Colours come from the page's CSS variables so the chart matches the design tokens.
 */
import {
  AreaSeries,
  BarSeries,
  BaselineSeries,
  CandlestickSeries,
  createChart,
  createSeriesMarkers,
  CrosshairMode,
  HistogramSeries,
  LineSeries,
  LineStyle,
  LineType,
  PriceScaleMode,
  type IChartApi,
  type IPriceLine,
  type ISeriesMarkersPluginApi,
  type SeriesMarker,
  type ISeriesApi,
  type MouseEventParams,
  type SeriesType,
  type Time,
  type UTCTimestamp,
} from "lightweight-charts";
import { useLocale } from "next-intl";
import { useEffect, useRef } from "react";
import { heikinAshi } from "@/features/chart/candles";
import { formatCrosshairTime, formatTickMark, priceFormatter } from "@/features/chart/format";
import type { Candle, ChartType, ScaleMode } from "@/features/chart/types";
import type { RenderLabels } from "@/features/drawings/render";
import type { Drawing, DrawingKind } from "@/features/drawings/types";
import type { BarMarker } from "@/features/indicators/types";
import { attachAxisWheel } from "./axis-wheel";
import { attachPriceDrag } from "./price-drag";
import { DrawingLayer } from "./drawing-layer";
import { HeatmapLayer } from "./heatmap-layer";
import { axisPriceFormat, IndicatorLayer, type RenderedIndicator } from "./indicator-layer";
import { VolumeProfileLayer } from "./volume-profile-layer";

/** Logical index below which older history is requested while scrolling left. */
const HISTORY_EDGE = 20;
const VOLUME_SCALE_ID = "volume";
const VOLUME_ALPHA = "55";

/** What the drawing layer shows and reports; see DrawingLayer. */
export type ChartDrawings = {
  symbol: string;
  items: Drawing[];
  selectedId: string | null;
  hidden: boolean;
  tool: DrawingKind | null;
  magnet: boolean;
  barSeconds: number;
  labels: RenderLabels;
  onCreate: (drawing: Drawing) => void;
  onChange: (drawing: Drawing) => void;
  onSelect: (id: string | null) => void;
};

/** A price level drawn as a dashed line with a label on the price axis (active alerts). */
export type PriceLevel = {
  id: string;
  price: number;
  /** Label on the price axis. */
  title: string;
  /** Line colour; the accent colour when absent. */
  color?: string;
  style?: "solid" | "dashed" | "dotted";
};

const LEVEL_STYLE = { solid: LineStyle.Solid, dashed: LineStyle.Dashed, dotted: LineStyle.Dotted } as const;

/** A marker on a bar, e.g. the entries and exits of a backtest. */
export type ChartMarker = BarMarker;

type PriceChartProps = {
  candles: Candle[];
  drawings: ChartDrawings;
  /** Price lines: active alerts, paper positions with take-profit and stop-loss, open orders. */
  levels?: PriceLevel[];
  /** Bar markers, sorted by time. */
  markers?: ChartMarker[];
  indicators: RenderedIndicator[];
  chartType: ChartType;
  scaleMode: ScaleMode;
  autoScale: boolean;
  pricePrecision: number;
  showSeconds: boolean;
  onHover: (time: number | null) => void;
  onReachHistoryEdge: () => void;
  /** A click on the chart with the bar time under the pointer (e.g. to pick the replay start). */
  onChartClick?: (time: number | null) => void;
  /**
   * The main price axis switched auto scaling on or off by itself: wheel or drag on the axis turns
   * it off, a double click on the axis turns it back on.
   */
  onAutoScaleChange?: (autoScale: boolean) => void;
};

type ThemeColors = { text: string; foreground: string; grid: string; border: string; up: string; down: string; accent: string; background: string };

function readThemeColors(element: HTMLElement): ThemeColors {
  const styles = getComputedStyle(element);
  const token = (name: string) => styles.getPropertyValue(name).trim();
  return {
    text: token("--muted-foreground"),
    foreground: token("--foreground"),
    grid: token("--border"),
    border: token("--border"),
    up: token("--market-up"),
    down: token("--market-down"),
    accent: token("--primary"),
    background: token("--background"),
  };
}

const SCALE_MODE: Record<ScaleMode, PriceScaleMode> = {
  normal: PriceScaleMode.Normal,
  log: PriceScaleMode.Logarithmic,
  percent: PriceScaleMode.Percentage,
};

export function PriceChart(props: PriceChartProps) {
  const { candles, drawings, indicators, chartType, scaleMode, autoScale, pricePrecision, showSeconds, onHover, onReachHistoryEdge, onChartClick, onAutoScaleChange, levels, markers } = props;
  const locale = useLocale();
  const containerRef = useRef<HTMLDivElement>(null);
  const chartRef = useRef<IChartApi | null>(null);
  const colorsRef = useRef<ThemeColors | null>(null);
  const mainRef = useRef<ISeriesApi<SeriesType> | null>(null);
  const volumeRef = useRef<ISeriesApi<"Histogram"> | null>(null);
  const indicatorLayerRef = useRef<IndicatorLayer | null>(null);
  const drawingLayerRef = useRef<DrawingLayer | null>(null);
  const profileLayerRef = useRef<VolumeProfileLayer | null>(null);
  const heatmapLayerRef = useRef<HeatmapLayer | null>(null);
  const renderedRef = useRef<{ chartType: ChartType; first: number; last: number; length: number } | null>(null);
  const markersRef = useRef<{ series: ISeriesApi<SeriesType>; api: ISeriesMarkersPluginApi<Time> } | null>(null);
  const levelLinesRef = useRef<{ series: ISeriesApi<SeriesType>; lines: IPriceLine[] } | null>(null);
  const callbacksRef = useRef({ onHover, onReachHistoryEdge, onChartClick, onAutoScaleChange });
  const drawingCallbacksRef = useRef({ onCreate: drawings.onCreate, onChange: drawings.onChange, onSelect: drawings.onSelect });
  /** Auto scaling as the parent last set or was told; compared with the chart after axis gestures. */
  const autoScaleRef = useRef(autoScale);
  /** Scale mode last set on which chart instance. */
  const appliedModeRef = useRef<{ chart: IChartApi; mode: ScaleMode } | null>(null);

  useEffect(() => {
    callbacksRef.current = { onHover, onReachHistoryEdge, onChartClick, onAutoScaleChange };
  }, [onHover, onReachHistoryEdge, onChartClick, onAutoScaleChange]);

  useEffect(() => {
    drawingCallbacksRef.current = { onCreate: drawings.onCreate, onChange: drawings.onChange, onSelect: drawings.onSelect };
  }, [drawings.onCreate, drawings.onChange, drawings.onSelect]);

  // Create the chart once per mount.
  useEffect(() => {
    const container = containerRef.current;
    if (!container) {
      return;
    }
    const colors = readThemeColors(container);
    colorsRef.current = colors;
    const chart = createChart(container, {
      autoSize: true,
      layout: {
        background: { color: colors.background },
        textColor: colors.text,
        fontFamily: "JetBrains Mono Variable, ui-monospace, monospace",
        // The library's logo injects a <style> element without the CSP nonce; the workspace shows
        // its own attribution link instead (licence: notice plus a link to tradingview.com).
        attributionLogo: false,
      },
      grid: { vertLines: { color: colors.grid }, horzLines: { color: colors.grid } },
      crosshair: { mode: CrosshairMode.Normal },
      rightPriceScale: { borderColor: colors.border },
      timeScale: { borderColor: colors.border, rightOffset: 8 },
    });
    const volume = chart.addSeries(HistogramSeries, { priceScaleId: VOLUME_SCALE_ID, priceFormat: { type: "volume" }, lastValueVisible: false, priceLineVisible: false });
    chart.priceScale(VOLUME_SCALE_ID).applyOptions({ scaleMargins: { top: 0.8, bottom: 0 } });

    const handleCrosshair = (param: MouseEventParams<Time>) => {
      callbacksRef.current.onHover(typeof param.time === "number" ? param.time : null);
    };
    const handleRange = (range: { from: number; to: number } | null) => {
      if (range && range.from < HISTORY_EDGE) {
        callbacksRef.current.onReachHistoryEdge();
      }
    };
    const handleClick = (param: MouseEventParams<Time>) => {
      callbacksRef.current.onChartClick?.(typeof param.time === "number" ? param.time : null);
    };
    // The library reports a double tap as a double click too: it enlarges an indicator pane, and
    // again (or on the price pane) brings the panes back.
    const handleDoubleClick = (param: MouseEventParams<Time>) => {
      if (param.paneIndex !== undefined) {
        indicatorLayerRef.current?.toggleEnlarged(param.paneIndex);
      }
    };
    // Axis gestures change auto scaling inside the library; report it so the toolbar stays right.
    const reportAutoScale = () => {
      if (chartRef.current !== chart) {
        return;
      }
      const actual = chart.priceScale("right").options().autoScale;
      if (actual !== autoScaleRef.current) {
        autoScaleRef.current = actual;
        callbacksRef.current.onAutoScaleChange?.(actual);
      }
    };
    const reportLater = () => window.setTimeout(reportAutoScale, 0);
    const detachWheel = attachAxisWheel(chart, container, (paneIndex) => {
      if (paneIndex === 0) {
        reportAutoScale();
      }
    });
    const detachDrag = attachPriceDrag(chart, container, reportAutoScale);
    container.addEventListener("pointerup", reportLater);
    container.addEventListener("dblclick", reportLater);
    chart.subscribeCrosshairMove(handleCrosshair);
    chart.subscribeClick(handleClick);
    chart.subscribeDblClick(handleDoubleClick);
    chart.timeScale().subscribeVisibleLogicalRangeChange(handleRange);
    chartRef.current = chart;
    volumeRef.current = volume;
    // Locale and precision are set before every sync (setNumberFormat in the data effect).
    indicatorLayerRef.current = new IndicatorLayer(chart, "en", 2);
    profileLayerRef.current = new VolumeProfileLayer(chart);
    heatmapLayerRef.current = new HeatmapLayer(chart);
    drawingLayerRef.current = new DrawingLayer(
      chart,
      container,
      {
        onCreate: (drawing) => drawingCallbacksRef.current.onCreate(drawing),
        onChange: (drawing) => drawingCallbacksRef.current.onChange(drawing),
        onSelect: (id) => drawingCallbacksRef.current.onSelect(id),
      },
      { up: colors.up, down: colors.down, text: colors.foreground, background: colors.background, accent: colors.accent },
    );

    return () => {
      detachWheel();
      detachDrag();
      container.removeEventListener("pointerup", reportLater);
      container.removeEventListener("dblclick", reportLater);
      drawingLayerRef.current?.destroy();
      drawingLayerRef.current = null;
      profileLayerRef.current?.destroy();
      profileLayerRef.current = null;
      heatmapLayerRef.current?.destroy();
      heatmapLayerRef.current = null;
      indicatorLayerRef.current?.destroy();
      indicatorLayerRef.current = null;
      chart.unsubscribeCrosshairMove(handleCrosshair);
      chart.unsubscribeClick(handleClick);
      chart.unsubscribeDblClick(handleDoubleClick);
      chart.timeScale().unsubscribeVisibleLogicalRangeChange(handleRange);
      chart.remove();
      chartRef.current = null;
      mainRef.current = null;
      volumeRef.current = null;
      renderedRef.current = null;
    };
  }, []);

  // Locale-dependent formatting and time axis details. Price labels are formatted per series
  // (axisPriceFormat): the main series here, indicators in the indicator layer.
  useEffect(() => {
    mainRef.current?.applyOptions({ priceFormat: axisPriceFormat("price", locale, pricePrecision) });
    chartRef.current?.applyOptions({
      localization: {
        locale,
        timeFormatter: (time: Time) => formatCrosshairTime(Number(time), showSeconds, locale),
      },
      timeScale: {
        timeVisible: true,
        secondsVisible: showSeconds,
        tickMarkFormatter: (time: Time, tickMarkType: number) => formatTickMark(Number(time), tickMarkType, locale),
      },
    });
  }, [locale, pricePrecision, showSeconds]);

  // Price scale mode and auto scaling. The mode is set only when it changes: setting the percentage
  // mode makes the library switch auto scaling on, which would undo a manual range on every update.
  useEffect(() => {
    const chart = chartRef.current;
    if (!chart) {
      return;
    }
    const scale = chart.priceScale("right");
    const applied = appliedModeRef.current;
    if (applied?.chart !== chart || applied.mode !== scaleMode) {
      appliedModeRef.current = { chart, mode: scaleMode };
      scale.applyOptions({ mode: SCALE_MODE[scaleMode], autoScale });
    } else {
      scale.applyOptions({ autoScale });
    }
    const actual = scale.options().autoScale;
    autoScaleRef.current = actual;
    if (actual !== autoScale) {
      callbacksRef.current.onAutoScaleChange?.(actual);
    }
  }, [scaleMode, autoScale]);

  // Data: full redraw when the series changes shape, cheap update for live ticks.
  useEffect(() => {
    const chart = chartRef.current;
    const colors = colorsRef.current;
    const volume = volumeRef.current;
    if (!chart || !colors || !volume) {
      return;
    }
    const rendered = renderedRef.current;
    if (!mainRef.current || rendered?.chartType !== chartType) {
      if (mainRef.current) {
        drawingLayerRef.current?.detach();
        profileLayerRef.current?.detach();
        heatmapLayerRef.current?.detach();
        chart.removeSeries(mainRef.current);
      }
      mainRef.current = addMainSeries(chart, chartType, colors, axisPriceFormat("price", locale, pricePrecision));
      profileLayerRef.current?.attachTo(mainRef.current);
      heatmapLayerRef.current?.attachTo(mainRef.current);
      drawingLayerRef.current?.attachTo(mainRef.current);
      renderedRef.current = null;
    }
    const main = mainRef.current;
    const data = chartType === "heikinAshi" ? heikinAshi(candles) : candles;
    const first = candles[0]?.time ?? 0;
    const last = candles.at(-1)?.time ?? 0;
    const previous = renderedRef.current;
    // A live tick changes the newest bar or adds one. Fewer bars (replay going back, a shorter
    // list) or an older last bar need a full redraw: the library refuses updates to older bars.
    const grown = candles.length - (previous?.length ?? 0);
    const isLiveTick = previous !== null && previous.first === first && (grown === 0 || grown === 1) && last >= previous.last && candles.length > 0;

    if (isLiveTick && chartType !== "heikinAshi") {
      const last = candles[candles.length - 1];
      main.update(toPoint(last, chartType));
      volume.update(toVolumePoint(last, colors));
    } else {
      if (candles.length > 0 && !previous?.length) {
        // First data of this series (new chart, other chart type, loaded symbol): the price scale
        // has no range yet, and a manual range is never stored. Without auto scaling the series
        // and the price axis would stay empty, so the data always arrives with auto scaling on
        // and the parent is told (toolbar, settings). Switching it off afterwards keeps the range.
        chart.priceScale("right").applyOptions({ autoScale: true });
        if (!autoScaleRef.current) {
          autoScaleRef.current = true;
          callbacksRef.current.onAutoScaleChange?.(true);
        }
      }
      const visible = chart.timeScale().getVisibleLogicalRange();
      if (chartType === "baseline" && candles.length > 0) {
        // The baseline splits gains and losses relative to the first loaded close.
        main.applyOptions({ baseValue: { type: "price", price: candles[0].close } });
      }
      main.setData(data.map((candle) => toPoint(candle, chartType)));
      volume.setData(candles.map((candle) => toVolumePoint(candle, colors)));
      // Prepended history shifts every logical index; keep the viewer looking at the same bars.
      const prepended = previous && first < previous.first ? candles.length - previous.length : 0;
      if (visible && prepended > 0) {
        chart.timeScale().setVisibleLogicalRange({ from: visible.from + prepended, to: visible.to + prepended });
      }
    }
    renderedRef.current = { chartType, first, last, length: candles.length };
    const layer = indicatorLayerRef.current;
    if (layer) {
      layer.setNumberFormat(locale, pricePrecision);
      layer.sync(indicators, candles, isLiveTick);
    }
    profileLayerRef.current?.update(indicators, candles);
  }, [candles, indicators, chartType, pricePrecision, locale]);

  // Price levels: lines on the main series, recreated when the series is replaced.
  useEffect(() => {
    const main = mainRef.current;
    const colors = colorsRef.current;
    if (!main || !colors) {
      return;
    }
    const previous = levelLinesRef.current;
    if (previous?.series === main) {
      previous.lines.forEach((line) => main.removePriceLine(line));
    }
    const lines = (levels ?? []).map((level) =>
      main.createPriceLine({
        price: level.price,
        color: level.color ?? colors.accent,
        lineWidth: 1,
        lineStyle: LEVEL_STYLE[level.style ?? "dashed"],
        axisLabelVisible: true,
        title: level.title,
      }),
    );
    levelLinesRef.current = { series: main, lines };
  }, [levels, chartType]);

  // Bar markers, moved to a new series when the style changes.
  useEffect(() => {
    const main = mainRef.current;
    if (!main) {
      return;
    }
    if (markersRef.current?.series !== main) {
      if (!markers?.length && !markersRef.current) {
        return;
      }
      markersRef.current = { series: main, api: createSeriesMarkers(main, []) };
    }
    markersRef.current.api.setMarkers(
      (markers ?? []).map((marker): SeriesMarker<Time> => {
        const common = { time: marker.time as UTCTimestamp, shape: marker.shape, color: marker.color, text: marker.text, size: marker.size };
        return marker.position === "atPriceMiddle" ? { ...common, position: marker.position, price: marker.price } : { ...common, position: marker.position };
      }),
    );
  }, [markers, chartType]);

  // Drawings: repainted on every change of the drawings, the tool state or the bars.
  const { symbol, items, selectedId, hidden, tool, magnet, barSeconds, labels } = drawings;
  useEffect(() => {
    drawingLayerRef.current?.update({
      symbol,
      drawings: items,
      selectedId,
      hidden,
      tool,
      magnet,
      candles,
      barSeconds,
      formatPrice: priceFormatter(locale, pricePrecision),
      labels,
    });
  }, [symbol, items, selectedId, hidden, tool, magnet, candles, barSeconds, labels, locale, pricePrecision, chartType]);

  // Liquidity heatmaps behind the candles; after the data effect, which attaches the layer.
  useEffect(() => {
    heatmapLayerRef.current?.update(indicators, candles, barSeconds);
  }, [indicators, candles, barSeconds, chartType]);

  return <div ref={containerRef} className="h-full w-full" />;
}

function addMainSeries(chart: IChartApi, chartType: ChartType, colors: ThemeColors, priceFormat: ReturnType<typeof axisPriceFormat>): ISeriesApi<SeriesType> {
  const candleColors = { upColor: colors.up, downColor: colors.down, borderUpColor: colors.up, borderDownColor: colors.down, wickUpColor: colors.up, wickDownColor: colors.down };
  switch (chartType) {
    case "hollow":
      return chart.addSeries(CandlestickSeries, { ...candleColors, upColor: "rgba(0,0,0,0)", priceFormat });
    case "bars":
      return chart.addSeries(BarSeries, { upColor: colors.up, downColor: colors.down, priceFormat });
    case "line":
      return chart.addSeries(LineSeries, { color: colors.accent, lineWidth: 2, priceFormat });
    case "step":
      return chart.addSeries(LineSeries, { color: colors.accent, lineWidth: 2, lineType: LineType.WithSteps, priceFormat });
    case "area":
      return chart.addSeries(AreaSeries, { lineColor: colors.accent, topColor: `${colors.accent}55`, bottomColor: `${colors.accent}05`, lineWidth: 2, priceFormat });
    case "baseline":
      return chart.addSeries(BaselineSeries, {
        topLineColor: colors.up,
        topFillColor1: `${colors.up}44`,
        topFillColor2: `${colors.up}08`,
        bottomLineColor: colors.down,
        bottomFillColor1: `${colors.down}08`,
        bottomFillColor2: `${colors.down}44`,
        priceFormat,
      });
    default:
      return chart.addSeries(CandlestickSeries, { ...candleColors, priceFormat });
  }
}

function toPoint(candle: Candle, chartType: ChartType) {
  const time = candle.time as UTCTimestamp;
  if (chartType === "line" || chartType === "step" || chartType === "area" || chartType === "baseline") {
    return { time, value: candle.close };
  }
  return { time, open: candle.open, high: candle.high, low: candle.low, close: candle.close };
}

function toVolumePoint(candle: Candle, colors: ThemeColors) {
  const color = candle.close >= candle.open ? colors.up : colors.down;
  return { time: candle.time as UTCTimestamp, value: candle.volume, color: `${color}${VOLUME_ALPHA}` };
}
