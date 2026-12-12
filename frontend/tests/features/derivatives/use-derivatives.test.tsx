import { act, renderHook } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { AssetClass, Candle } from "@/features/chart/types";
import { useDerivatives } from "@/features/derivatives/use-derivatives";
import { createIndicatorConfig, findIndicator } from "@/features/indicators/registry";
import type { RenderedIndicator } from "@/features/indicators/types";
import { LIQUIDITY_REFRESH_MS } from "@/features/liquidity/use-liquidity";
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
  const config = createIndicatorConfig(definition, type);
  return { config: { ...config, visible }, definition, output: definition.compute([], config.inputs) };
}

const HOUR = 3600;
/** A full eight hours (UTC); synthetic data only. */
const T0 = 1_800_014_400;
const bar = (time: number): Candle => ({ time, open: 100, high: 101, low: 99, close: 100, volume: 2, buyVolume: 1 });
const candles = Array.from({ length: 4 }, (_, i) => bar(T0 + i * HOUR));
const context = { symbol: "BTCUSDT", interval: "1h", barSeconds: HOUR, candles, assetClass: "crypto" as AssetClass | null, base: "BTC", quote: "USDT" };

/** The indicator with some of its inputs changed, as the settings dialog would save it. */
function withInputs(rendered: RenderedIndicator, inputs: Record<string, string | number>): RenderedIndicator {
  return { ...rendered, config: { ...rendered.config, inputs: { ...rendered.config.inputs, ...inputs } } };
}

