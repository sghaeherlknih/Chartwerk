import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Candle, CandleResponse } from "@/features/chart/types";
import { CANDLE_PAGE_SIZE, useMarketData } from "@/features/chart/use-market-data";
import { ApiError } from "@/lib/api";
import { FakeEventSource } from "../../support/event-source";
import { errorResponse, jsonResponse, mockFetch } from "../../support/render";

const SYMBOL = { symbol: "BTCUSDT", base: "BTC", quote: "USDT", pricePrecision: 2 };

function bar(time: number, close = 100): Candle {
  return { time, open: 100, high: 101, low: 99, close, volume: 1 };
}

function page(candles: Candle[]): CandleResponse {
  return { symbol: SYMBOL, interval: "1m", candles };
}

describe("useMarketData", () => {
  beforeEach(() => {
    FakeEventSource.instances = [];
    vi.stubGlobal("EventSource", FakeEventSource);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("loads the latest page and opens the live stream for the symbol", async () => {
    const calls = mockFetch(jsonResponse(200, page([bar(60), bar(120)])));

    const { result } = renderHook(() => useMarketData("BTCUSDT", "1m"));

    expect(result.current.loading).toBe(true);
    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.candles.map((c) => c.time)).toEqual([60, 120]);
    expect(result.current.symbolInfo).toEqual(SYMBOL);
    expect(calls[0].url).toBe(`/api/v1/market/candles?symbol=BTCUSDT&interval=1m&limit=${CANDLE_PAGE_SIZE}`);
    expect(FakeEventSource.latest().url).toBe("/api/v1/market/stream?symbol=BTCUSDT&interval=1m");
  });

  it("applies live candle updates and tracks the connection and ticker", async () => {
    mockFetch(jsonResponse(200, page([bar(60), bar(120)])));
    const { result } = renderHook(() => useMarketData("BTCUSDT", "1m"));
    await waitFor(() => expect(result.current.loading).toBe(false));
    const source = FakeEventSource.latest();

    act(() => {
      source.emit("status", { state: "live" });
      source.emit("candle", { symbol: "BTCUSDT", interval: "1m", candle: bar(120, 105), closed: false });
      source.emit("candle", { symbol: "BTCUSDT", interval: "1m", candle: bar(180, 106), closed: false });
      source.emit("ticker", { symbol: "BTCUSDT", lastPrice: 106, changePercent: 2.5 });
    });

    expect(result.current.connection).toBe("live");
    expect(result.current.candles.map((c) => [c.time, c.close])).toEqual([
      [60, 100],
      [120, 105],
      [180, 106],
    ]);
    expect(result.current.ticker?.lastPrice).toBe(106);
  });

  it("keeps updates that arrive before the first page and applies them afterwards", async () => {
    let releasePage: (response: Response) => void = () => {};
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>((resolve) => (releasePage = resolve))));
    const { result } = renderHook(() => useMarketData("BTCUSDT", "1m"));

    act(() => FakeEventSource.latest().emit("candle", { candle: bar(180, 110) }));
    await act(async () => releasePage(jsonResponse(200, page([bar(120)]))));

    await waitFor(() => expect(result.current.candles.map((c) => c.time)).toEqual([120, 180]));
  });

  it("reports a failed first load", async () => {
    mockFetch(errorResponse(404, "market.unknown_symbol"));

    const { result } = renderHook(() => useMarketData("NOPEUSDT", "1m"));

    await waitFor(() => expect(result.current.error).toBeInstanceOf(ApiError));
    expect((result.current.error as ApiError).code).toBe("market.unknown_symbol");
    expect(result.current.loading).toBe(false);
  });

  it("marks the stream offline when it closes for good", async () => {
    mockFetch(jsonResponse(200, page([bar(60)])));
    const { result } = renderHook(() => useMarketData("BTCUSDT", "1m"));
    await waitFor(() => expect(result.current.loading).toBe(false));

    act(() => FakeEventSource.latest().fail(false));
    expect(result.current.connection).toBe("reconnecting");
    act(() => FakeEventSource.latest().fail(true));
    expect(result.current.connection).toBe("offline");
  });

  it("reloads the latest page after the stream reconnects", async () => {
    const calls = mockFetch(jsonResponse(200, page([bar(60)])), jsonResponse(200, page([bar(60), bar(120), bar(180)])));
    const { result } = renderHook(() => useMarketData("BTCUSDT", "1m"));
    await waitFor(() => expect(result.current.loading).toBe(false));
    const source = FakeEventSource.latest();

    act(() => source.open());
    expect(calls).toHaveLength(1);
    act(() => source.open());

    await waitFor(() => expect(result.current.candles.map((c) => c.time)).toEqual([60, 120, 180]));
    expect(calls).toHaveLength(2);
  });

  it("reloads the latest page when the backend's exchange connection comes back", async () => {
    const calls = mockFetch(jsonResponse(200, page([bar(60)])), jsonResponse(200, page([bar(60), bar(120)])));
    const { result } = renderHook(() => useMarketData("BTCUSDT", "1m"));
    await waitFor(() => expect(result.current.loading).toBe(false));
    const source = FakeEventSource.latest();

    act(() => source.emit("status", { state: "live" }));
    expect(calls).toHaveLength(1);
    act(() => source.emit("status", { state: "reconnecting" }));
    expect(result.current.connection).toBe("reconnecting");
    act(() => source.emit("status", { state: "live" }));

    await waitFor(() => expect(result.current.candles.map((c) => c.time)).toEqual([60, 120]));
    expect(calls).toHaveLength(2);
  });

  it("trusts the backend's hasMore for short pages of custom timeframes", async () => {
    mockFetch(jsonResponse(200, { ...page([bar(600), bar(1200)]), interval: "10m", hasMore: true }));
    const { result } = renderHook(() => useMarketData("BTCUSDT", "10m"));

    await waitFor(() => expect(result.current.loading).toBe(false));

    expect(result.current.hasMoreHistory).toBe(true);
  });

  it("pages older history ending just before the oldest bar", async () => {
    const full = Array.from({ length: CANDLE_PAGE_SIZE }, (_, i) => bar(100_000 + i * 60));
    const older = [bar(1_000), bar(1_060)];
    const calls = mockFetch(jsonResponse(200, page(full)), jsonResponse(200, page(older)));
    const { result } = renderHook(() => useMarketData("BTCUSDT", "1m"));
    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.hasMoreHistory).toBe(true);

    act(() => result.current.loadOlder());

    await waitFor(() => expect(result.current.candles[0].time).toBe(1_000));
    expect(calls[1].url).toContain(`endTime=${100_000 * 1000 - 1}`);
    expect(result.current.hasMoreHistory).toBe(false);
    expect(result.current.candles).toHaveLength(CANDLE_PAGE_SIZE + 2);
  });

  it("closes the stream when the symbol changes", async () => {
    mockFetch(jsonResponse(200, page([bar(60)])), jsonResponse(200, { ...page([bar(60)]), symbol: { ...SYMBOL, symbol: "ETHUSDT" } }));
    const { result, rerender } = renderHook(({ symbol }) => useMarketData(symbol, "1m"), { initialProps: { symbol: "BTCUSDT" } });
    await waitFor(() => expect(result.current.loading).toBe(false));
    const first = FakeEventSource.latest();

    rerender({ symbol: "ETHUSDT" });

    expect(first.readyState).toBe(FakeEventSource.CLOSED);
    expect(FakeEventSource.latest().url).toContain("symbol=ETHUSDT");
  });
});

