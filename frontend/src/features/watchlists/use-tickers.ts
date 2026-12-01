"use client";

/**
 * Live 24h statistics of many symbols: the current values once over REST, then updates over the
 * backend's ticker stream. Symbols are split into groups the backend accepts per request.
 */
import { useEffect, useState } from "react";
import type { Ticker } from "@/features/chart/types";
import { apiRequest } from "@/lib/api";

/** Symbols per request and per stream (the backend's limit). */
export const TICKER_GROUP_SIZE = 50;

export function useTickers(symbols: readonly string[]): Record<string, Ticker> {
  const key = symbols.join(",");
  const [state, setState] = useState<{ key: string; tickers: Record<string, Ticker> }>({ key: "", tickers: {} });

  useEffect(() => {
    if (key === "") {
      return;
    }
    let cancelled = false;
    const merge = (items: Ticker[]) =>
      setState((previous) => {
        const tickers = previous.key === key ? { ...previous.tickers } : {};
        for (const ticker of items) tickers[ticker.symbol] = ticker;
        return { key, tickers };
      });
    const all = key.split(",");
    const groups: string[][] = [];
    for (let i = 0; i < all.length; i += TICKER_GROUP_SIZE) {
      groups.push(all.slice(i, i + TICKER_GROUP_SIZE));
    }
    const sources = groups.map((group) => {
      const query = new URLSearchParams({ symbols: group.join(",") }).toString();
      apiRequest<{ items: Ticker[] }>("GET", `/api/v1/market/tickers?${query}`).then(
        (response) => {
          if (!cancelled) merge(response.items);
        },
        (error: unknown) => console.warn("Watchlist prices could not be loaded", error),
      );
      const source = new EventSource(`/api/v1/market/tickers/stream?${query}`);
      source.addEventListener("ticker", (event) => {
        if (!cancelled) merge([JSON.parse((event as MessageEvent<string>).data) as Ticker]);
      });
      return source;
    });
    return () => {
      cancelled = true;
      sources.forEach((source) => source.close());
    };
  }, [key]);

  return state.key === key ? state.tickers : {};
}
