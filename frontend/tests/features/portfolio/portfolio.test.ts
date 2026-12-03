import { describe, expect, it } from "vitest";
import type { Candle } from "@/features/chart/types";
import { lotCost, portfolioCurrency, purchaseMarkers, summarize, utcToday, type Lot } from "@/features/portfolio/portfolio";

// Synthetic purchases, not real holdings.
const lots: Lot[] = [
  // 0.5 BTC for 10,000.00 € (20,000 €/BTC), 10,800.00 $.
  { acquiredAt: "2024-05-10T08:30:00Z", sats: 50_000_000, costCents: 1_000_000, costUsdCents: 1_080_000, estimated: false, taxFreeFrom: "2025-05-11" },
  // 0.25 BTC for 12,500.00 € (50,000 €/BTC), no dollar rate.
  { acquiredAt: "2026-02-01T12:00:00Z", sats: 25_000_000, costCents: 1_250_000, costUsdCents: null, estimated: true, taxFreeFrom: "2027-02-02" },
];

const bar = (time: number): Candle => ({ time, open: 1, high: 1, low: 1, close: 1, volume: 1 });

describe("portfolioCurrency", () => {
  it("shows the purchases in the BTCEUR and BTCUSD charts only", () => {
    expect(portfolioCurrency("BTCEUR")).toBe("EUR");
    expect(portfolioCurrency("BTCUSD")).toBe("USD");
    expect(portfolioCurrency("BTCUSDT")).toBeNull();
    expect(portfolioCurrency("ETHEUR")).toBeNull();
  });
});

describe("lotCost", () => {
  it("takes the cost in the chart's currency", () => {
    expect(lotCost(lots[0], "EUR")).toBe(10_000);
    expect(lotCost(lots[0], "USD")).toBe(10_800);
    expect(lotCost(lots[1], "USD")).toBeNull();
  });
});

describe("summarize", () => {
  it("values each purchase and the total at the current price in euros", () => {
    const summary = summarize(lots, "EUR", 40_000, "2026-12-03");

    expect(summary.btc).toBeCloseTo(0.75);
    expect(summary.cost).toBe(22_500);
    expect(summary.value).toBeCloseTo(30_000);
    expect(summary.profit).toBeCloseTo(7_500);
    expect(summary.profitShare).toBeCloseTo(7_500 / 22_500);
    expect(summary.averagePrice).toBeCloseTo(30_000);
    expect(summary.withoutCost).toBe(0);
    expect(summary.taxFreeBtc).toBeCloseTo(0.5);

    const [first, second] = summary.rows;
    expect(first.time).toBe(Date.parse("2024-05-10T08:30:00Z") / 1000);
    expect(first.buyPrice).toBeCloseTo(20_000);
    expect(first.profit).toBeCloseTo(10_000);
    expect(first.profitShare).toBeCloseTo(1);
    expect(first.taxFree).toBe(true);
    expect(second.profit).toBeCloseTo(-2_500);
    expect(second.profitShare).toBeCloseTo(-0.2);
    expect(second.estimated).toBe(true);
    expect(second.taxFree).toBe(false);
  });

  it("leaves purchases without a dollar rate out of the dollar sums and counts them", () => {
    const summary = summarize(lots, "USD", 43_000, "2026-12-03");

    expect(summary.withoutCost).toBe(1);
    expect(summary.cost).toBe(10_800);
    expect(summary.averagePrice).toBeCloseTo(21_600);
    // Gain only over the 0.5 BTC with a known cost: 21,500 − 10,800.
    expect(summary.profit).toBeCloseTo(10_700);
    expect(summary.value).toBeCloseTo(0.75 * 43_000);
    expect(summary.rows[1].cost).toBeNull();
    expect(summary.rows[1].profit).toBeNull();
    expect(summary.rows[1].value).toBeCloseTo(0.25 * 43_000);
  });

  it("has no value or gain without a price", () => {
    const summary = summarize(lots, "EUR", null, "2026-12-03");

    expect(summary.value).toBeNull();
    expect(summary.profit).toBeNull();
    expect(summary.rows.every((row) => row.profit === null)).toBe(true);
    expect(summary.averagePrice).toBeCloseTo(30_000);
  });

  it("sorts the purchases oldest first", () => {
    const summary = summarize([...lots].reverse(), "EUR", null, "2026-12-03");

    expect(summary.rows.map((row) => row.btc)).toEqual([0.5, 0.25]);
  });

  it("is empty without purchases", () => {
    const summary = summarize([], "EUR", 40_000, "2026-12-03");

    expect(summary.rows).toEqual([]);
    expect(summary.averagePrice).toBeNull();
    expect(summary.profit).toBeNull();
  });
});

describe("purchaseMarkers", () => {
  const rows = summarize(
    [
      { ...lots[0], acquiredAt: "1970-01-01T01:05:00Z" },
      { ...lots[0], acquiredAt: "1970-01-01T01:59:59Z", sats: 10_000_000, estimated: true },
      { ...lots[1], acquiredAt: "1970-01-01T03:00:00Z" },
      // Before the first loaded bar.
      { ...lots[1], acquiredAt: "1970-01-01T00:10:00Z" },
    ],
    "EUR",
    null,
    "2026-12-03",
  ).rows;

  it("puts one marker on the bar that contains the purchases", () => {
    const candles = [bar(3600), bar(7200), bar(10_800)];

    expect(purchaseMarkers(rows, candles, 3600)).toEqual([
      { time: 3600, btc: 0.6, count: 2, estimated: true },
      { time: 10_800, btc: 0.25, count: 1, estimated: true },
    ]);
  });

  it("follows the bars even with gaps between them", () => {
    const candles = [bar(3600), bar(10_800)];

    expect(purchaseMarkers(rows, candles, 3600).map((marker) => marker.time)).toEqual([3600, 10_800]);
  });

  it("leaves out purchases after the last bar, e.g. during a replay", () => {
    const candles = [bar(3600)];

    expect(purchaseMarkers(rows, candles, 3600)).toEqual([{ time: 3600, btc: 0.6, count: 2, estimated: true }]);
  });

  it("draws nothing without bars", () => {
    expect(purchaseMarkers(rows, [], 3600)).toEqual([]);
  });
});

describe("utcToday", () => {
  it("is the UTC date", () => {
    expect(utcToday(new Date("2026-12-03T23:30:00-02:00"))).toBe("2026-12-04");
  });
});