describe("useMarketData for stocks", () => {
  const STOCK = { symbol: "AAPL", base: "AAPL", quote: "USD", pricePrecision: 2, assetClass: "stock" as const, name: "Apple" };
  const stockPage = (candles: Candle[], hasMore = false): CandleResponse => ({ symbol: STOCK, interval: "1m", candles, hasMore });

  beforeEach(() => {
    FakeEventSource.instances = [];
    vi.stubGlobal("EventSource", FakeEventSource);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("keeps every bar, draws live updates at most every 200 ms and pages older history", async () => {
    const calls = mockFetch(
      jsonResponse(200, stockPage(Array.from({ length: 500 }, (_, i) => bar((i + 10) * 60)), true)),
      jsonResponse(200, stockPage([bar(8 * 60), bar(9 * 60)])),
    );
    const { result } = renderHook(() => useMarketData("AAPL", "1m"));
    await waitFor(() => expect(result.current.loading).toBe(false));
    const source = FakeEventSource.latest();

    act(() => {
      source.emit("candle", { symbol: "AAPL", interval: "1m", candle: bar(510 * 60, 101), closed: false });
      source.emit("candle", { symbol: "AAPL", interval: "1m", candle: bar(511 * 60, 102), closed: false });
    });
    expect(result.current.candles.at(-1)?.time).toBe(509 * 60);

    await waitFor(() => expect(result.current.candles.at(-1)).toEqual(bar(511 * 60, 102)));
    expect(result.current.candles).toHaveLength(502);
    expect(result.current.hasMoreHistory).toBe(true);

    act(() => result.current.loadOlder());
    await waitFor(() => expect(result.current.candles[0].time).toBe(8 * 60));
    expect(result.current.hasMoreHistory).toBe(false);
    expect(calls[1].url).toContain(`endTime=${10 * 60 * 1000 - 1}`);
  });

  it("reports the closed market with its next opening and reloads when it opens", async () => {
    const calls = mockFetch(jsonResponse(200, stockPage([bar(60)])), jsonResponse(200, stockPage([bar(60), bar(120)])));
    const { result } = renderHook(() => useMarketData("AAPL", "1m"));
    await waitFor(() => expect(result.current.loading).toBe(false));
    const source = FakeEventSource.latest();

    act(() => source.emit("status", { state: "closed", nextOpen: 1796049000 }));
    expect(result.current.connection).toBe("closed");
    expect(result.current.nextOpen).toBe(1796049000);

    act(() => source.emit("status", { state: "live" }));
    expect(result.current.connection).toBe("live");
    expect(result.current.nextOpen).toBeNull();
    await waitFor(() => expect(result.current.candles.map((c) => c.time)).toEqual([60, 120]));
    expect(calls).toHaveLength(2);
  });

  it("reports a stock beyond the live limit and reloads when its updates resume", async () => {
    const calls = mockFetch(jsonResponse(200, stockPage([bar(60)])), jsonResponse(200, stockPage([bar(60), bar(120)])));
    const { result } = renderHook(() => useMarketData("CRCL", "1m"));
    await waitFor(() => expect(result.current.loading).toBe(false));
    const source = FakeEventSource.latest();

    act(() => source.emit("status", { state: "limited" }));
    expect(result.current.connection).toBe("limited");
    expect(calls).toHaveLength(1);

    act(() => source.emit("status", { state: "reconnecting" }));
    act(() => source.emit("status", { state: "limited" }));
    await waitFor(() => expect(result.current.candles.map((c) => c.time)).toEqual([60, 120]));
    expect(result.current.connection).toBe("limited");
  });
});
