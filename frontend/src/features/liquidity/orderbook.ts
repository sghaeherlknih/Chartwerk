/**
 * The recorded order books as a heatmap: resting buy orders (bids) below the price, sell orders
 * (asks) above it, per column of the chart's timeframe.
 */
import type { Heatmap, OrderBookColumn } from "./types";

/** Upper bound of columns kept, like the backend's per-request limit. */
export const MAX_ORDER_BOOK_COLUMNS = 1000;

export function orderBookHeatmap(columns: readonly OrderBookColumn[], period: number): Heatmap {
  return {
    columns: columns.map((column) => ({
      time: column.time,
      step: column.step,
      lowerFrom: column.bidsFrom,
      lower: column.bids,
      upperFrom: column.asksFrom,
      upper: column.asks,
    })),
    period,
    extendLast: false,
  };
}

/** Adds newly read columns; a newer reading of the same column replaces the older one. */
export function mergeOrderBookColumns(current: readonly OrderBookColumn[], incoming: readonly OrderBookColumn[]): OrderBookColumn[] {
  if (incoming.length === 0) {
    return current as OrderBookColumn[];
  }
  const byTime = new Map(current.map((column) => [column.time, column]));
  for (const column of incoming) {
    byTime.set(column.time, column);
  }
  return [...byTime.values()].sort((a, b) => a.time - b.time).slice(-MAX_ORDER_BOOK_COLUMNS);
}
