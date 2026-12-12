import { act, renderHook, waitFor } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { AssetClass, Candle } from "@/features/chart/types";
import { createIndicatorConfig, findIndicator } from "@/features/indicators/registry";
import type { RenderedIndicator } from "@/features/indicators/types";
import type { LiquidationBar, LiquidationsResponse } from "@/features/liquidity/types";
import { useLiquidationMarkers } from "@/features/liquidity/use-liquidation-markers";
import { LIQUIDITY_REFRESH_MS } from "@/features/liquidity/use-liquidity";
import de from "../../../locales/de.json";
import { errorResponse, jsonResponse, mockFetchWith } from "../../support/render";

function wrapper({ children }: { children: ReactNode }) {
  return (
    <NextIntlClientProvider locale="de" messages={de} timeZone="Europe/Berlin">
      {children}
    </NextIntlClientProvider>
  );
}

function indicator(type: string, visible = true, inputs: Record<string, number> = {}): RenderedIndicator {
  const definition = findIndicator(type)!;
  const config = createIndicatorConfig(definition, type);
  return { config: { ...config, inputs: { ...config.inputs, ...inputs }, visible }, definition, output: { plots: {} } };
}

const bar = (time: number): Candle => ({ time, open: 100, high: 101, low: 99, close: 100, volume: 1 });

/** Synthetic minute bars (no real data). */
const context = { symbol: "BTCUSDT", interval: "1m", barSeconds: 60, candles: [bar(60), bar(120), bar(180)], assetClass: "crypto" as AssetClass | null };

/** A synthetic liquidation sum worth `value` at a price of 100. */
const liquidated = (time: number, side: LiquidationBar["side"], value: number): LiquidationBar => ({ time, side, count: 1, quantity: value / 100, value, price: 100 });

function recorded(bars: LiquidationBar[], extra: Partial<LiquidationsResponse> = {}): Response {
  return jsonResponse(200, { recorded: true, perpetual: "BTCUSDT", sameQuote: true, symbols: ["BTCUSDT", "ETHUSDT"], bars, ...extra });
}

/** waitFor polls with setInterval, which the refresh test fakes; this waits with real timeouts. */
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

