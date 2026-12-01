"use client";

/**
 * Chart settings remembered per browser (symbol, timeframe, style, scale). They are a
 * convenience only; layouts shared across devices come from the backend later.
 * Data classification: Internal, contains no personal data.
 */
import { useCallback, useSyncExternalStore } from "react";
import { DEFAULT_TIMEFRAME, findTimeframe } from "./timeframes";
import { CHART_TYPES, SCALE_MODES, type ChartType, type ScaleMode } from "./types";

export type ChartPreferences = {
  symbol: string;
  interval: string;
  chartType: ChartType;
  scaleMode: ScaleMode;
  autoScale: boolean;
};

export const DEFAULT_PREFERENCES: ChartPreferences = {
  symbol: "BTCUSDT",
  interval: DEFAULT_TIMEFRAME,
  chartType: "candles",
  scaleMode: "normal",
  autoScale: true,
};

const STORAGE_KEY = "chart-workspace:v1";
const SYMBOL_PATTERN = /^[A-Z0-9]{2,20}$/;
const listeners = new Set<() => void>();

let cachedRaw: string | null = null;
let cachedValue: ChartPreferences = DEFAULT_PREFERENCES;

/** Parses stored settings, falling back to defaults for anything missing or invalid. */
export function parsePreferences(raw: string | null): ChartPreferences {
  if (!raw) {
    return DEFAULT_PREFERENCES;
  }
  let stored: Partial<Record<keyof ChartPreferences, unknown>>;
  try {
    stored = JSON.parse(raw) as Partial<Record<keyof ChartPreferences, unknown>>;
  } catch (error) {
    console.warn("Stored chart settings are unreadable; using defaults", error);
    return DEFAULT_PREFERENCES;
  }
  return {
    symbol: typeof stored.symbol === "string" && SYMBOL_PATTERN.test(stored.symbol) ? stored.symbol : DEFAULT_PREFERENCES.symbol,
    interval: typeof stored.interval === "string" && findTimeframe(stored.interval) ? stored.interval : DEFAULT_PREFERENCES.interval,
    chartType: (CHART_TYPES as readonly unknown[]).includes(stored.chartType) ? (stored.chartType as ChartType) : DEFAULT_PREFERENCES.chartType,
    scaleMode: (SCALE_MODES as readonly unknown[]).includes(stored.scaleMode) ? (stored.scaleMode as ScaleMode) : DEFAULT_PREFERENCES.scaleMode,
    autoScale: typeof stored.autoScale === "boolean" ? stored.autoScale : DEFAULT_PREFERENCES.autoScale,
  };
}

function readStorage(): string | null {
  try {
    return window.localStorage.getItem(STORAGE_KEY);
  } catch (error) {
    // Storage can be blocked (private mode, policies); the chart then uses defaults.
    console.warn("Chart settings storage is unavailable", error);
    return null;
  }
}

function getSnapshot(): ChartPreferences {
  const raw = readStorage();
  if (raw !== cachedRaw) {
    cachedRaw = raw;
    cachedValue = parsePreferences(raw);
  }
  return cachedValue;
}

function getServerSnapshot(): ChartPreferences {
  return DEFAULT_PREFERENCES;
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  window.addEventListener("storage", listener);
  return () => {
    listeners.delete(listener);
    window.removeEventListener("storage", listener);
  };
}

/** Returns the current settings and a function that changes some of them. */
export function useChartPreferences(): [ChartPreferences, (patch: Partial<ChartPreferences>) => void] {
  const preferences = useSyncExternalStore(subscribe, getSnapshot, getServerSnapshot);
  const update = useCallback((patch: Partial<ChartPreferences>) => {
    const next = { ...getSnapshot(), ...patch };
    try {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
    } catch (error) {
      console.warn("Chart settings could not be saved", error);
      cachedRaw = JSON.stringify(next);
      cachedValue = next;
    }
    listeners.forEach((listener) => listener());
  }, []);
  return [preferences, update];
}
