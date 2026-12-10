/**
 * Declarative description of indicators: what they need as input, what they draw and how they are
 * computed. The chart renders any definition without indicator-specific code.
 */
import type { Candle } from "@/features/chart/types";
import type { Heatmap } from "@/features/liquidity/types";
import type { Source } from "./math";

export type IndicatorCategory = "movingAverages" | "bands" | "trend" | "oscillators" | "volatility" | "volume" | "liquidity" | "derivatives";

export type InputDefinition =
  | { key: string; kind: "int"; default: number; min: number; max: number }
  | { key: string; kind: "float"; default: number; min: number; max: number; step: number }
  | { key: string; kind: "source"; default: Source };

/** One of a few named options, e.g. the unit a value is shown in; offered in this order. Indicators only. */
export type ChoiceInputDefinition = { key: string; kind: "choice"; default: string; options: readonly string[] };

export type IndicatorInputDefinition = InputDefinition | ChoiceInputDefinition;

export type PlotStyle = "line" | "histogram" | "dots";

export type PlotDefinition = {
  key: string;
  style: PlotStyle;
  color: string;
  width?: number;
};

/** A filled area between two plots; `colorBelow` is used where the first plot is below the second. */
export type BandDefinition = {
  upper: string;
  lower: string;
  color: string;
  colorBelow?: string;
};

/** How values are formatted in the legend. "price" uses the symbol's precision, "percent" a percent sign and four decimals below 1, else two. */
export type ValueFormat = "price" | "number" | "volume" | "percent";

export type InputValues = Record<string, number | string>;

/** Result of a computation: one series per plot key, optional per-bar colours. */
export type IndicatorOutput = {
  plots: Record<string, number[]>;
  colors?: Record<string, (string | undefined)[]>;
  /** Number of values beyond the last bar (plots drawn into the future, e.g. the Ichimoku cloud). */
  futureBars?: number;
  /**
   * Changes when the values change while the bars stay the same, e.g. when data from the backend
   * arrived; the chart then redraws every value instead of only the last one.
   */
  revision?: string;
};

export type IndicatorDefinition = {
  type: string;
  category: IndicatorCategory;
  /** "overlay" draws on the price chart, "pane" in its own window below it. */
  placement: "overlay" | "pane";
  inputs: IndicatorInputDefinition[];
  plots: PlotDefinition[];
  bands?: BandDefinition[];
  /** Horizontal guide lines, e.g. 30 and 70 for the RSI. */
  levels?: number[];
  /** Fixed value range of the pane, e.g. 0 to 100. */
  range?: { min: number; max: number };
  format: ValueFormat;
  /**
   * "series" (default) draws the plots as chart series. "profile" is drawn by the volume profile
   * layer from the visible bars; its plots only define the colours and compute returns nothing.
   * "heatmap" is drawn by the heatmap layer from data the backend delivers (features/liquidity).
   * "markers" are bar markers from data the backend delivers; their plots only define the colours.
   */
  render?: "series" | "profile" | "heatmap" | "markers";
  compute: (candles: readonly Candle[], inputs: InputValues) => IndicatorOutput;
};

/** Plot appearance chosen by the user. */
export type PlotStyleConfig = { color: string; width: number };

/**
 * Where a "pane" indicator is drawn instead of a window of its own: in the window of the visible
 * pane indicator listed before it, on that window's scale or on a scale of its own (no axis).
 */
export const PANE_CHOICES = ["above", "aboveOwnScale"] as const;
export type PaneChoice = (typeof PANE_CHOICES)[number];

/** One indicator on the chart, as stored in the chart settings. */
export type IndicatorConfig = {
  id: string;
  type: string;
  inputs: InputValues;
  plots: Record<string, PlotStyleConfig>;
  visible: boolean;
  /** Absent: a window of its own. */
  pane?: PaneChoice;
};

/**
 * A marker on a bar: the entries and exits of a backtest, a purchase, recorded liquidations. A
 * marker at a price sits on that price instead of above or below the bar.
 */
export type BarMarker = {
  /** Open time of the bar, Unix seconds. */
  time: number;
  shape: "arrowUp" | "arrowDown" | "circle" | "square";
  color: string;
  text?: string;
  /** Size relative to the usual marker (1). */
  size?: number;
} & ({ position: "aboveBar" | "belowBar" } | { position: "atPriceMiddle"; price: number });

/** An indicator ready to draw: its configuration, definition and computed values. */
export type RenderedIndicator = {
  config: IndicatorConfig;
  definition: IndicatorDefinition;
  output: IndicatorOutput;
  /** Shown instead of the built-in name, e.g. a script's name. */
  label?: string;
  /** Why nothing is drawn, e.g. a script error. */
  error?: string;
  /** A remark shown next to the name, e.g. where a heatmap's data comes from. */
  note?: string;
  /** The data of a "heatmap" indicator, once loaded. */
  heatmap?: Heatmap;
  /** The bar markers of a "markers" indicator, once loaded; sorted by time. */
  markers?: BarMarker[];
};
