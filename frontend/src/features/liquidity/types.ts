/**
 * Heatmaps drawn behind the candles: the estimated liquidation levels of leveraged futures
 * positions, and the recorded order book. Both are columns over time of values per price bucket.
 */

/**
 * One column of a heatmap. Bucket k covers the prices from k * step up to (k + 1) * step;
 * `lower[i]` is bucket `lowerFrom + i`, `upper[i]` bucket `upperFrom + i`. The lower side lies
 * below the price (bids, liquidations of longs), the upper side above it (asks, liquidations of
 * shorts). Values are in the quote currency.
 */
export type HeatmapColumn = {
  /** Start of the column, Unix seconds. */
  time: number;
  step: number;
  lowerFrom: number;
  lower: ArrayLike<number>;
  upperFrom: number;
  upper: ArrayLike<number>;
};

export type Heatmap = {
  /** Oldest first. A column lasts until the next one begins, at most `period` seconds. */
  columns: HeatmapColumn[];
  /** Longest a column lasts, in seconds. */
  period: number;
  /** The last column reaches to the right edge of the chart: the levels that are open now. */
  extendLast: boolean;
  /** The value drawn at full strength (heatmap-scale); the same for every part of the heatmap. */
  reference: number;
};

/**
 * Open interest at one moment, as /api/v1/market/open-interest delivers it: in units of the pair's
 * base asset, and its value in the pair's quote currency (0 when the perpetual is quoted in
 * another one).
 */
export type OpenInterestPoint = { time: number; openInterest: number; value: number };

/**
 * `perpetual` names the contract the readings come from: the pair's own, or for pairs without one
 * the base asset's USDT contract (BTCUSDT for BTCEUR); empty when there is none. `recorded` tells
 * whether the backend records that contract, so its history reaches beyond the provider's month.
 */
export type OpenInterestResponse = { symbol: string; period: string; perpetual: string; recorded: boolean; points: OpenInterestPoint[] };

/** One recorded order book, as /api/v1/market/orderbook delivers it. */
export type OrderBookColumn = { time: number; step: number; bidsFrom: number; bids: number[]; asksFrom: number; asks: number[] };

export type OrderBookResponse = { recorded: boolean; symbols: string[]; columns: OrderBookColumn[] };

/**
 * The recorded liquidations of one bar and side, as /api/v1/market/liquidations delivers them.
 * `side` is the liquidated position. `quantity` is in units of the pair's base asset; `value` and
 * `price` (the average) are in the contract's quote currency.
 */
export type LiquidationBar = { time: number; side: "long" | "short"; count: number; quantity: number; value: number; price: number };

/**
 * `perpetual` names the recorded contract the liquidations come from (empty when none stands for
 * the pair); `sameQuote` tells whether its prices are in the pair's quote currency, so they fit the
 * chart. `symbols` lists the recorded contracts.
 */
export type LiquidationsResponse = { recorded: boolean; perpetual: string; sameQuote: boolean; symbols: string[]; bars: LiquidationBar[] };