/** Answers like the backend for the listed perpetual (perpetual: "" means there is none). */
function answer(call: FetchCall, perpetual = "BTCUSDT"): Response {
  const url = new URL(call.url, "http://chartwerk.test");
  const symbol = url.searchParams.get("symbol");
  switch (url.pathname) {
    case "/api/v1/market/funding":
      return jsonResponse(200, {
        symbol,
        perpetual,
        points: perpetual ? [{ time: T0, rate: 0.0001 }] : [],
        estimate: perpetual ? { time: T0 + 8 * HOUR, rate: -0.0002 } : null,
      });
    case "/api/v1/market/premium":
      return jsonResponse(200, {
        symbol,
        interval: url.searchParams.get("interval"),
        perpetual,
        bars: perpetual ? candles.map((candle, i) => ({ time: candle.time, open: 0, high: 0, low: 0, close: 0.001 * (i + 1) })) : [],
      });
    case "/api/v1/market/basis":
      return jsonResponse(200, {
        symbol,
        interval: url.searchParams.get("interval"),
        pair: perpetual,
        periodSeconds: 3600,
        points: perpetual ? candles.map((candle, i) => ({ time: candle.time, rate: 0.001, annualized: 0.01 * (i + 1) })) : [],
      });
    case "/api/v1/market/coinbase-premium":
      return jsonResponse(200, {
        symbol,
        interval: url.searchParams.get("interval"),
        product: perpetual ? "BTC-USD" : "",
        binance: perpetual ? "BTCUSDT" : "",
        points: perpetual ? candles.map((candle, i) => ({ time: candle.time, coinbase: [99.9, 100.2, 100.3, 100.4][i], binance: 100 })) : [],
      });
    case "/api/v1/market/derivatives":
      // Synthetic: Binance 100 and Bybit 30 BTC on every bar, one more venue on the last.
      return jsonResponse(200, {
        recorded: perpetual !== "",
        asset: "BTC",
        assets: ["ETH"],
        bars: perpetual
          ? candles.map((candle, i) => ({
              time: candle.time,
              openInterest: i === candles.length - 1 ? 145 : 130,
              venues: i === candles.length - 1 ? { binance: 100, bybit: 30, okx: 15 } : { binance: 100, bybit: 30 },
              funding: i === 0 ? null : -0.00005 * i,
            }))
          : [],
      });
    case "/api/v1/market/open-interest":
      return jsonResponse(200, {
        symbol,
        period: url.searchParams.get("period"),
        perpetual,
        recorded: true,
        points: perpetual ? candles.map((candle, i) => ({ time: candle.time, openInterest: 1000 + i, value: 0 })) : [],
      });
    default:
      throw new Error(`Unexpected request to ${call.url}`);
  }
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

describe("useDerivatives", () => {
  it("reads nothing while no derivatives indicator is visible", async () => {
    const calls = mockFetchWith((call) => answer(call));
    const indicators = [indicator("sma"), indicator("funding", false)];

    const { result } = renderHook(() => useDerivatives(indicators, context), { wrapper });
    await act(() => new Promise<void>((resolve) => setTimeout(resolve, 50)));

    expect(calls).toHaveLength(0);
    expect(result.current).toBe(indicators);
  });

  it("puts funding, premium and open interest on the bars, each from the first bar on", async () => {
    const calls = mockFetchWith((call) => answer(call));
    const indicators = [indicator("funding"), indicator("premium"), indicator("openInterest")];

    const { result } = renderHook(() => useDerivatives(indicators, context), { wrapper });

    await eventually(() => expect(result.current.every((rendered) => rendered.output.revision === "1")).toBe(true));
    const [funding, premium, interest] = result.current;
    // The bars lie after the settlement, so they show the estimate: -0.02 % per eight hours.
    expect(funding.output.plots.value.map((value) => Number(value.toFixed(6)))).toEqual([-0.02, -0.02, -0.02, -0.02]);
    expect(funding.output.colors?.value).toEqual(["#ef5350", "#ef5350", "#ef5350", "#ef5350"]);
    expect(premium.output.plots.value.map((value) => Number(value.toFixed(6)))).toEqual([0.1, 0.2, 0.3, 0.4]);
    expect(interest.output.plots.value).toEqual([1000, 1001, 1002, 1003]);
    expect(interest.note).toBe("In BTC.");
    const queries = calls.map((call) => new URL(call.url, "http://chartwerk.test"));
    expect(queries.find((url) => url.pathname.endsWith("/funding"))?.searchParams.get("from")).toBe(String(T0));
    expect(queries.find((url) => url.pathname.endsWith("/premium"))?.searchParams.get("interval")).toBe("1h");
    expect(queries.find((url) => url.pathname.endsWith("/open-interest"))?.searchParams.get("period")).toBe("1h");
  });

  it("shows the open interest of all venues and of each one, and their weighted funding", async () => {
    const calls = mockFetchWith((call) => answer(call));
    const indicators = [indicator("openInterestAll"), indicator("fundingAll")];

    const { result } = renderHook(() => useDerivatives(indicators, context), { wrapper });

    await eventually(() => expect(result.current.every((rendered) => rendered.output.revision === "1")).toBe(true));
    const [interest, funding] = result.current;
    expect(interest.output.plots.total).toEqual([130, 130, 130, 145]);
    expect(interest.output.plots.binance).toEqual([100, 100, 100, 100]);
    expect(interest.output.plots.okx).toEqual([NaN, NaN, NaN, 15]);
    expect(interest.output.plots.deribit.every(Number.isNaN)).toBe(true);
    // The third venue joined on the last bar (15.01.2027, 16:00 in Berlin).
    expect(interest.note).toBe("3 Börsen, in BTC. Vollständig seit 15.01.2027, 16:00.");
    // Funding in percent per eight hours; the first bar comes from a history without funding.
    expect(funding.output.plots.value.map((value) => Number(value.toFixed(6)))).toEqual([NaN, -0.005, -0.01, -0.015]);
    expect(funding.output.colors?.value).toEqual([undefined, "#ef5350", "#ef5350", "#ef5350"]);
    expect(funding.note).toBe("3 Börsen, nach Open Interest gewichtet.");
    expect(calls, "both indicators share one request").toHaveLength(1);
    const query = new URL(calls[0].url, "http://chartwerk.test").searchParams;
    expect([query.get("interval"), query.get("from")]).toEqual(["1h", String(T0)]);
  });

  it("scales funding to a year and shows open interest as its value when the settings ask for it", async () => {
    mockFetchWith((call) => answer(call));
    const indicators = [withInputs(indicator("funding"), { rate: "year" }), withInputs(indicator("openInterest"), { unit: "quote" }), withInputs(indicator("fundingAll"), { rate: "year" })];

    const { result } = renderHook(() => useDerivatives(indicators, context), { wrapper });

    await eventually(() => expect(result.current.every((rendered) => rendered.output.revision === "1")).toBe(true));
    const [funding, interest, fundingAll] = result.current;
    // -0.02 % per eight hours, three times a day for a year.
    expect(funding.output.plots.value.map((value) => Number(value.toFixed(4)))).toEqual([-21.9, -21.9, -21.9, -21.9]);
    expect(funding.note).toBe("Aufs Jahr gerechnet.");
    // Every bar closes at 100 USDT.
    expect(interest.output.plots.value).toEqual([100_000, 100_100, 100_200, 100_300]);
    expect(interest.note).toBe("In USDT.");
    expect(fundingAll.output.plots.value.map((value) => Number(value.toFixed(4)))).toEqual([NaN, -5.475, -10.95, -16.425]);
    expect(fundingAll.note).toBe("3 Börsen, nach Open Interest gewichtet. Aufs Jahr gerechnet.");
  });

  it("shows how the open interest changed over the venues that reported on both bars", async () => {
    // Binance moves, Bybit drops out on the last bar, OKX joins there: neither counts as a change.
    const venues = [{ binance: 100, bybit: 30 }, { binance: 110, bybit: 30 }, { binance: 105, bybit: 33 }, { binance: 105, okx: 15 }];
    mockFetchWith((call) => {
      if (!call.url.startsWith("/api/v1/market/derivatives")) return answer(call);
      const bars = candles.map((candle, i) => ({ time: candle.time, openInterest: Object.values(venues[i]).reduce((a, b) => a + b, 0), venues: venues[i], funding: null }));
      return jsonResponse(200, { recorded: true, asset: "BTC", assets: ["BTC"], bars });
    });
    const indicators = [indicator("openInterestChange"), withInputs(indicator("openInterestChange"), { unit: "quote" })];

    const { result } = renderHook(() => useDerivatives(indicators, context), { wrapper });

    await eventually(() => expect(result.current.every((rendered) => rendered.output.revision === "1")).toBe(true));
    const [inBase, inQuote] = result.current;
    expect(inBase.output.plots.value).toEqual([NaN, 10, -2, 0]);
    expect(inBase.output.colors?.value).toEqual([undefined, "#26a69a", "#ef5350", "#26a69a"]);
    expect(inBase.note).toBe("Je Kerze, in BTC, über die Börsen, die in beiden Kerzen gemeldet haben. Bybit fehlt gerade.");
    expect(inQuote.output.plots.value).toEqual([NaN, 1000, -200, 0]);
  });

  it("weights the bars' prices by the open interest opened or closed on them (OIWAP)", async () => {
    // Binance opens 10 BTC on the second bar and closes 2 on the third; Bybit drops out on the last.
    const venues = [{ binance: 100, bybit: 30 }, { binance: 110, bybit: 30 }, { binance: 108, bybit: 30 }, { binance: 108 }];
    mockFetchWith((call) => {
      if (!call.url.startsWith("/api/v1/market/derivatives")) return answer(call);
      const bars = candles.map((candle, i) => ({ time: candle.time, openInterest: Object.values(venues[i]).reduce((a, b) => a + b, 0), venues: venues[i], funding: null }));
      return jsonResponse(200, { recorded: true, asset: "BTC", assets: ["BTC"], bars });
    });
    // Typical prices 110, 120, 130, 140.
    const rising = candles.map((candle, i) => ({ ...candle, high: 111 + 10 * i, low: 109 + 10 * i, close: 110 + 10 * i }));
    const indicators = [indicator("oiwap"), withInputs(indicator("oiwap"), { length: 2 })];

    const { result } = renderHook(() => useDerivatives(indicators, { ...context, candles: rising }), { wrapper });

    await eventually(() => expect(result.current.every((rendered) => rendered.output.revision === "1")).toBe(true));
    const [long, short] = result.current;
    expect(long.output.plots.value.map((value) => Number(value.toFixed(4)))).toEqual([NaN, 120, 121.6667, 121.6667]);
    expect(short.output.plots.value.map((value) => Number(value.toFixed(4))), "the second bar has left the window").toEqual([NaN, 120, 121.6667, 130]);
    expect(long.note).toBe("Bybit fehlt gerade.");
  });

  it("names the venues that dropped out of the newest bar", async () => {
    mockFetchWith((call) => {
      if (!call.url.startsWith("/api/v1/market/derivatives")) return answer(call);
      const all = { binance: 100, bybit: 30, okx: 15 };
      const bars = candles.map((candle, i) => {
        const venues = i === candles.length - 1 ? { binance: 100 } : all;
        return { time: candle.time, openInterest: Object.values(venues).reduce((a, b) => a + b, 0), venues, funding: 0.0001 };
      });
      return jsonResponse(200, { recorded: true, asset: "BTC", assets: ["BTC"], bars });
    });
    const indicators = [indicator("openInterestAll"), indicator("fundingAll")];

    const { result } = renderHook(() => useDerivatives(indicators, context), { wrapper });

    await eventually(() => expect(result.current.every((rendered) => rendered.output.revision === "1")).toBe(true));
    const [interest, funding] = result.current;
    expect(interest.note, "instead of when all were in").toBe("1 Börse, in BTC. Bybit und OKX fehlen gerade.");
    expect(funding.note).toBe("1 Börse, nach Open Interest gewichtet. Bybit und OKX fehlen gerade.");
  });

  it("shows the annualised basis and the Coinbase premium in percent", async () => {
    mockFetchWith((call) => answer(call));
    const indicators = [indicator("basis"), indicator("coinbasePremium")];

    const { result } = renderHook(() => useDerivatives(indicators, context), { wrapper });

    await eventually(() => expect(result.current.every((rendered) => rendered.output.revision === "1")).toBe(true));
    const [basis, coinbase] = result.current;
    expect(basis.output.plots.value.map((value) => Number(value.toFixed(6)))).toEqual([1, 2, 3, 4]);
    expect(basis.note, "the chart's own pair needs no remark").toBeUndefined();
    expect(coinbase.output.plots.value.map((value) => Number(value.toFixed(6)))).toEqual([-0.1, 0.2, 0.3, 0.4]);
    expect(coinbase.output.colors?.value).toEqual(["#ef5350", "#26a69a", "#26a69a", "#26a69a"]);
    expect(coinbase.note).toBeUndefined();
  });

  it("smooths the basis over as many bars as the settings ask for", async () => {
    mockFetchWith((call) => answer(call));
    const indicators = [withInputs(indicator("basis"), { smoothing: 2 })];

    const { result } = renderHook(() => useDerivatives(indicators, context), { wrapper });

    await eventually(() => expect(result.current[0].output.revision).toBe("1"));
    expect(result.current[0].output.plots.value.map((value) => Number(value.toFixed(6)))).toEqual([1, 1.5, 2.5, 3.5]);
  });

  it("names the contract and the markets when they are not the chart's pair", async () => {
    mockFetchWith((call) => answer(call));
    const indicators = [indicator("basis"), indicator("coinbasePremium")];

    const { result } = renderHook(() => useDerivatives(indicators, { ...context, symbol: "BTCEUR" }), { wrapper });

    await eventually(() => expect(result.current.map((rendered) => rendered.note)).toEqual(["Aus dem Quartalskontrakt BTCUSDT.", "Coinbase BTC-USD gegen Binance BTCUSDT."]));
  });

  it("says when a pair has no quarterly contract or no market on Coinbase", async () => {
    mockFetchWith((call) => answer(call, ""));
    const indicators = [indicator("basis"), indicator("coinbasePremium")];

    const { result } = renderHook(() => useDerivatives(indicators, { ...context, symbol: "PEPEUSDT", base: "PEPE" }), { wrapper });

    await eventually(() =>
      expect(result.current.map((rendered) => rendered.error)).toEqual([
        "Für PEPEUSDT gibt es keinen Quartalskontrakt.",
        "PEPE wird nicht auf beiden Börsen gehandelt (Coinbase gegen Dollar, Binance gegen USDT).",
      ]),
    );
  });

  it("says which assets are recorded when the pair's is not", async () => {
    mockFetchWith((call) => answer(call, ""));

    const { result } = renderHook(() => useDerivatives([indicator("openInterestAll")], context), { wrapper });

    await eventually(() => expect(result.current[0].error).toBe("Für BTC werden die Börsen nicht aufgezeichnet (aufgezeichnet: ETH)."));
  });

  it("names the perpetual a pair's data comes from", async () => {
    mockFetchWith((call) => answer(call, "BTCUSDT"));

    const { result } = renderHook(() => useDerivatives([indicator("funding")], { ...context, symbol: "BTCEUR", base: "BTC" }), { wrapper });

    await eventually(() => expect(result.current[0].note).toBe("Aus dem Perpetual BTCUSDT."));
  });

  it("says when a pair has no perpetual", async () => {
    mockFetchWith((call) => answer(call, ""));

    const { result } = renderHook(() => useDerivatives([indicator("premium")], { ...context, symbol: "ETHBTC" }), { wrapper });

    await eventually(() => expect(result.current[0].error).toBe("Für ETHBTC gibt es kein Perpetual."));
  });

  it("says when the data cannot be read", async () => {
    mockFetchWith(() => errorResponse(503, "market.unavailable"));

    const { result } = renderHook(() => useDerivatives([indicator("openInterest")], context), { wrapper });

    await eventually(() => expect(result.current[0].error).toBe("Die Daten sind gerade nicht erreichbar."));
  });

  it("offers neither derivatives nor the volume split for stocks, without asking the backend", async () => {
    const calls = mockFetchWith((call) => answer(call));
    const indicators = [indicator("funding"), indicator("cvd")];

    const { result } = renderHook(() => useDerivatives(indicators, { ...context, symbol: "AAPL", assetClass: "stock" }), { wrapper });
    await act(() => new Promise<void>((resolve) => setTimeout(resolve, 50)));

    expect(calls).toHaveLength(0);
    expect(result.current.map((rendered) => rendered.error)).toEqual(["Nur für Krypto-Paare.", "Nur für Krypto-Paare."]);
    expect(result.current[1].output.plots).toEqual({});
  });

  it("reads a commodity contract's own perpetual but not what only crypto assets have", async () => {
    const calls = mockFetchWith((call) => answer(call, "XAUUSDT"));
    const indicators = [indicator("funding"), indicator("openInterest"), indicator("cvd"), indicator("fundingAll"), indicator("basis"), indicator("coinbasePremium")];
    const gold = { ...context, symbol: "XAUUSDT", assetClass: "commodity" as const, base: "XAU" };

    const { result } = renderHook(() => useDerivatives(indicators, gold), { wrapper });

    await eventually(() => expect(result.current[0].output.plots.value?.at(-1)).toBeCloseTo(-0.02));
    const paths = calls.map((call) => new URL(call.url, "http://chartwerk.test").pathname);
    expect([...new Set(paths)].sort()).toEqual(["/api/v1/market/funding", "/api/v1/market/open-interest"]);
    expect(result.current[0].note).toBeUndefined();
    expect(result.current[1].error).toBeUndefined();
    expect(result.current[2].error).toBeUndefined();
    expect(result.current.slice(3).map((rendered) => rendered.error)).toEqual(["Nur für Krypto-Paare.", "Nur für Krypto-Paare.", "Nur für Krypto-Paare."]);
  });

  it("has no premium for second bars", async () => {
    const calls = mockFetchWith((call) => answer(call));

    const { result } = renderHook(() => useDerivatives([indicator("premium")], { ...context, interval: "5s", barSeconds: 5 }), { wrapper });
    await act(() => new Promise<void>((resolve) => setTimeout(resolve, 50)));

    expect(calls).toHaveLength(0);
    expect(result.current[0].error).toBe("Nicht für Sekunden-Kerzen.");
  });

  it("keeps the values shown while older bars are loaded, then reads from the new first bar", async () => {
    const calls = mockFetchWith((call) => answer(call));
    const indicators = [indicator("premium")];
    const older = [bar(T0 - HOUR), ...candles];

    const { result, rerender } = renderHook(({ bars }) => useDerivatives(indicators, { ...context, candles: bars }), { wrapper, initialProps: { bars: candles } });
    await eventually(() => expect(result.current[0].output.revision).toBe("1"));
    rerender({ bars: older });

    // Not a moment without values: the answer read before is put on the new bars at once.
    expect(result.current[0].error).toBeUndefined();
    expect(result.current[0].output.plots.value.map((value) => Number(value.toFixed(6)))).toEqual([NaN, 0.1, 0.2, 0.3, 0.4]);
    await eventually(() => expect(result.current[0].output.revision).toBe("2"));
    expect(new URL(calls[1].url, "http://chartwerk.test").searchParams.get("from")).toBe(String(T0 - HOUR));
  });

  it("reads nothing again when the chart only drops its oldest bar", async () => {
    const calls = mockFetchWith((call) => answer(call));
    const indicators = [indicator("premium"), indicator("funding"), indicator("openInterest"), indicator("openInterestAll")];
    const moved = [...candles.slice(1), bar(T0 + 4 * HOUR)];

    const { result, rerender } = renderHook(({ bars }) => useDerivatives(indicators, { ...context, candles: bars }), { wrapper, initialProps: { bars: candles } });
    await eventually(() => expect(result.current.every((rendered) => rendered.output.revision === "1")).toBe(true));
    rerender({ bars: moved });
    await act(() => new Promise<void>((resolve) => setTimeout(resolve, 80)));

    // A full window moves on with every new bar; the next reading comes with the minute's refresh.
    expect(calls).toHaveLength(4);
    expect(result.current.every((rendered) => rendered.output.revision === "1")).toBe(true);
  });

  it("reads again every minute from the newest value on and redraws", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    const calls = mockFetchWith((call) => answer(call));

    const { result } = renderHook(() => useDerivatives([indicator("premium")], context), { wrapper });
    await eventually(() => expect(result.current[0].output.revision).toBe("1"));
    await act(async () => {
      vi.advanceTimersByTime(LIQUIDITY_REFRESH_MS);
    });

    await eventually(() => expect(result.current[0].output.revision).toBe("2"));
    expect(new URL(calls[1].url, "http://chartwerk.test").searchParams.get("from")).toBe(String(candles.at(-1)!.time));
  });
});
