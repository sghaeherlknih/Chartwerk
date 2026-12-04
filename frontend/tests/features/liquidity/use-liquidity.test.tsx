import { act, renderHook, waitFor } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Candle } from "@/features/chart/types";
import { createIndicatorConfig, findIndicator } from "@/features/indicators/registry";
import type { RenderedIndicator } from "@/features/indicators/types";
import { LIQUIDITY_REFRESH_MS, useLiquidityHeatmaps } from "@/features/liquidity/use-liquidity";
import type { OrderBookColumn } from "@/features/liquidity/types";
import de from "../../../locales/de.json";
import { errorResponse, jsonResponse, mockFetchWith, type FetchCall } from "../../support/render";

function wrapper({ children }: { children: ReactNode }) {
  return (
    <NextIntlClientProvider locale="de" messages={de} timeZone="Europe/Berlin">
      {children}
    </NextIntlClientProvider>
  );
}

function indicator(type: string, visible = true): RenderedIndicator {
  const definition = findIndicator(type)!;
  return { config: { ...createIndicatorConfig(definition, type), visible }, definition, output: { plots: {} } };
}

const bar = (time: number, close = 100): Candle => ({ time, open: close, high: close + 0.2, low: close - 0.2, close, volume: 1 });

const context = { symbol: "BTCUSDT", interval: "1m", barSeconds: 60, candles: [bar(1_800_000_000)], stock: false };

const symbolInfo = { symbol: "BTCUSDT", base: "BTC", quote: "USDT", pricePrecision: 2, assetClass: "crypto" };

/** Synthetic open interest every 15 minutes, growing by 10 contracts each time (no real data). */
const openInterest = Array.from({ length: 4 }, (_, i) => ({ time: 1_799_997_300 + i * 900, openInterest: 1000 + i * 10, value: (1000 + i * 10) * 100 }));

const book = (time: number): OrderBookColumn => ({ time, step: 0.05, bidsFrom: 1990, bids: [1, 2], asksFrom: 2000, asks: [3] });

function answer(call: FetchCall, books: (call: FetchCall) => Response = () => jsonResponse(200, { recorded: true, symbols: ["BTCUSDT"], columns: [book(60)] })): Response {
  const url = new URL(call.url, "http://chartwerk.test");
  switch (url.pathname) {
    case "/api/v1/market/open-interest":
      return jsonResponse(200, { symbol: url.searchParams.get("symbol"), period: url.searchParams.get("period"), perpetual: url.searchParams.get("symbol"), points: openInterest });
    case "/api/v1/market/candles":
      return jsonResponse(200, { symbol: symbolInfo, interval: "15m", candles: openInterest.map((point) => bar(point.time)), hasMore: true });
    case "/api/v1/market/orderbook":
      return books(call);
    default:
      throw new Error(`Unexpected request to ${call.url}`);
  }
}

/**
 * waitFor polls with setInterval, which the refresh test fakes; this waits with real timeouts.
 */
