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
  /** The part of `volume` bought by takers (market buys); missing for stocks and from older backends. */
  buyVolume?: number;
};

export type AssetClass = "crypto" | "stock";

export type SymbolInfo = {
  symbol: string;
  base: string;
  quote: string;
  pricePrecision: number;
  /** Missing in answers of older backends: treat as crypto. */
  assetClass?: AssetClass;
  /** Full name of a stock, e.g. "Apple". */
  name?: string;
};

/** Whether the symbol is a US stock (regular trading hours, no second bars, 500-bar window). */
export function isStock(info: SymbolInfo | null | undefined): boolean {
  return info?.assetClass === "stock";
}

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

/** State of the live connection as shown to the user ("closed": stock market outside trading hours). */
/** "limited": a stock beyond the live data limit, updated every few seconds instead of streamed. */
export type ConnectionState = "connecting" | "live" | "limited" | "reconnecting" | "offline" | "closed";

export const CHART_TYPES = ["candles", "hollow", "bars", "heikinAshi", "line", "step", "area", "baseline"] as const;
export type ChartType = (typeof CHART_TYPES)[number];

export const SCALE_MODES = ["normal", "log", "percent"] as const;
export type ScaleMode = (typeof SCALE_MODES)[number];
