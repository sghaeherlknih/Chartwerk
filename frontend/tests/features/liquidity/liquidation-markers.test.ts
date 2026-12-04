import { describe, expect, it } from "vitest";
import type { Candle } from "@/features/chart/types";
import { liquidationMarks, MAX_LIQUIDATION_BARS, mergeLiquidationBars, type LiquidationStyle } from "@/features/liquidity/liquidation-markers";
import type { LiquidationBar } from "@/features/liquidity/types";

const bar = (time: number): Candle => ({ time, open: 100, high: 101, low: 99, close: 100, volume: 1 });

/** Hourly synthetic bars (no real data). */
const candles = [bar(3600), bar(7200), bar(10_800)];

/** A synthetic liquidation sum: `quantity` units at `price`. */
function liquidated(time: number, side: LiquidationBar["side"], quantity: number, price = 100): LiquidationBar {
  return { time, side, count: 1, quantity, value: quantity * price, price };
}

const style: LiquidationStyle = { longColor: "#ef5350", shortColor: "#26a69a", minValue: 0, sameQuote: true, formatValue: (value) => `${value}` };

describe("mergeLiquidationBars", () => {
  it("replaces what a newer reading covers and keeps the older bars", () => {
    const current = [liquidated(3600, "long", 1), liquidated(7200, "long", 1), liquidated(7200, "short", 1)];
    const incoming = [liquidated(7200, "long", 2), liquidated(10_800, "short", 3)];

    const merged = mergeLiquidationBars(current, incoming, 7200);

    expect(merged.map((entry) => [entry.time, entry.side, entry.quantity])).toEqual([
      [3600, "long", 1],
      [7200, "long", 2],
      [10_800, "short", 3],
    ]);
  });

  it("takes a full reading as it is and keeps at most the newest bars", () => {
    expect(mergeLiquidationBars([liquidated(3600, "long", 1)], [], null)).toEqual([]);

    const many = Array.from({ length: MAX_LIQUIDATION_BARS + 10 }, (_, i) => liquidated(i * 60, "long", 1));
    const merged = mergeLiquidationBars([], many, null);
    expect(merged).toHaveLength(MAX_LIQUIDATION_BARS);
    expect(merged[0].time).toBe(600);
  });
});

describe("liquidationMarks", () => {
  it("puts a marker at the average price, sized by value, with the value on the largest", () => {
    const marks = liquidationMarks([liquidated(3600, "long", 4, 99.5), liquidated(3600, "short", 1, 100.5), liquidated(10_800, "long", 1, 99)], candles, 3600, style);

    expect(marks.markers).toEqual([
      { time: 3600, position: "atPriceMiddle", price: 99.5, shape: "circle", color: "#ef5350", size: 3, text: "398" },
      { time: 3600, position: "atPriceMiddle", price: 100.5, shape: "circle", color: "#26a69a", size: 1.8, text: undefined },
      { time: 10_800, position: "atPriceMiddle", price: 99, shape: "circle", color: "#ef5350", size: 1.8, text: undefined },
    ]);
    expect(marks.longs).toEqual([398, NaN, 99]);
    expect(marks.shorts).toEqual([100.5, NaN, NaN]);
  });

  it("puts markers below (longs) or above (shorts) the bar when the prices do not fit the chart", () => {
    const marks = liquidationMarks([liquidated(7200, "long", 1), liquidated(7200, "short", 1)], candles, 3600, { ...style, sameQuote: false });

    expect(marks.markers.map((marker) => [marker.time, marker.position])).toEqual([
      [7200, "belowBar"],
      [7200, "aboveBar"],
    ]);
  });

  it("leaves out small liquidations and those outside the chart's bars", () => {
    const marks = liquidationMarks(
      [liquidated(0, "long", 50), liquidated(3600, "long", 0.5), liquidated(7200, "short", 2), liquidated(14_400, "long", 50)],
      candles,
      3600,
      { ...style, minValue: 100 },
    );

    expect(marks.markers.map((marker) => [marker.time, marker.color])).toEqual([[7200, "#26a69a"]]);
    // The legend still shows every liquidation on the chart's bars.
    expect(marks.longs).toEqual([50, NaN, NaN]);
  });

  it("sums several readings that fall into one bar of the chart", () => {
    const marks = liquidationMarks([liquidated(3600, "long", 1, 100), liquidated(5400, "long", 1, 98)], candles, 3600, style);

    expect(marks.markers).toHaveLength(1);
    expect(marks.markers[0]).toMatchObject({ time: 3600, price: 99, text: "198" });
  });
});
