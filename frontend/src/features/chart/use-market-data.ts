"use client";

/**
 * Loads the candles of one symbol and interval, keeps them live through the backend's
 * Server-Sent Events stream, and pages older history on demand.
 *
 * Stocks differ: the backend sends at most 500 bars and no older pages, the chart keeps that
 * window while new bars arrive, and live updates are drawn at most every STOCK_RENDER_MS.
 */
import { useCallback, useEffect, useRef, useState } from "react";
import { apiRequest } from "@/lib/api";
import { MAX_CANDLES, mergeCandle, mergeSeries, STOCK_MAX_CANDLES } from "./candles";
import { isStock, type Candle, type CandleResponse, type CandleUpdate, type ConnectionState, type SymbolInfo, type Ticker } from "./types";

/** Bars requested per page (the backend's maximum). */
export const CANDLE_PAGE_SIZE = 1000;

/** Live stock updates are collected and drawn at most this often. */
export const STOCK_RENDER_MS = 200;

const MARKET_PATH = "/api/v1/market";

export type MarketData = {
  /** True while the first page for the current symbol and interval is loading. */
  loading: boolean;
  /** Error of the first page load (an ApiError), else null. */
  error: unknown;
  symbolInfo: SymbolInfo | null;
  candles: Candle[];
  ticker: Ticker | null;
  connection: ConnectionState;
  /** Whether older bars may still exist. */
  hasMoreHistory: boolean;
  /** Loads the page of bars before the oldest one shown. */
  loadOlder: () => void;
  /** Unix time the stock market opens next, while the connection state is "closed". */
  nextOpen: number | null;
};

type SeriesState = {
  key: string;
  symbolInfo: SymbolInfo | null;
  candles: Candle[];
  error: unknown;
  hasMoreHistory: boolean;
};

const EMPTY_SERIES: SeriesState = { key: "", symbolInfo: null, candles: [], error: null, hasMoreHistory: true };

function hasMore(page: CandleResponse): boolean {
  return page.hasMore ?? page.candles.length === CANDLE_PAGE_SIZE;
}

function candlesPath(symbol: string, interval: string, endTimeMillis?: number): string {
  const query = new URLSearchParams({ symbol, interval, limit: String(CANDLE_PAGE_SIZE) });
  if (endTimeMillis !== undefined) {
    query.set("endTime", String(endTimeMillis));
  }
  return `${MARKET_PATH}/candles?${query.toString()}`;
}

