/**
 * Market data shapes as delivered by the backend's /api/v1/market routes.
 */

/** One OHLCV bar; `time` is the bar's open time in Unix seconds. */
export type Candle = {
  time: number;
  open: number;
  high: number;
  low: number;
  close: number;
  volume: number;
};

export type SymbolInfo = {
  symbol: string;
  base: string;
  quote: string;
  pricePrecision: number;
};

export type Ticker = {
  symbol: string;
  lastPrice: number;
  openPrice: number;
  highPrice: number;
  lowPrice: number;
  volume: number;
  quoteVolume: number;
  changePercent: number;
};

export type CandleResponse = {
  symbol: SymbolInfo;
  interval: string;
  candles: Candle[];
  /** Whether older bars may exist (pages of custom timeframes can be shorter than requested). */
  hasMore?: boolean;
};

export type CandleUpdate = {
  symbol: string;
  interval: string;
  candle: Candle;
  closed: boolean;
};

/** State of the live connection as shown to the user. */
export type ConnectionState = "connecting" | "live" | "reconnecting" | "offline";

export const CHART_TYPES = ["candles", "hollow", "bars", "heikinAshi", "line", "step", "area", "baseline"] as const;
export type ChartType = (typeof CHART_TYPES)[number];

export const SCALE_MODES = ["normal", "log", "percent"] as const;
export type ScaleMode = (typeof SCALE_MODES)[number];
