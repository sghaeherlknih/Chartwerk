"use client";

/**
 * Chart settings: symbol, timeframe, style, scale and indicators of every chart pane, the layout
 * (1, 2 or 4 charts), the custom timeframes and whether the BTCTracker purchases are drawn. Kept
 * in the browser and synchronised with the server (preferences-sync). The fields at the top level
 * describe the first pane, so settings saved before multi-chart layouts existed stay valid.
 * Data classification: Internal, contains no personal data.
 */
import { useCallback, useSyncExternalStore } from "react";
import { MAX_INDICATORS, sanitizeIndicatorConfig } from "@/features/indicators/registry";
import type { IndicatorConfig } from "@/features/indicators/types";
import { MAX_APPLIED_SCRIPTS, type AppliedScript } from "@/features/script/script-indicators";
import { DEFAULT_TIMEFRAME, findTimeframe, isPreset } from "./timeframes";
import { CHART_TYPES, SCALE_MODES, type ChartType, type ScaleMode } from "./types";

/** Chart layouts: one chart, two side by side, two stacked, or a 2×2 grid. */
export const CHART_LAYOUTS = ["1", "2h", "2v", "4"] as const;
export type ChartLayout = (typeof CHART_LAYOUTS)[number];
export const LAYOUT_PANES: Record<ChartLayout, number> = { "1": 1, "2h": 2, "2v": 2, "4": 4 };
export const MAX_PANES = 4;

/** Settings of one chart pane. */
export type PaneSettings = {
  symbol: string;
  interval: string;
  chartType: ChartType;
  scaleMode: ScaleMode;
  autoScale: boolean;
  indicators: IndicatorConfig[];
  /** Scripts shown on the pane. */
  scripts: AppliedScript[];
};

const PANE_KEYS = ["symbol", "interval", "chartType", "scaleMode", "autoScale", "indicators", "scripts"] as const satisfies readonly (keyof PaneSettings)[];

export type ChartPreferences = PaneSettings & {
  /** Recently used custom timeframes, newest first (shared by all panes). */
  customIntervals: string[];
  layout: ChartLayout;
  /** Index of the pane the toolbar, keyboard shortcuts and side panels act on. */
  activePane: number;
  /** Settings of panes 2 to 4 (pane 1 is the top level). */
  extraPanes: PaneSettings[];
  /** The BTCTracker purchases are left off every chart (markers and average line), e.g. while sharing the screen. */
  purchasesHidden: boolean;
};

/** Custom timeframes kept in the menu. */
export const MAX_CUSTOM_INTERVALS = 6;

const DEFAULT_PANE: PaneSettings = {
  symbol: "BTCUSDT",
  interval: DEFAULT_TIMEFRAME,
  chartType: "candles",
  scaleMode: "normal",
  autoScale: true,
  indicators: [],
  scripts: [],
};

/** Symbols of panes 2 to 4 until the user picks others. */
const EXTRA_PANE_SYMBOLS = ["ETHUSDT", "SOLUSDT", "BNBUSDT"];
const DEFAULT_EXTRA_PANES: PaneSettings[] = EXTRA_PANE_SYMBOLS.map((symbol) => ({ ...DEFAULT_PANE, symbol }));

export const DEFAULT_PREFERENCES: ChartPreferences = {
  ...DEFAULT_PANE,
  customIntervals: [],
  layout: "1",
  activePane: 0,
  extraPanes: DEFAULT_EXTRA_PANES,
  purchasesHidden: false,
};

/** The settings as one pane sees them: its own pane fields plus the shared ones. */
export function paneView(preferences: ChartPreferences, index: number): ChartPreferences {
  if (index === 0) {
    return preferences;
  }
  return { ...preferences, ...(preferences.extraPanes[index - 1] ?? DEFAULT_EXTRA_PANES[index - 1]) };
}

/**
 * Turns a change made by one pane into a change of the whole settings. A new symbol or timeframe
 * turns auto scaling back on: a manual price range fitted to other data would hide the candles.
 */