describe("useLiquidationMarkers", () => {
  it("marks the recorded liquidations of the chart's bars and shows their values in the legend", async () => {
    const calls = mockFetchWith(() => recorded([liquidated(60, "long", 50_000), liquidated(120, "short", 20_000), liquidated(180, "long", 5_000)]));
    const indicators = [indicator("sma"), indicator("liqEvents")];

    const { result } = renderHook(() => useLiquidationMarkers(indicators, context), { wrapper });

    await waitFor(() => expect(result.current[1].markers).toHaveLength(2));
    expect(calls.map((call) => call.url)).toEqual(["/api/v1/market/liquidations?symbol=BTCUSDT&interval=1m"]);
    expect(result.current[1].markers?.map((marker) => [marker.time, marker.position, marker.color])).toEqual([
      [60, "atPriceMiddle", "#ef5350"],
      [120, "atPriceMiddle", "#26a69a"],
    ]);
    expect(result.current[1].markers?.[0].text).toBe("50.000");
    expect(result.current[1].output.plots).toEqual({ longs: [50_000, NaN, 5_000], shorts: [NaN, 20_000, NaN] });
    expect(result.current[1].note).toBeUndefined();
    expect(result.current[1].error).toBeUndefined();
    expect(result.current[0]).toBe(indicators[0]);
  });

  it("follows the minimum value and the colours of the settings", async () => {
    mockFetchWith(() => recorded([liquidated(60, "long", 50_000), liquidated(120, "short", 20_000)]));
    const configured = indicator("liqEvents", true, { minValue: 30_000 });
    configured.config.plots.longs = { color: "#ffffff", width: 1 };

    const { result } = renderHook(() => useLiquidationMarkers([configured], context), { wrapper });

    await waitFor(() => expect(result.current[0].markers).toHaveLength(1));
    expect(result.current[0].markers?.[0]).toMatchObject({ time: 60, color: "#ffffff" });
  });

  it("marks a pair in another currency at the bar's low or high and says where the data comes from", async () => {
    mockFetchWith(() => recorded([liquidated(60, "long", 50_000), liquidated(60, "short", 40_000)], { sameQuote: false }));

    const { result } = renderHook(() => useLiquidationMarkers([indicator("liqEvents")], { ...context, symbol: "BTCEUR" }), { wrapper });

    await waitFor(() => expect(result.current[0].markers).toHaveLength(2));
    expect(result.current[0].markers?.map((marker) => marker.position)).toEqual(["belowBar", "aboveBar"]);
    expect(result.current[0].note).toBe("Aus dem Perpetual BTCUSDT, am Tief (Longs) oder Hoch (Shorts) der Kerze.");
  });

  it("says when nothing has been recorded yet", async () => {
    mockFetchWith(() => recorded([]));

    const { result } = renderHook(() => useLiquidationMarkers([indicator("liqEvents")], context), { wrapper });

    await waitFor(() => expect(result.current[0].note).toBe("Noch keine Liquidationen aufgezeichnet."));
    expect(result.current[0].markers).toBeUndefined();
  });

  it("names the recorded contracts when the pair's is not among them", async () => {
    mockFetchWith(() => jsonResponse(200, { recorded: false, perpetual: "", sameQuote: false, symbols: ["BTCUSDT", "ETHUSDT"], bars: [] }));

    const { result } = renderHook(() => useLiquidationMarkers([indicator("liqEvents")], { ...context, symbol: "SOLUSDT" }), { wrapper });

    await waitFor(() => expect(result.current[0].error).toBe("Für SOLUSDT werden keine Liquidationen aufgezeichnet (aufgezeichnet: BTCUSDT, ETHUSDT)."));
  });

  it("says when no liquidations are recorded at all, or the data cannot be read", async () => {
    mockFetchWith(() => jsonResponse(200, { recorded: false, perpetual: "", sameQuote: false, symbols: [], bars: [] }));
    const off = renderHook(() => useLiquidationMarkers([indicator("liqEvents")], context), { wrapper });
    await waitFor(() => expect(off.result.current[0].error).toBe("Es werden keine Liquidationen aufgezeichnet."));
    off.unmount();

    mockFetchWith(() => errorResponse(503, "market.unavailable"));
    const down = renderHook(() => useLiquidationMarkers([indicator("liqEvents")], context), { wrapper });
    await waitFor(() => expect(down.result.current[0].error).toBe("Die Daten sind gerade nicht erreichbar."));
  });

  it("leaves stocks and hidden markers out without asking the backend", () => {
    const calls = mockFetchWith(() => recorded([]));
    const hidden = [indicator("liqEvents", false)];

    const stock = renderHook(() => useLiquidationMarkers([indicator("liqEvents")], { ...context, symbol: "AAPL", assetClass: "stock" }), { wrapper });
    const off = renderHook(() => useLiquidationMarkers(hidden, context), { wrapper });

    expect(stock.result.current[0].error).toBe("Nur für Krypto-Paare.");
    expect(off.result.current).toBe(hidden);
    expect(calls).toEqual([]);
  });

  it("reads only the bars from the newest one on every minute", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    let reads = 0;
    const calls = mockFetchWith(() => {
      reads += 1;
      return reads === 1 ? recorded([liquidated(60, "long", 50_000), liquidated(120, "long", 20_000)]) : recorded([liquidated(120, "long", 30_000), liquidated(180, "short", 40_000)]);
    });

    const { result } = renderHook(() => useLiquidationMarkers([indicator("liqEvents")], context), { wrapper });
    await eventually(() => expect(result.current[0].markers).toHaveLength(2));

    act(() => {
      vi.advanceTimersByTime(LIQUIDITY_REFRESH_MS);
    });

    await eventually(() => expect(result.current[0].markers).toHaveLength(3));
    expect(calls[1].url).toBe("/api/v1/market/liquidations?symbol=BTCUSDT&interval=1m&from=120");
    expect(result.current[0].output.plots.longs).toEqual([50_000, 30_000, NaN]);
  });
});
