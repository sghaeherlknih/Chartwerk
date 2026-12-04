import { describe, expect, it } from "vitest";
import { MAX_ORDER_BOOK_COLUMNS, mergeOrderBookColumns, orderBookHeatmap } from "@/features/liquidity/orderbook";
import type { OrderBookColumn } from "@/features/liquidity/types";

const column = (time: number, bidsFrom = 2090): OrderBookColumn => ({ time, step: 0.05, bidsFrom, bids: [104.5, 0, 209.8], asksFrom: bidsFrom + 12, asks: [105.1] });

describe("order book heatmap", () => {
  it("adds newer columns and lets a newer reading of a column replace the older one", () => {
    const current = [column(60), column(120)];

    const merged = mergeOrderBookColumns(current, [column(180), column(120, 3000)]);

    expect(merged.map((entry) => entry.time)).toEqual([60, 120, 180]);
    expect(merged[1].bidsFrom).toBe(3000);
    expect(mergeOrderBookColumns(current, [])).toBe(current);
  });

  it("keeps at most the newest columns", () => {
    const many = Array.from({ length: MAX_ORDER_BOOK_COLUMNS }, (_, i) => column(60 * (i + 1)));

    const merged = mergeOrderBookColumns(many, [column(60 * (MAX_ORDER_BOOK_COLUMNS + 1))]);

    expect(merged).toHaveLength(MAX_ORDER_BOOK_COLUMNS);
    expect(merged[0].time).toBe(120);
    expect(merged.at(-1)?.time).toBe(60 * (MAX_ORDER_BOOK_COLUMNS + 1));
  });

  it("draws bids below and asks above the price, one column per bar", () => {
    const heatmap = orderBookHeatmap([column(60)], 300);

    expect(heatmap).toEqual({
      period: 300,
      extendLast: false,
      // Three cells: the strongest one is the full strength.
      reference: 209.8,
      columns: [{ time: 60, step: 0.05, lowerFrom: 2090, lower: [104.5, 0, 209.8], upperFrom: 2102, upper: [105.1] }],
    });
  });
});
