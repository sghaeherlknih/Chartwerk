import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { DEFAULT_PREFERENCES, parsePreferences, useChartPreferences } from "@/features/chart/preferences";

describe("parsePreferences", () => {
  it("uses defaults for missing or unreadable settings", () => {
    expect(parsePreferences(null)).toEqual(DEFAULT_PREFERENCES);
    expect(parsePreferences("{broken")).toEqual(DEFAULT_PREFERENCES);
  });

  it("keeps valid values and replaces invalid ones individually", () => {
    const parsed = parsePreferences(
      JSON.stringify({ symbol: "ETHUSDT", interval: "4h", chartType: "evil", scaleMode: "log", autoScale: "yes" }),
    );

    expect(parsed).toEqual({ ...DEFAULT_PREFERENCES, symbol: "ETHUSDT", interval: "4h", scaleMode: "log" });
    expect(parsed.indicators).toEqual([]);
  });

  it("keeps valid indicators, drops broken ones and duplicates", () => {
    const parsed = parsePreferences(
      JSON.stringify({
        indicators: [
          { id: "a", type: "rsi", inputs: { length: 21 } },
          { id: "a", type: "sma" },
          { id: "b", type: "unknown" },
          "garbage",
        ],
      }),
    );

    expect(parsed.indicators.map((i) => [i.id, i.type, i.inputs.length])).toEqual([["a", "rsi", 21]]);
  });

  it("rejects symbols that are not plain exchange symbols", () => {
    expect(parsePreferences(JSON.stringify({ symbol: "<img src=x>" })).symbol).toBe(DEFAULT_PREFERENCES.symbol);
    expect(parsePreferences(JSON.stringify({ symbol: "btcusdt" })).symbol).toBe(DEFAULT_PREFERENCES.symbol);
  });
});

describe("useChartPreferences", () => {
  afterEach(() => {
    window.localStorage.clear();
  });

  it("stores changes and keeps unchanged settings", () => {
    const { result } = renderHook(() => useChartPreferences());

    act(() => result.current[1]({ symbol: "SOLUSDT" }));
    act(() => result.current[1]({ interval: "1s" }));

    expect(result.current[0]).toEqual({ ...DEFAULT_PREFERENCES, symbol: "SOLUSDT", interval: "1s" });
    expect(JSON.parse(window.localStorage.getItem("chart-workspace:v1") ?? "{}")).toMatchObject({ symbol: "SOLUSDT", interval: "1s" });
  });

  it("applies function patches to the latest stored settings", () => {
    const { result } = renderHook(() => useChartPreferences());
    const update = result.current[1];

    act(() => {
      update((current) => ({ interval: current.interval === "15m" ? "1h" : "1d" }));
      update((current) => ({ interval: current.interval === "1h" ? "4h" : "1d" }));
    });

    expect(result.current[0].interval).toBe("4h");
  });

  it("returns the same object while nothing changes", () => {
    const { result, rerender } = renderHook(() => useChartPreferences());
    const first = result.current[0];

    rerender();

    expect(result.current[0]).toBe(first);
  });
});
