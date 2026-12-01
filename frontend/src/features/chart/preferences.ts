"use client";

/**
 * Chart settings remembered per browser (symbol, timeframe, style, scale). They are a
 * convenience only; layouts shared across devices come from the backend later.
 * Data classification: Internal, contains no personal data.
 */
import { useCallback, useSyncExternalStore } from "react";
import { MAX_INDICATORS, sanitizeIndicatorConfig } from "@/features/indicators/registry";
import type { IndicatorConfig } from "@/features/indicators/types";
import { DEFAULT_TIMEFRAME, findTimeframe, isPreset } from "./timeframes";
import { CHART_TYPES, SCALE_MODES, type ChartType, type ScaleMode } from "./types";

export type ChartPreferences = {
  symbol: string;
  interval: string;
  chartType: ChartType;
  scaleMode: ScaleMode;
  autoScale: boolean;
  indicators: IndicatorConfig[];
  /** Recently used custom timeframes, newest first. */
  customIntervals: string[];
};

/** Custom timeframes kept in the menu. */
export const MAX_CUSTOM_INTERVALS = 6;

export const DEFAULT_PREFERENCES: ChartPreferences = {
  symbol: "BTCUSDT",
  interval: DEFAULT_TIMEFRAME,
  chartType: "candles",
  scaleMode: "normal",
  autoScale: true,
  indicators: [],
  customIntervals: [],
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
    indicators: parseIndicators(stored.indicators),
    customIntervals: parseCustomIntervals(stored.customIntervals),
  };
}

/** Puts a custom timeframe first in the remembered list; presets are not remembered. */
export function rememberInterval(list: readonly string[], interval: string): string[] {
  if (isPreset(interval) || !findTimeframe(interval)) {
    return [...list];
  }
  return [interval, ...list.filter((entry) => entry !== interval)].slice(0, MAX_CUSTOM_INTERVALS);
}

function parseCustomIntervals(raw: unknown): string[] {
  if (!Array.isArray(raw)) {
    return [];
  }
  return [...new Set(raw.filter((entry): entry is string => typeof entry === "string" && !isPreset(entry) && findTimeframe(entry) !== undefined))].slice(
    0,
    MAX_CUSTOM_INTERVALS,
  );
}

/** Keeps every valid stored indicator (unique ids, at most MAX_INDICATORS). */
function parseIndicators(raw: unknown): IndicatorConfig[] {
  if (!Array.isArray(raw)) {
    return [];
  }
  const seen = new Set<string>();
  const indicators: IndicatorConfig[] = [];
  for (const entry of raw.slice(0, MAX_INDICATORS)) {
    const config = sanitizeIndicatorConfig(entry);
    if (config && !seen.has(config.id)) {
      seen.add(config.id);
      indicators.push(config);
    }
  }
  return indicators;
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

/** A change: either the new values, or a function computing them from the latest stored settings. */
export type PreferencesPatch = Partial<ChartPreferences> | ((current: ChartPreferences) => Partial<ChartPreferences>);

/**
 * Returns the current settings and a function that changes some of them. A function patch always
 * sees the latest stored settings, so several quick changes in a row do not overwrite each other.
 */
export function useChartPreferences(): [ChartPreferences, (patch: PreferencesPatch) => void] {
  const preferences = useSyncExternalStore(subscribe, getSnapshot, getServerSnapshot);
  const update = useCallback((patch: PreferencesPatch) => {
    const current = getSnapshot();
    writePreferences({ ...current, ...(typeof patch === "function" ? patch(current) : patch) });
  }, []);
  return [preferences, update];
}

function writePreferences(next: ChartPreferences): void {
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
  } catch (error) {
    console.warn("Chart settings could not be saved", error);
    cachedRaw = JSON.stringify(next);
    cachedValue = next;
  }
  listeners.forEach((listener) => listener());
}

/** The current settings (outside React). */
export function currentPreferences(): ChartPreferences {
  return getSnapshot();
}

/** Replaces the settings with ones from elsewhere (the server), checked like stored ones. */
export function replacePreferences(raw: unknown): void {
  writePreferences(parsePreferences(JSON.stringify(raw)));
}

/** Calls listener after every change of the settings in this tab. */
export function subscribePreferences(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}