export function panePatch(current: ChartPreferences, index: number, change: Partial<ChartPreferences>): Partial<ChartPreferences> {
  const view = paneView(current, index);
  const newData = (change.symbol !== undefined && change.symbol !== view.symbol) || (change.interval !== undefined && change.interval !== view.interval);
  const patch = newData ? { ...change, autoScale: true } : change;
  if (index === 0) {
    return patch;
  }
  const shared: Partial<ChartPreferences> = {};
  const pane: Partial<PaneSettings> = {};
  for (const [key, value] of Object.entries(patch) as [keyof ChartPreferences, unknown][]) {
    if ((PANE_KEYS as readonly string[]).includes(key)) {
      (pane as Record<string, unknown>)[key] = value;
    } else {
      (shared as Record<string, unknown>)[key] = value;
    }
  }
  if (Object.keys(pane).length === 0) {
    return shared;
  }
  const extraPanes = current.extraPanes.map((entry, i) => (i === index - 1 ? { ...entry, ...pane } : entry));
  return { ...shared, extraPanes };
}

const STORAGE_KEY = "chart-workspace:v1";
/** Crypto pairs (BTCUSDT) and US stocks (F, BRK.B), as the backend accepts them. */
const SYMBOL_PATTERN = /^(?:[A-Z0-9]{1,20}|[A-Z0-9]{1,15}\.[A-Z0-9]{1,4})$/;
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
  const layout = (CHART_LAYOUTS as readonly unknown[]).includes(stored.layout) ? (stored.layout as ChartLayout) : DEFAULT_PREFERENCES.layout;
  const storedPanes = Array.isArray(stored.extraPanes) ? (stored.extraPanes as unknown[]) : [];
  const activePane = Number.isInteger(stored.activePane) ? Number(stored.activePane) : 0;
  return {
    ...parsePane(stored, DEFAULT_PANE),
    customIntervals: parseCustomIntervals(stored.customIntervals),
    layout,
    activePane: activePane >= 0 && activePane < LAYOUT_PANES[layout] ? activePane : 0,
    extraPanes: DEFAULT_EXTRA_PANES.map((defaults, i) => parsePane((storedPanes[i] ?? {}) as Record<string, unknown>, defaults)),
    purchasesHidden: stored.purchasesHidden === true,
  };
}

/** Checks the settings of one pane field by field, using the defaults for anything invalid. */
function parsePane(stored: Record<string, unknown>, defaults: PaneSettings): PaneSettings {
  if (typeof stored !== "object" || stored === null) {
    return defaults;
  }
  return {
    symbol: typeof stored.symbol === "string" && SYMBOL_PATTERN.test(stored.symbol) ? stored.symbol : defaults.symbol,
    interval: typeof stored.interval === "string" && findTimeframe(stored.interval) ? stored.interval : defaults.interval,
    chartType: (CHART_TYPES as readonly unknown[]).includes(stored.chartType) ? (stored.chartType as ChartType) : defaults.chartType,
    scaleMode: (SCALE_MODES as readonly unknown[]).includes(stored.scaleMode) ? (stored.scaleMode as ScaleMode) : defaults.scaleMode,
    autoScale: typeof stored.autoScale === "boolean" ? stored.autoScale : defaults.autoScale,
    indicators: parseIndicators(stored.indicators),
    scripts: parseScripts(stored.scripts),
  };
}

const SCRIPT_ID_PATTERN = /^[0-9a-f-]{36}$/;

/** Keeps applied scripts with a valid id, each once, at most MAX_APPLIED_SCRIPTS. */
function parseScripts(raw: unknown): AppliedScript[] {
  if (!Array.isArray(raw)) {
    return [];
  }
  const seen = new Set<string>();
  const scripts: AppliedScript[] = [];
  for (const entry of raw) {
    const candidate = entry as Partial<AppliedScript> | null;
    if (typeof candidate?.id === "string" && SCRIPT_ID_PATTERN.test(candidate.id) && !seen.has(candidate.id) && scripts.length < MAX_APPLIED_SCRIPTS) {
      seen.add(candidate.id);
      scripts.push({ id: candidate.id, visible: candidate.visible !== false });
    }
  }
  return scripts;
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