export function useMarketData(symbol: string, interval: string): MarketData {
  const key = `${symbol}|${interval}`;
  const [series, setSeries] = useState<SeriesState>(EMPTY_SERIES);
  const [ticker, setTicker] = useState<Ticker | null>(null);
  const [connection, setConnection] = useState<{ key: string; state: ConnectionState; nextOpen: number | null }>({
    key: "",
    state: "connecting",
    nextOpen: null,
  });
  const loadingOlder = useRef(false);

  useEffect(() => {
    let cancelled = false;
    // Updates that arrive before the first page are applied once it is there.
    let pending: Candle[] = [];
    let initialLoaded = false;
    let opens = 0;
    let lastStatus = "";
    // Known from the first page: stocks keep a smaller window and draw throttled.
    let limit = MAX_CANDLES;
    let stock = false;
    let queued: Candle[] = [];
    let flushTimer: ReturnType<typeof setTimeout> | null = null;

    const applyUpdates = (updates: Candle[]) =>
      setSeries((previous) => {
        if (previous.key !== key) {
          return previous;
        }
        let candles = previous.candles;
        for (const update of updates) {
          candles = mergeCandle(candles, update, limit);
        }
        return { ...previous, candles };
      });

    const applyPage = (page: CandleResponse) => {
      if (cancelled) {
        return;
      }
      stock = isStock(page.symbol);
      limit = stock ? STOCK_MAX_CANDLES : MAX_CANDLES;
      setSeries((previous) => {
        const base = previous.key === key ? previous.candles : [];
        let candles = mergeSeries(base, page.candles, limit);
        for (const update of pending) {
          candles = mergeCandle(candles, update, limit);
        }
        pending = [];
        return {
          key,
          symbolInfo: page.symbol,
          candles,
          error: null,
          hasMoreHistory: previous.key === key ? previous.hasMoreHistory : hasMore(page),
        };
      });
      initialLoaded = true;
    };

    const loadLatest = () =>
      apiRequest<CandleResponse>("GET", candlesPath(symbol, interval)).then(applyPage, (error: unknown) => {
        if (!cancelled && !initialLoaded) {
          setSeries({ ...EMPTY_SERIES, key, error });
        }
      });

    void loadLatest();

    const source = new EventSource(`${MARKET_PATH}/stream?${new URLSearchParams({ symbol, interval }).toString()}`);
    source.addEventListener("open", () => {
      opens += 1;
      // After a reconnect, bars may have closed while the stream was down: reload the latest page.
      if (opens > 1) {
        void loadLatest();
      }
    });
    source.addEventListener("candle", (event) => {
      const update = JSON.parse((event as MessageEvent<string>).data) as CandleUpdate;
      if (!initialLoaded) {
        pending.push(update.candle);
        return;
      }
      if (!stock) {
        applyUpdates([update.candle]);
        return;
      }
      queued.push(update.candle);
      flushTimer ??= setTimeout(() => {
        flushTimer = null;
        const updates = queued;
        queued = [];
        if (!cancelled) applyUpdates(updates);
      }, STOCK_RENDER_MS);
    });
    source.addEventListener("ticker", (event) => {
      setTicker(JSON.parse((event as MessageEvent<string>).data) as Ticker);
    });
    source.addEventListener("status", (event) => {
      const status = JSON.parse((event as MessageEvent<string>).data) as { state: string; nextOpen?: number };
      // The backend lost the exchange connection meanwhile, or the stock market just opened:
      // bars may have closed unseen.
      if (status.state === "live" && (lastStatus === "reconnecting" || lastStatus === "closed")) {
        void loadLatest();
      }
      lastStatus = status.state;
      if (status.state === "closed") {
        setConnection({ key, state: "closed", nextOpen: status.nextOpen ?? null });
        return;
      }
      setConnection({ key, state: status.state === "live" ? "live" : "reconnecting", nextOpen: null });
    });
    source.addEventListener("error", () => {
      // A closed source will not retry on its own (e.g. the session ended).
      setConnection({ key, state: source.readyState === EventSource.CLOSED ? "offline" : "reconnecting", nextOpen: null });
    });

    return () => {
      cancelled = true;
      if (flushTimer !== null) clearTimeout(flushTimer);
      source.close();
    };
  }, [key, symbol, interval]);

  const current = series.key === key ? series : EMPTY_SERIES;

  const loadOlder = useCallback(() => {
    const oldest = current.candles[0];
    // At the memory cap, older pages would be trimmed away again right after loading.
    if (!oldest || loadingOlder.current || !current.hasMoreHistory || current.candles.length >= MAX_CANDLES) {
      return;
    }
    loadingOlder.current = true;
    apiRequest<CandleResponse>("GET", candlesPath(symbol, interval, oldest.time * 1000 - 1))
      .then(
        (page) => {
          setSeries((previous) =>
            previous.key === key
              ? {
                  ...previous,
                  candles: mergeSeries(page.candles, previous.candles),
                  hasMoreHistory: hasMore(page),
                }
              : previous,
          );
        },
        (error: unknown) => {
          console.warn("Older candles could not be loaded", error);
        },
      )
      .finally(() => {
        loadingOlder.current = false;
      });
  }, [current.candles, current.hasMoreHistory, key, symbol, interval]);

  return {
    loading: series.key !== key,
    error: current.error,
    symbolInfo: current.symbolInfo,
    candles: current.candles,
    ticker: ticker?.symbol === symbol ? ticker : null,
    connection: connection.key === key ? connection.state : "connecting",
    hasMoreHistory: current.hasMoreHistory,
    loadOlder,
    nextOpen: connection.key === key ? connection.nextOpen : null,
  };
}
