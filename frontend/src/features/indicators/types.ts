/**
 * Declarative description of indicators: what they need as input, what they draw and how they are
 * computed. The chart renders any definition without indicator-specific code.
 */
import type { Candle } from "@/features/chart/types";
import type { Heatmap } from "@/features/liquidity/types";
import type { Source } from "./math";

export type IndicatorCategory = "movingAverages" | "bands" | "trend" | "oscillators" | "volatility" | "volume" | "liquidity";

export type InputDefinition =
  | { key: string; kind: "int"; default: number; min: number; max: number }
  | { key: string; kind: "float"; default: number; min: number; max: number; step: number }
  | { key: string; kind: "source"; default: Source };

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

/** How values are formatted in the legend. "price" uses the symbol's precision. */
export type ValueFormat = "price" | "number" | "volume";

export type InputValues = Record<string, number | string>;

/** Result of a computation: one series per plot key, optional per-bar colours. */
export type IndicatorOutput = {
  plots: Record<string, number[]>;
  colors?: Record<string, (string | undefined)[]>;
  /** Number of values beyond the last bar (plots drawn into the future, e.g. the Ichimoku cloud). */
  futureBars?: number;
};

export type IndicatorDefinition = {
  type: string;
  category: IndicatorCategory;
  /** "overlay" draws on the price chart, "pane" in its own window below it. */
  placement: "overlay" | "pane";
  inputs: InputDefinition[];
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
   */
  render?: "series" | "profile" | "heatmap";
  compute: (candles: readonly Candle[], inputs: InputValues) => IndicatorOutput;
};

/** Plot appearance chosen by the user. */
export type PlotStyleConfig = { color: string; width: number };

/** One indicator on the chart, as stored in the chart settings. */
export type IndicatorConfig = {
  id: string;
  type: string;
  inputs: InputValues;
  plots: Record<string, PlotStyleConfig>;
  visible: boolean;
};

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
};
