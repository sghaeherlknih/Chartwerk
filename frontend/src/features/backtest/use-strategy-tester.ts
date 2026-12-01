"use client";

/**
 * State of the strategy tester: the chosen strategy, its inputs and the backtest settings
 * (remembered in the browser), and the result for the bars on the chart.
 */
import { useCallback, useMemo, useState } from "react";
import type { Candle } from "@/features/chart/types";
import type { InputValues } from "@/features/indicators/types";
import { DEFAULT_BACKTEST_SETTINGS, runBacktest, type BacktestResult, type BacktestSettings, type Direction } from "./engine";
import { defaultInputs, findStrategy, STRATEGIES } from "./strategies";

const STORAGE_KEY = "strategy-tester:v1";
const DIRECTIONS: readonly Direction[] = ["long", "short", "both"];

export type StrategyConfig = { type: string; inputs: InputValues; settings: BacktestSettings };

const DEFAULT_CONFIG: StrategyConfig = { type: STRATEGIES[0].type, inputs: defaultInputs(STRATEGIES[0]), settings: DEFAULT_BACKTEST_SETTINGS };

function clamp(value: unknown, min: number, max: number, fallback: number): number {
  return typeof value === "number" && Number.isFinite(value) && value >= min && value <= max ? value : fallback;
}

/** Checks a stored configuration, replacing anything invalid with defaults. */
export function parseStrategyConfig(raw: string | null): StrategyConfig {
  if (!raw) return DEFAULT_CONFIG;
  try {
    const stored = JSON.parse(raw) as Partial<StrategyConfig>;
    const strategy = findStrategy(String(stored.type)) ?? STRATEGIES[0];
    const inputs = defaultInputs(strategy);
    for (const input of strategy.inputs) {
      if (input.kind !== "source") {
        inputs[input.key] = clamp(stored.inputs?.[input.key], input.min, input.max, input.default);
      }
    }
    const settings = (stored.settings ?? {}) as Partial<BacktestSettings>;
    const optionalPercent = (value: unknown) => (value === null || value === undefined ? null : clamp(value, 0.01, 99, Number.NaN) || null);
    return {
      type: strategy.type,
      inputs,
      settings: {
        initialCapital: clamp(settings.initialCapital, 1, 1e12, DEFAULT_BACKTEST_SETTINGS.initialCapital),
        positionSizePercent: clamp(settings.positionSizePercent, 1, 100, DEFAULT_BACKTEST_SETTINGS.positionSizePercent),
        feeRate: clamp(settings.feeRate, 0, 0.05, DEFAULT_BACKTEST_SETTINGS.feeRate),
        direction: DIRECTIONS.includes(settings.direction as Direction) ? (settings.direction as Direction) : DEFAULT_BACKTEST_SETTINGS.direction,
        stopLossPercent: optionalPercent(settings.stopLossPercent),
        takeProfitPercent: optionalPercent(settings.takeProfitPercent),
      },
    };
  } catch {
    return DEFAULT_CONFIG;
  }
}

function readConfig(): StrategyConfig {
  try {
    return parseStrategyConfig(window.localStorage.getItem(STORAGE_KEY));
  } catch {
    return DEFAULT_CONFIG;
  }
}

export type StrategyTester = {
  config: StrategyConfig;
  setConfig: (config: StrategyConfig) => void;
  /** Null while the tester is closed. */
  result: BacktestResult | null;
};

export function useStrategyTester(candles: readonly Candle[], enabled: boolean): StrategyTester {
  const [config, setState] = useState<StrategyConfig>(readConfig);
  const setConfig = useCallback((next: StrategyConfig) => {
    setState(next);
    try {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
    } catch (error) {
      console.warn("Strategy settings could not be saved", error);
    }
  }, []);
  const result = useMemo(() => {
    if (!enabled || candles.length === 0) return null;
    const strategy = findStrategy(config.type) ?? STRATEGIES[0];
    return runBacktest(candles, strategy.signals(candles, config.inputs), config.settings);
  }, [enabled, candles, config]);
  return { config, setConfig, result };
}
