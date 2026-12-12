"use client";

/**
 * Loads the recorded liquidations for the chart and attaches them to the liquidation marker
 * indicator: markers on the bars, and the liquidated values per bar for the legend. Data is read
 * only while the indicator is visible, and again every minute from the newest bar on.
 */
import { useLocale, useTranslations } from "next-intl";
import { useEffect, useMemo, useState } from "react";
import type { AssetClass, Candle } from "@/features/chart/types";
import { COLORS } from "@/features/indicators/definitions/shared";
import type { RenderedIndicator } from "@/features/indicators/types";
import { apiRequest } from "@/lib/api";
import { DEFAULT_MIN_LIQUIDATION_VALUE, liquidationMarks, mergeLiquidationBars } from "./liquidation-markers";
import type { LiquidationBar, LiquidationsResponse } from "./types";
import { LIQUIDITY_REFRESH_MS } from "./use-liquidity";

export const LIQUIDATION_MARKERS = "liqEvents";

/** Why the markers show nothing; the keys of the "liquidity" messages. */
type Problem = "notRecordedLiquidations" | "nothingRecordedLiquidations" | "unavailable";

type LiquidationsState = { key: string; bars: LiquidationBar[]; perpetual: string; sameQuote: boolean; symbols: string[]; problem: Problem | null };

/** Reads the newest bars of the recording, then every minute the bars from the newest one on. */
function useLiquidationBars(key: string | null, symbol: string, interval: string): LiquidationsState | null {
  const [state, setState] = useState<LiquidationsState | null>(null);
  useEffect(() => {
    if (key === null) {
      return;
    }
    let cancelled = false;
    let bars: LiquidationBar[] = [];
    let loaded = false;
    const load = async () => {
      const query = new URLSearchParams({ symbol, interval });
      // Without a bar yet, every reading is a full one.
      const from = loaded ? (bars.at(-1)?.time ?? null) : null;
      if (from !== null) {
        query.set("from", String(from));
      }
      try {
        const answer = await apiRequest<LiquidationsResponse>("GET", `/api/v1/market/liquidations?${query.toString()}`);
        if (cancelled) {
          return;
        }
        bars = mergeLiquidationBars(bars, answer.bars, from);
        loaded = true;
        let problem: Problem | null = null;
        if (!answer.recorded) {
          problem = answer.symbols.length > 0 ? "notRecordedLiquidations" : "nothingRecordedLiquidations";
        }
        setState({ key, bars, perpetual: answer.perpetual, sameQuote: answer.sameQuote, symbols: answer.symbols, problem });
      } catch {
        // A failed refresh keeps what was read.
        if (!cancelled && !loaded) {
          setState({ key, bars, perpetual: "", sameQuote: false, symbols: [], problem: "unavailable" });
        }
      }
    };
    void load();
    const timer = setInterval(() => void load(), LIQUIDITY_REFRESH_MS);
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  }, [key, symbol, interval]);
  return state?.key === key ? state : null;
}

type ChartContext = {
  symbol: string;
  interval: string;
  barSeconds: number;
  /** The chart's bars: markers sit on them. */
  candles: readonly Candle[];
  /** The symbol's asset class; null while that is not known yet (its bars are loading). Only crypto pairs have these data. */
  assetClass: AssetClass | null;
};

/** The indicators with the liquidation markers attached, or the reason they show nothing. */
export function useLiquidationMarkers(indicators: RenderedIndicator[], { symbol, interval, barSeconds, candles, assetClass }: ChartContext): RenderedIndicator[] {
  const t = useTranslations("liquidity");
  const locale = useLocale();
  const indicator = indicators.find((candidate) => candidate.config.type === LIQUIDATION_MARKERS && candidate.config.visible);
  const state = useLiquidationBars(indicator && assetClass === "crypto" ? `${symbol}|${interval}` : null, symbol, interval);
  const minValue = Number(indicator?.config.inputs.minValue ?? DEFAULT_MIN_LIQUIDATION_VALUE);
  const longColor = indicator?.config.plots.longs?.color ?? COLORS.down;
  const shortColor = indicator?.config.plots.shorts?.color ?? COLORS.up;
  const bars = state?.bars;
  const sameQuote = state?.sameQuote ?? false;
  const marks = useMemo(() => {
    if (!bars || bars.length === 0) {
      return null;
    }
    const compact = new Intl.NumberFormat(locale, { notation: "compact", maximumFractionDigits: 1 });
    return liquidationMarks(bars, candles, barSeconds, { longColor, shortColor, minValue, sameQuote, formatValue: (value) => compact.format(value) });
  }, [bars, candles, barSeconds, longColor, shortColor, minValue, sameQuote, locale]);

  return useMemo(() => {
    if (!indicator) {
      return indicators;
    }
    return indicators.map((candidate) => {
      if (candidate !== indicator) {
        return candidate;
      }
      if (assetClass !== null && assetClass !== "crypto") {
        return { ...candidate, error: t("cryptoOnly") };
      }
      if (!state) {
        return candidate;
      }
      if (state.problem === "notRecordedLiquidations") {
        return { ...candidate, error: t("notRecordedLiquidations", { symbol, symbols: state.symbols.join(", ") }) };
      }
      if (state.problem) {
        return { ...candidate, error: t(state.problem) };
      }
      const parts: string[] = [];
      if (state.perpetual && state.perpetual !== symbol) {
        parts.push(state.sameQuote ? t("liquidationsFrom", { perpetual: state.perpetual }) : t("liquidationsFromOtherQuote", { perpetual: state.perpetual }));
      }
      if (state.bars.length === 0) {
        parts.push(t("noLiquidationsYet"));
      }
      return {
        ...candidate,
        output: marks ? { plots: { longs: marks.longs, shorts: marks.shorts } } : candidate.output,
        markers: marks?.markers,
        note: parts.length > 0 ? parts.join(" ") : undefined,
      };
    });
  }, [indicators, indicator, assetClass, state, marks, symbol, t]);
}
