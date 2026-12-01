"use client";

/**
 * Screener data: the filters (remembered in the browser), the request they turn into, and the
 * current page of results from /api/v1/market/screener, refreshed while the page is visible.
 */
import { useCallback, useEffect, useState } from "react";
import { apiRequest } from "@/lib/api";

export const SCREENER_SORTS = ["symbol", "lastPrice", "changePercent", "quoteVolume", "rangePercent", "rangePosition", "trades"] as const;
export type ScreenerSort = (typeof SCREENER_SORTS)[number];

/** Minimum 24h volume in the quote asset; 0 means any. */
export const VOLUME_PRESETS = [0, 100_000, 1_000_000, 10_000_000, 100_000_000] as const;
export type VolumePreset = (typeof VOLUME_PRESETS)[number];

export const CHANGE_PRESETS = ["all", "gainers", "losers", "up5", "up10", "down5", "down10"] as const;
export type ChangePreset = (typeof CHANGE_PRESETS)[number];
const CHANGE_RANGES: Record<ChangePreset, { min?: number; max?: number }> = {
  all: {},
  gainers: { min: 0.01 },
  losers: { max: -0.01 },
  up5: { min: 5 },
  up10: { min: 10 },
  down5: { max: -5 },
  down10: { max: -10 },
};

export const SCREENER_PAGE_SIZE = 50;
/** The backend refreshes its snapshot every 30 seconds; asking more often brings nothing new. */
export const SCREENER_REFRESH_MS = 30_000;
export const SEARCH_DEBOUNCE_MS = 250;
const MAX_SEARCH_LENGTH = 20;
const QUOTE_PATTERN = /^[A-Z0-9]{2,10}$/;
const STORAGE_KEY = "screener:v1";

export type ScreenerFilters = {
  /** Quote asset, or "" for all. */
  quote: string;
  search: string;
  minVolume: VolumePreset;
  change: ChangePreset;
  sort: ScreenerSort;
  descending: boolean;
};

export const DEFAULT_SCREENER_FILTERS: ScreenerFilters = {
  quote: "USDT",
  search: "",
  minVolume: 1_000_000,
  change: "all",
  sort: "quoteVolume",
  descending: true,
};

export type ScreenerRow = {
  symbol: string;
  base: string;
  quote: string;
  pricePrecision: number;
  lastPrice: number;
  changePercent: number;
  highPrice: number;
  lowPrice: number;
  quoteVolume: number;
  trades: number;
  rangePercent: number;
  rangePosition: number;
};

export type ScreenerResult = {
  items: ScreenerRow[];
  total: number;
  quotes: string[];
  updatedAt: string;
  stale: boolean;
};

/** Keeps only letters and digits, upper-cased, as the backend accepts them. */
export function normalizeSearch(raw: string): string {
  return raw
    .toUpperCase()
    .replace(/[^A-Z0-9]/g, "")
    .slice(0, MAX_SEARCH_LENGTH);
}

/** Checks stored filters, replacing anything invalid with defaults. */
export function parseScreenerFilters(raw: string | null): ScreenerFilters {
  if (!raw) return DEFAULT_SCREENER_FILTERS;
  try {
    const stored = JSON.parse(raw) as Partial<Record<keyof ScreenerFilters, unknown>>;
    const pick = <T>(value: unknown, allowed: readonly T[], fallback: T): T => (allowed.includes(value as T) ? (value as T) : fallback);
    return {
      quote: stored.quote === "" || (typeof stored.quote === "string" && QUOTE_PATTERN.test(stored.quote)) ? stored.quote : DEFAULT_SCREENER_FILTERS.quote,
      search: typeof stored.search === "string" ? normalizeSearch(stored.search) : "",
      minVolume: pick(stored.minVolume, VOLUME_PRESETS, DEFAULT_SCREENER_FILTERS.minVolume),
      change: pick(stored.change, CHANGE_PRESETS, DEFAULT_SCREENER_FILTERS.change),
      sort: pick(stored.sort, SCREENER_SORTS, DEFAULT_SCREENER_FILTERS.sort),
      descending: typeof stored.descending === "boolean" ? stored.descending : DEFAULT_SCREENER_FILTERS.descending,
    };
  } catch {
    return DEFAULT_SCREENER_FILTERS;
  }
}

/** The request for one page of results. */
export function screenerPath(filters: ScreenerFilters, page: number): string {
  const params = new URLSearchParams({ sort: filters.sort, order: filters.descending ? "desc" : "asc", limit: String(SCREENER_PAGE_SIZE) });
  if (page > 0) params.set("offset", String(page * SCREENER_PAGE_SIZE));
  if (filters.quote) params.set("quote", filters.quote);
  if (filters.search) params.set("query", filters.search);
  if (filters.minVolume > 0) params.set("minVolume", String(filters.minVolume));
  const range = CHANGE_RANGES[filters.change];
  if (range.min !== undefined) params.set("minChange", String(range.min));
  if (range.max !== undefined) params.set("maxChange", String(range.max));
  return `/api/v1/market/screener?${params.toString()}`;
}

function readFilters(): ScreenerFilters {
  try {
    return parseScreenerFilters(window.localStorage.getItem(STORAGE_KEY));
  } catch {
    return DEFAULT_SCREENER_FILTERS;
  }
}

/** The filters, remembered in this browser. */
export function useScreenerFilters(): [ScreenerFilters, (patch: Partial<ScreenerFilters>) => void] {
  const [filters, setFilters] = useState<ScreenerFilters>(readFilters);
  const update = useCallback((patch: Partial<ScreenerFilters>) => {
    setFilters((current) => {
      const next = { ...current, ...patch };
      try {
        window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
      } catch (error) {
        console.warn("Screener filters could not be saved", error);
      }
      return next;
    });
  }, []);
  return [filters, update];
}

/** value, but only after it stopped changing for delay milliseconds. */
function useDebounced<T>(value: T, delay: number): T {
  const [settled, setSettled] = useState(value);
  useEffect(() => {
    const timer = window.setTimeout(() => setSettled(value), delay);
    return () => window.clearTimeout(timer);
  }, [value, delay]);
  return settled;
}

export type ScreenerState = {
  result: ScreenerResult | null;
  /** Error of the last request; the previous result stays shown. */
  error: unknown;
  /** True while the shown result belongs to other filters. */
  loading: boolean;
  refresh: () => void;
};

export function useScreener(filters: ScreenerFilters, page: number): ScreenerState {
  const search = useDebounced(filters.search, SEARCH_DEBOUNCE_MS);
  const path = screenerPath({ ...filters, search }, page);
  const [state, setState] = useState<{ path: string | null; result: ScreenerResult | null; error: unknown }>({ path: null, result: null, error: null });
  const [round, setRound] = useState(0);

  useEffect(() => {
    let cancelled = false;
    apiRequest<ScreenerResult>("GET", path).then(
      (result) => {
        if (!cancelled) setState({ path, result, error: null });
      },
      (error: unknown) => {
        if (!cancelled) setState((current) => ({ path, result: current.result, error }));
      },
    );
    return () => {
      cancelled = true;
    };
  }, [path, round]);

  useEffect(() => {
    const refreshIfVisible = () => {
      if (document.visibilityState === "visible") setRound((value) => value + 1);
    };
    const timer = window.setInterval(refreshIfVisible, SCREENER_REFRESH_MS);
    document.addEventListener("visibilitychange", refreshIfVisible);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", refreshIfVisible);
    };
  }, []);

  const refresh = useCallback(() => setRound((value) => value + 1), []);
  return { result: state.result, error: state.error, loading: state.path !== path, refresh };
}
