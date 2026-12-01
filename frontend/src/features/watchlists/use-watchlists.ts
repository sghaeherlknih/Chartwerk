"use client";

/**
 * The signed-in user's watchlists (/api/v1/watchlists): named, ordered lists of symbols kept on
 * the server, so phone and PC show the same lists.
 */
import { useCallback, useEffect, useState } from "react";
import { apiRequest } from "@/lib/api";

export type Watchlist = { id: string; name: string; symbols: string[] };

export const MAX_WATCHLIST_NAME = 40;
export const MAX_WATCHLIST_SYMBOLS = 200;
/** Symbols of the list offered to users without any list. */
export const DEFAULT_WATCHLIST_SYMBOLS = ["BTCUSDT", "ETHUSDT", "SOLUSDT", "BNBUSDT", "XRPUSDT", "DOGEUSDT"];

const PATH = "/api/v1/watchlists";

export type WatchlistsApi = {
  lists: Watchlist[];
  loaded: boolean;
  /** Error of the last failed change (cleared by the next success). */
  error: unknown;
  create: (name: string, symbols?: string[]) => Promise<Watchlist>;
  rename: (id: string, name: string) => Promise<void>;
  /** Replaces the ordered symbols; shown at once, reverted if the server refuses. */
  setSymbols: (id: string, symbols: string[]) => Promise<void>;
  remove: (id: string) => Promise<void>;
};

export function useWatchlists(): WatchlistsApi {
  const [lists, setLists] = useState<Watchlist[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState<unknown>(null);

  useEffect(() => {
    let cancelled = false;
    apiRequest<{ items: Watchlist[] }>("GET", PATH).then(
      (response) => {
        if (cancelled) return;
        setLists(response.items);
        setLoaded(true);
      },
      (failure: unknown) => {
        if (cancelled) return;
        setError(failure);
        setLoaded(true);
      },
    );
    return () => {
      cancelled = true;
    };
  }, []);

  const track = useCallback(async <T>(request: Promise<T>): Promise<T> => {
    try {
      const result = await request;
      setError(null);
      return result;
    } catch (failure) {
      setError(failure);
      throw failure;
    }
  }, []);

  const create = useCallback(
    async (name: string, symbols: string[] = []) => {
      const list = await track(apiRequest<Watchlist>("POST", PATH, { name, symbols }));
      setLists((current) => [...current, list]);
      return list;
    },
    [track],
  );

  const rename = useCallback(
    async (id: string, name: string) => {
      const list = await track(apiRequest<Watchlist>("PATCH", `${PATH}/${encodeURIComponent(id)}`, { name }));
      setLists((current) => current.map((entry) => (entry.id === id ? list : entry)));
    },
    [track],
  );

  const setSymbols = useCallback(
    async (id: string, symbols: string[]) => {
      let previous: string[] | undefined;
      setLists((current) =>
        current.map((entry) => {
          if (entry.id !== id) return entry;
          previous = entry.symbols;
          return { ...entry, symbols };
        }),
      );
      try {
        const list = await track(apiRequest<Watchlist>("PATCH", `${PATH}/${encodeURIComponent(id)}`, { symbols }));
        setLists((current) => current.map((entry) => (entry.id === id ? list : entry)));
      } catch (failure) {
        setLists((current) => current.map((entry) => (entry.id === id && previous ? { ...entry, symbols: previous } : entry)));
        throw failure;
      }
    },
    [track],
  );

  const remove = useCallback(
    async (id: string) => {
      await track(apiRequest("DELETE", `${PATH}/${encodeURIComponent(id)}`));
      setLists((current) => current.filter((entry) => entry.id !== id));
    },
    [track],
  );

  return { lists, loaded, error, create, rename, setSymbols, remove };
}
