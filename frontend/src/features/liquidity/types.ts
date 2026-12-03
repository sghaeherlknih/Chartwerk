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
  columns: HeatmapColumn[];
  /** Length of one column in seconds. */
  period: number;
  /** The last column reaches to the right edge of the chart: the levels that are open now. */
  extendLast: boolean;
};

/** Open interest of a perpetual at one moment, as /api/v1/market/open-interest delivers it. */
export type OpenInterestPoint = { time: number; openInterest: number; value: number };

export type OpenInterestResponse = { symbol: string; period: string; points: OpenInterestPoint[] };

/** One recorded order book, as /api/v1/market/orderbook delivers it. */
export type OrderBookColumn = { time: number; step: number; bidsFrom: number; bids: number[]; asksFrom: number; asks: number[] };

export type OrderBookResponse = { recorded: boolean; symbols: string[]; columns: OrderBookColumn[] };
