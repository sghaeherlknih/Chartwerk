"use client";

/**
 * Computes the configured indicators for the current candles. The work is repeated only when the
 * candles or the configuration change.
 */
import { useMemo } from "react";
import type { Candle } from "@/features/chart/types";
import { findIndicator } from "./registry";
import type { IndicatorConfig, RenderedIndicator } from "./types";

export function useRenderedIndicators(candles: readonly Candle[], configs: readonly IndicatorConfig[]): RenderedIndicator[] {
  return useMemo(
    () =>
      configs.flatMap((config) => {
        const definition = findIndicator(config.type);
        if (!definition) {
          return [];
        }
        return [{ config, definition, output: definition.compute(candles, config.inputs) }];
      }),
    [candles, configs],
  );
}
