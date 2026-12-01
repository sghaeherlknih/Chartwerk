import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { TICKER_GROUP_SIZE, useTickers } from "@/features/watchlists/use-tickers";
import { useWatchlists } from "@/features/watchlists/use-watchlists";
import { FakeEventSource } from "../../support/event-source";
import { errorResponse, jsonResponse, mockFetchWith } from "../../support/render";

const LIST = { id: "5a5a5a5a-5a5a-4a5a-8a5a-5a5a5a5a5a5a", name: "Krypto", symbols: ["BTCUSDT", "ETHUSDT"] };

function ticker(symbol: string, lastPrice: number, changePercent = 1) {
  return { symbol, lastPrice, openPrice: lastPrice, highPrice: lastPrice, lowPrice: lastPrice, volume: 1, quoteVolume: 1, changePercent };
}

describe("useWatchlists", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("loads, creates, renames, changes symbols and deletes lists", async () => {
    const calls = mockFetchWith((call) => {
      if (call.method === "GET") return jsonResponse(200, { items: [LIST] });
      if (call.method === "POST") return jsonResponse(201, { id: "6b6b6b6b-6b6b-4b6b-8b6b-6b6b6b6b6b6b", ...(call.body as object) });
      if (call.method === "PATCH") return jsonResponse(200, { ...LIST, ...(call.body as object) });
      return new Response(null, { status: 204 });
    });
    const { result } = renderHook(() => useWatchlists());
    await waitFor(() => expect(result.current.loaded).toBe(true));
    expect(result.current.lists).toEqual([LIST]);

    await act(() => result.current.create("Neu", ["SOLUSDT"]));
    await act(() => result.current.rename(LIST.id, "Majors"));
    await act(() => result.current.setSymbols(LIST.id, ["ETHUSDT"]));
    expect(result.current.lists[0]).toMatchObject({ name: "Krypto", symbols: ["ETHUSDT"] });
    await act(() => result.current.remove(LIST.id));
    expect(result.current.lists.map((list) => list.name)).toEqual(["Neu"]);

    expect(calls.filter((call) => call.method !== "GET").map((call) => [call.method, call.body])).toEqual([
      ["POST", { name: "Neu", symbols: ["SOLUSDT"] }],
      ["PATCH", { name: "Majors" }],
      ["PATCH", { symbols: ["ETHUSDT"] }],
      ["DELETE", undefined],
    ]);
  });

  it("reverts a refused symbol change and reports the error", async () => {
    mockFetchWith((call) => (call.method === "GET" ? jsonResponse(200, { items: [LIST] }) : errorResponse(400, "request.validation_failed")));
    vi.spyOn(console, "warn").mockImplementation(() => {});
    const { result } = renderHook(() => useWatchlists());
    await waitFor(() => expect(result.current.loaded).toBe(true));

    await act(() => result.current.setSymbols(LIST.id, ["NOPE"]).catch(() => undefined));

    expect(result.current.lists[0].symbols).toEqual(LIST.symbols);
    expect(result.current.error).toMatchObject({ code: "request.validation_failed" });
  });
});

describe("useTickers", () => {
  beforeEach(() => {
    FakeEventSource.instances = [];
    vi.stubGlobal("EventSource", FakeEventSource);
  });

  afterEach(() => vi.unstubAllGlobals());

  it("loads current prices and applies live updates", async () => {
    mockFetchWith(() => jsonResponse(200, { items: [ticker("BTCUSDT", 60000), ticker("ETHUSDT", 2000)] }));
    const { result } = renderHook(() => useTickers(["BTCUSDT", "ETHUSDT"]));

    await waitFor(() => expect(result.current.BTCUSDT?.lastPrice).toBe(60000));
    expect(FakeEventSource.latest().url).toBe("/api/v1/market/tickers/stream?symbols=BTCUSDT%2CETHUSDT");
    act(() => FakeEventSource.latest().emit("ticker", ticker("ETHUSDT", 2100, 5)));

    expect(result.current.ETHUSDT).toMatchObject({ lastPrice: 2100, changePercent: 5 });
    expect(result.current.BTCUSDT.lastPrice).toBe(60000);
  });

  it("splits many symbols into groups the backend accepts", () => {
    const calls = mockFetchWith(() => jsonResponse(200, { items: [] }));
    const symbols = Array.from({ length: TICKER_GROUP_SIZE + 3 }, (_, i) => `S${i}USDT`);

    renderHook(() => useTickers(symbols));

    expect(FakeEventSource.instances).toHaveLength(2);
    expect(calls).toHaveLength(2);
    expect(decodeURIComponent(FakeEventSource.instances[1].url)).toContain(`S${TICKER_GROUP_SIZE}USDT`);
  });

  it("opens nothing for an empty list and closes streams on change", () => {
    mockFetchWith(() => jsonResponse(200, { items: [] }));
    const { rerender } = renderHook(({ symbols }) => useTickers(symbols), { initialProps: { symbols: [] as string[] } });
    expect(FakeEventSource.instances).toHaveLength(0);

    rerender({ symbols: ["BTCUSDT"] });
    const first = FakeEventSource.latest();
    rerender({ symbols: ["ETHUSDT"] });

    expect(first.readyState).toBe(FakeEventSource.CLOSED);
    expect(FakeEventSource.latest().url).toContain("ETHUSDT");
  });
});