async function eventually(check: () => void): Promise<void> {
  for (let attempt = 0; ; attempt++) {
    try {
      check();
      return;
    } catch (error) {
      if (attempt >= 40) throw error;
    }
    await act(() => new Promise<void>((resolve) => setTimeout(resolve, 25)));
  }
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("useLiquidityHeatmaps", () => {
  it("estimates the liquidation levels from a week of open interest and bars", async () => {
    const calls = mockFetchWith((call) => answer(call));
    const indicators = [indicator("sma"), indicator("liqHeatmap")];

    const { result } = renderHook(() => useLiquidityHeatmaps(indicators, context), { wrapper });

    await waitFor(() => expect(result.current[1].heatmap).toBeDefined());
    expect(calls.map((call) => call.url).sort()).toEqual([
      "/api/v1/market/candles?symbol=BTCUSDT&interval=15m&limit=673",
      "/api/v1/market/open-interest?symbol=BTCUSDT&period=15m&limit=672",
    ]);
    expect(result.current[1].heatmap).toMatchObject({ period: 900, extendLast: true });
    expect(result.current[1].heatmap?.columns).toHaveLength(3);
    expect(result.current[1].error).toBeUndefined();
    expect(result.current[1].note).toBeUndefined();
    expect(result.current[0]).toBe(indicators[0]);
  });

  it("estimates a pair without a perpetual of its own from the base asset's contract and says so", async () => {
    // The BTCUSDT contracts stand for BTCEUR: the same readings, without a value in EUR.
    const readings = openInterest.map((point) => ({ ...point, value: 0 }));
    mockFetchWith((call) =>
      call.url.includes("/open-interest") ? jsonResponse(200, { symbol: "BTCEUR", period: "15m", perpetual: "BTCUSDT", points: readings }) : answer(call),
    );

    const { result } = renderHook(() => useLiquidityHeatmaps([indicator("liqHeatmap")], { ...context, symbol: "BTCEUR" }), { wrapper });

    await waitFor(() => expect(result.current[0].heatmap).toBeDefined());
    expect(result.current[0].heatmap?.columns).toHaveLength(3);
    expect(result.current[0].note).toBe("Geschätzt aus dem Perpetual BTCUSDT.");
    expect(result.current[0].error).toBeUndefined();
  });

  it("says when a pair has no perpetual futures", async () => {
    mockFetchWith((call) =>
      call.url.includes("/open-interest") ? jsonResponse(200, { symbol: "BTCEUR", period: "15m", perpetual: "", points: [] }) : answer(call),
    );

    const { result } = renderHook(() => useLiquidityHeatmaps([indicator("liqHeatmap")], { ...context, symbol: "BTCEUR" }), { wrapper });

    await waitFor(() => expect(result.current[0].error).toBe("Für dieses Paar gibt es keine Futures-Daten."));
    expect(result.current[0].heatmap).toBeUndefined();
  });

  it("leaves stocks out without asking the backend", () => {
    const calls = mockFetchWith((call) => answer(call));

    const { result } = renderHook(() => useLiquidityHeatmaps([indicator("liqHeatmap"), indicator("bookHeatmap")], { ...context, symbol: "AAPL", stock: true }), { wrapper });

    expect(result.current.map((entry) => entry.error)).toEqual(["Nur für Krypto-Paare.", "Nur für Krypto-Paare."]);
    expect(calls).toEqual([]);
  });

  it("waits until it is known whether the pair is a stock", () => {
    const calls = mockFetchWith((call) => answer(call));

    const { result } = renderHook(() => useLiquidityHeatmaps([indicator("liqHeatmap"), indicator("bookHeatmap")], { ...context, symbol: "AAPL", stock: null }), { wrapper });

    expect(result.current.map((entry) => [entry.error, entry.heatmap])).toEqual([
      [undefined, undefined],
      [undefined, undefined],
    ]);
    expect(calls).toEqual([]);
  });

  it("reads nothing for hidden heatmaps", () => {
    const calls = mockFetchWith((call) => answer(call));
    const indicators = [indicator("liqHeatmap", false), indicator("bookHeatmap", false)];

    const { result } = renderHook(() => useLiquidityHeatmaps(indicators, context), { wrapper });

    expect(result.current).toBe(indicators);
    expect(calls).toEqual([]);
  });

  it("names the pairs whose order books are recorded", async () => {
    mockFetchWith((call) => answer(call, () => jsonResponse(200, { recorded: false, symbols: ["BTCUSDT", "ETHUSDT"], columns: [] })));

    const { result } = renderHook(() => useLiquidityHeatmaps([indicator("bookHeatmap")], { ...context, symbol: "SOLUSDT" }), { wrapper });

    await waitFor(() => expect(result.current[0].error).toBe("Das Orderbuch von SOLUSDT wird nicht aufgezeichnet (aufgezeichnet: BTCUSDT, ETHUSDT)."));
  });

  it("says when the data cannot be read", async () => {
    mockFetchWith((call) => answer(call, () => errorResponse(503, "market.unavailable")));

    const { result } = renderHook(() => useLiquidityHeatmaps([indicator("bookHeatmap")], context), { wrapper });

    await waitFor(() => expect(result.current[0].error).toBe("Die Daten sind gerade nicht erreichbar."));
  });

  it("shows the recorded order book and reads only the newest columns every minute", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    let reads = 0;
    const calls = mockFetchWith((call) =>
      answer(call, () => {
        reads += 1;
        const columns = reads === 1 ? [book(60), book(120)] : [{ ...book(120), bidsFrom: 1980 }, book(180)];
        return jsonResponse(200, { recorded: true, symbols: ["BTCUSDT"], columns });
      }),
    );

    const { result } = renderHook(() => useLiquidityHeatmaps([indicator("bookHeatmap")], { ...context, barSeconds: 1 }), { wrapper });
    await eventually(() => expect(result.current[0].heatmap?.columns).toHaveLength(2));
    expect(result.current[0].heatmap).toMatchObject({ period: 60, extendLast: false });
    expect(calls[0].url).toBe("/api/v1/market/orderbook?symbol=BTCUSDT&interval=1m");

    act(() => {
      vi.advanceTimersByTime(LIQUIDITY_REFRESH_MS);
    });

    await eventually(() => expect(result.current[0].heatmap?.columns).toHaveLength(3));
    expect(calls[1].url).toBe("/api/v1/market/orderbook?symbol=BTCUSDT&interval=1m&from=120");
    expect(result.current[0].heatmap?.columns[1].lowerFrom).toBe(1980);
    expect(result.current[0].error).toBeUndefined();
  });
});
