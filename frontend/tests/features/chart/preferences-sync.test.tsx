import { act, render, renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useChartPreferences } from "@/features/chart/preferences";
import { PreferencesSync, SYNC_DELAY_MS } from "@/features/chart/preferences-sync";
import { SymbolLink } from "@/features/chart/symbol-link";
import { errorResponse, jsonResponse, mockFetchWith, type FetchCall } from "../../support/render";

// One router for every render, and it really tidies the address, as Next.js's does.
const router = vi.hoisted(() => ({ replace: (url: string) => window.history.replaceState(null, "", url) }));
vi.mock("next/navigation", () => ({ useRouter: () => router }));

const STORAGE_KEY = "chart-workspace:v1";
const stored = () => JSON.parse(window.localStorage.getItem(STORAGE_KEY) ?? "{}");

function backend(data: unknown, failGet = false): FetchCall[] {
  return mockFetchWith((call) => {
    if (call.method === "GET") return failGet ? errorResponse(503, "service.unavailable") : jsonResponse(200, { data });
    return jsonResponse(200, { data: (call.body as { data: unknown }).data });
  });
}

const puts = (calls: FetchCall[]) => calls.filter((call) => call.method === "PUT");

describe("PreferencesSync", () => {
  beforeEach(() => window.localStorage.clear());
  afterEach(() => {
    window.history.replaceState(null, "", "/");
    vi.useRealTimers();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("takes the settings saved on the server and sanitises them", async () => {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify({ symbol: "BTCUSDT", interval: "15m" }));
    const calls = backend({ symbol: "ETHUSDT", interval: "4h", chartType: "evil" });

    render(<PreferencesSync />);

    await waitFor(() => expect(stored().symbol).toBe("ETHUSDT"));
    expect(stored().interval).toBe("4h");
    expect(stored().chartType).toBe("candles");
    expect(puts(calls)).toHaveLength(0);
  });

  it("uploads the local settings when the server has none", async () => {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify({ symbol: "SOLUSDT" }));
    const calls = backend(null);

    render(<PreferencesSync />);

    await waitFor(() => expect(puts(calls)).toHaveLength(1));
    expect((puts(calls)[0].body as { data: { symbol: string } }).data.symbol).toBe("SOLUSDT");
  });

  it("saves later changes together after a short delay", async () => {
    const calls = backend({ symbol: "BTCUSDT" });
    render(<PreferencesSync />);
    await waitFor(() => expect(stored().symbol).toBe("BTCUSDT"));
    const { result } = renderHook(() => useChartPreferences());
    vi.useFakeTimers();

    act(() => result.current[1]({ interval: "1h" }));
    act(() => result.current[1]({ chartType: "line" }));
    expect(puts(calls)).toHaveLength(0);
    await act(async () => vi.advanceTimersByTime(SYNC_DELAY_MS));

    expect(puts(calls)).toHaveLength(1);
    expect((puts(calls)[0].body as { data: Record<string, unknown> }).data).toMatchObject({ symbol: "BTCUSDT", interval: "1h", chartType: "line" });
  });

  it("never uploads when the server state could not be loaded", async () => {
    vi.spyOn(console, "warn").mockImplementation(() => {});
    const calls = backend(null, true);
    render(<PreferencesSync />);
    const { result } = renderHook(() => useChartPreferences());
    await waitFor(() => expect(calls).toHaveLength(1));
    vi.useFakeTimers();

    act(() => result.current[1]({ interval: "1h" }));
    await act(async () => vi.advanceTimersByTime(SYNC_DELAY_MS * 2));

    expect(puts(calls)).toHaveLength(0);
  });

  it("opens a linked symbol after the server state is in and saves it", async () => {
    window.history.replaceState(null, "", "/?symbol=solusdt");
    const calls = backend({ symbol: "ETHUSDT", interval: "4h", layout: "2h", activePane: 1 });

    // As in the app: the page's effects run before the layout's sync starts loading.
    render(
      <>
        <SymbolLink />
        <PreferencesSync />
      </>,
    );

    await waitFor(() => expect(stored().extraPanes[0].symbol).toBe("SOLUSDT"));
    expect(stored()).toMatchObject({ symbol: "ETHUSDT", interval: "4h", activePane: 1 });
    await waitFor(() => expect(puts(calls)).toHaveLength(1), { timeout: SYNC_DELAY_MS * 2 });
    expect((puts(calls)[0].body as { data: { extraPanes: { symbol: string }[] } }).data.extraPanes[0].symbol).toBe("SOLUSDT");
  });

  it("opens a linked symbol when the server state cannot be loaded", async () => {
    vi.spyOn(console, "warn").mockImplementation(() => {});
    window.history.replaceState(null, "", "/?symbol=solusdt");
    backend(null, true);

    render(
      <>
        <SymbolLink />
        <PreferencesSync />
      </>,
    );

    await waitFor(() => expect(stored().symbol).toBe("SOLUSDT"));
  });
});
