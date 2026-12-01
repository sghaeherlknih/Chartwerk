import { describe, expect, it } from "vitest";
import { DEFAULT_SCREENER_FILTERS, normalizeSearch, parseScreenerFilters, screenerPath } from "@/features/screener/use-screener";

function query(path: string): Record<string, string> {
  return Object.fromEntries(new URL(path, "http://localhost").searchParams);
}

describe("screener filters", () => {
  it("builds the request from the filters", () => {
    expect(query(screenerPath(DEFAULT_SCREENER_FILTERS, 0))).toEqual({ sort: "quoteVolume", order: "desc", limit: "50", quote: "USDT", minVolume: "1000000" });
    expect(query(screenerPath({ ...DEFAULT_SCREENER_FILTERS, quote: "", minVolume: 0, search: "ETH", change: "down5", sort: "symbol", descending: false }, 2))).toEqual({
      sort: "symbol",
      order: "asc",
      limit: "50",
      offset: "100",
      query: "ETH",
      maxChange: "-5",
    });
    expect(query(screenerPath({ ...DEFAULT_SCREENER_FILTERS, change: "gainers" }, 0))).toMatchObject({ minChange: "0.01" });
  });

  it("keeps valid stored filters and replaces invalid ones", () => {
    expect(parseScreenerFilters(null)).toEqual(DEFAULT_SCREENER_FILTERS);
    expect(parseScreenerFilters("{broken")).toEqual(DEFAULT_SCREENER_FILTERS);
    expect(parseScreenerFilters(JSON.stringify({ quote: "", search: "sol-usdt", minVolume: 0, change: "up10", sort: "trades", descending: false }))).toEqual({
      quote: "",
      search: "SOLUSDT",
      minVolume: 0,
      change: "up10",
      sort: "trades",
      descending: false,
    });
    expect(parseScreenerFilters(JSON.stringify({ quote: "us dt", minVolume: 5, change: "moon", sort: "price", descending: "yes" }))).toEqual(DEFAULT_SCREENER_FILTERS);
  });

  it("reduces search text to what the backend accepts", () => {
    expect(normalizeSearch(" btc/usdt <b> ")).toBe("BTCUSDTB");
    expect(normalizeSearch("x".repeat(30))).toHaveLength(20);
  });
});
