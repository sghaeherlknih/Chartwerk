import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Drawing } from "@/features/drawings/types";
import { useDrawings } from "@/features/drawings/use-drawings";
import { errorResponse, jsonResponse, mockFetchWith, type FetchCall } from "../../support/render";

const LINE: Drawing = {
  id: "5d4c3b2a-1f0e-4d9c-8b7a-6f5e4d3c2b1a",
  symbol: "BTCUSDT",
  kind: "trendLine",
  points: [
    { time: 60, price: 100 },
    { time: 120, price: 110 },
  ],
  style: { color: "#f9ad2b", width: 2, lineStyle: "solid" },
  text: "",
  locked: false,
  visible: true,
};

/** Answers GET with `stored` and every write with 204, unless `respond` says otherwise. */
function backend(stored: unknown[], respond?: (call: FetchCall) => Response | Promise<Response> | undefined) {
  return mockFetchWith((call) => respond?.(call) ?? (call.method === "GET" ? jsonResponse(200, { items: stored }) : new Response(null, { status: 204 })));
}

const writes = (calls: FetchCall[]) => calls.filter((c) => c.method !== "GET").map((c) => `${c.method} ${c.url}`);

describe("useDrawings", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("loads the symbol's drawings and drops malformed ones", async () => {
    const calls = backend([LINE, { id: "broken" }]);
    const { result } = renderHook(() => useDrawings("BTCUSDT"));

    expect(result.current.loading).toBe(true);
    await waitFor(() => expect(result.current.loading).toBe(false));

    expect(result.current.drawings).toEqual([LINE]);
    expect(calls[0].url).toBe("/api/v1/drawings?symbol=BTCUSDT");
  });

  it("saves, undoes and redoes, sending each change to the server", async () => {
    const calls = backend([]);
    const { result } = renderHook(() => useDrawings("BTCUSDT"));
    await waitFor(() => expect(result.current.loading).toBe(false));

    act(() => result.current.save(LINE));
    expect(result.current.drawings).toEqual([LINE]);
    expect(result.current.canUndo).toBe(true);

    const moved = { ...LINE, points: [LINE.points[0], { time: 180, price: 120 }] };
    act(() => result.current.save(moved));
    act(() => result.current.undo());
    expect(result.current.drawings).toEqual([LINE]);
    act(() => result.current.undo());
    expect(result.current.drawings).toEqual([]);
    expect(result.current.canUndo).toBe(false);
    act(() => result.current.redo());
    expect(result.current.drawings).toEqual([LINE]);
    expect(result.current.canRedo).toBe(true);

    const path = `/api/v1/drawings/${LINE.id}`;
    await waitFor(() => expect(writes(calls)).toEqual([`PUT ${path}`, `PUT ${path}`, `PUT ${path}`, `DELETE ${path}`, `PUT ${path}`]));
    expect(calls.filter((c) => c.method === "PUT").map((c) => c.body)).toEqual([LINE, moved, LINE, LINE]);
  });

  it("sends writes one after another in the order they were made", async () => {
    let releasePut: () => void = () => {};
    const putDone = new Promise<Response>((resolve) => {
      releasePut = () => resolve(new Response(null, { status: 204 }));
    });
    const calls = backend([], (call) => (call.method === "PUT" ? putDone : undefined));
    const { result } = renderHook(() => useDrawings("BTCUSDT"));
    await waitFor(() => expect(result.current.loading).toBe(false));

    act(() => result.current.save(LINE));
    act(() => result.current.undo());
    await waitFor(() => expect(writes(calls)).toHaveLength(1));
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(writes(calls)).toEqual([`PUT /api/v1/drawings/${LINE.id}`]);

    releasePut();
    await waitFor(() => expect(writes(calls)).toEqual([`PUT /api/v1/drawings/${LINE.id}`, `DELETE /api/v1/drawings/${LINE.id}`]));
  });

  it("reports a failed save and keeps later writes going", async () => {
    vi.spyOn(console, "warn").mockImplementation(() => {});
    const calls = backend([], (call) => (call.method === "PUT" && call.body && (call.body as Drawing).text === "" ? errorResponse(409, "drawings.limit_reached") : undefined));
    const { result } = renderHook(() => useDrawings("BTCUSDT"));
    await waitFor(() => expect(result.current.loading).toBe(false));

    act(() => result.current.save(LINE));
    await waitFor(() => expect(result.current.error).toMatchObject({ code: "drawings.limit_reached" }));

    act(() => result.current.save({ ...LINE, text: "zweiter Versuch" }));
    expect(result.current.error).toBeNull();
    await waitFor(() => expect(writes(calls)).toHaveLength(2));
  });

  it("deletes all drawings of the symbol without an undo step", async () => {
    const calls = backend([LINE]);
    const { result } = renderHook(() => useDrawings("BTCUSDT"));
    await waitFor(() => expect(result.current.drawings).toHaveLength(1));
    act(() => result.current.remove(LINE.id));
    act(() => result.current.undo());

    act(() => result.current.clearAll());

    expect(result.current.drawings).toEqual([]);
    expect(result.current.canUndo).toBe(false);
    expect(result.current.canRedo).toBe(false);
    await waitFor(() => expect(writes(calls).at(-1)).toBe("DELETE /api/v1/drawings?symbol=BTCUSDT"));
  });

  it("starts a fresh history for another symbol", async () => {
    backend([]);
    const { result, rerender } = renderHook(({ symbol }) => useDrawings(symbol), { initialProps: { symbol: "BTCUSDT" } });
    await waitFor(() => expect(result.current.loading).toBe(false));
    act(() => result.current.save(LINE));

    rerender({ symbol: "ETHUSDT" });

    expect(result.current.drawings).toEqual([]);
    expect(result.current.canUndo).toBe(false);
    await waitFor(() => expect(result.current.loading).toBe(false));
  });
});
