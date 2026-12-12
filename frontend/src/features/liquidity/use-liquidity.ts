"use client";

/**
 * Loads the data of the liquidity heatmaps for the chart and attaches the heatmaps to their
 * indicators: the open interest of the perpetual (estimated liquidations) and the recorded order
 * books. Data is read only while such an indicator is visible, and again every minute.
 */
import { useTranslations } from "next-intl";
import { useEffect, useMemo, useState } from "react";
import type { AssetClass, Candle, CandleResponse } from "@/features/chart/types";
import type { RenderedIndicator } from "@/features/indicators/types";
import { apiRequest } from "@/lib/api";
import { estimateLiquidations, liquidationHeatmap, liquidationWindow, PROVIDER_DAYS, shortfallDays, type LiquidationModel } from "./liquidation-model";
import { mergeOrderBookColumns, orderBookHeatmap } from "./orderbook";
import type { OpenInterestResponse, OrderBookColumn, OrderBookResponse } from "./types";

export const LIQUIDATION_HEATMAP = "liqHeatmap";
export const ORDER_BOOK_HEATMAP = "bookHeatmap";

/** Both heatmaps are read again this often; the backend records the order books once a minute. */
export const LIQUIDITY_REFRESH_MS = 60_000;

/** The order book is recorded once a minute, so no column is shorter. */
const MIN_ORDER_BOOK_PERIOD = 60;
const DEFAULT_DAYS = 7;
const MARKET_PATH = "/api/v1/market";

/** Why a heatmap shows nothing; the keys of the "liquidity" messages. */
type Problem = "cryptoOnly" | "noFutures" | "notRecorded" | "nothingRecorded" | "noRecordingYet" | "unavailable";

/**
 * `perpetual`: the contract the estimate comes from, empty while unknown. `reach`: the whole days
 * the readings reach back when that is less than the lookback, else null; `recorded`: whether the
 * backend records the contract (if not, its history ends with the provider's month).
 */
type LiquidationState = { key: string; model: LiquidationModel | null; perpetual: string; recorded: boolean; reach: number | null; problem: Problem | null };

type OrderBookState = { key: string; columns: OrderBookColumn[]; symbols: string[]; problem: Problem | null };

/** Reads the open interest and bars of the lookback, estimates the levels, repeats every minute. */
function useLiquidationModel(key: string | null, symbol: string, days: number): LiquidationState | null {
  const [state, setState] = useState<LiquidationState | null>(null);
  useEffect(() => {
    if (key === null) {
      return;
    }
    let cancelled = false;
    const span = liquidationWindow(days);
    const load = async () => {
      try {
        const [interest, bars] = await Promise.all([
          apiRequest<OpenInterestResponse>("GET", `${MARKET_PATH}/open-interest?${new URLSearchParams({ symbol, period: span.period, limit: String(span.points) })}`),
          apiRequest<CandleResponse>("GET", `${MARKET_PATH}/candles?${new URLSearchParams({ symbol, interval: span.period, limit: String(Math.min(1000, span.points + 1)) })}`),
        ]);
        if (!cancelled) {
          const model = estimateLiquidations(interest.points, bars.candles, span.seconds);
          setState({
            key,
            model,
            perpetual: interest.perpetual ?? "",
            recorded: interest.recorded === true,
            reach: shortfallDays(interest.points, span),
            problem: interest.points.length === 0 ? "noFutures" : null,
          });
        }
      } catch {
        // A failed refresh keeps the last estimate.
        if (!cancelled) {
          setState((current) => (current?.key === key && current.model ? current : { key, model: null, perpetual: "", recorded: false, reach: null, problem: "unavailable" }));
        }
      }
    };
    void load();
    const timer = setInterval(() => void load(), LIQUIDITY_REFRESH_MS);
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  }, [key, symbol, days]);
  return state?.key === key ? state : null;
}

/** Reads the recorded books, then every minute the books from the newest column on. */
function useOrderBook(key: string | null, symbol: string, interval: string): OrderBookState | null {
  const [state, setState] = useState<OrderBookState | null>(null);
  useEffect(() => {
    if (key === null) {
      return;
    }
    let cancelled = false;
    let columns: OrderBookColumn[] = [];
    const load = async () => {
      const query = new URLSearchParams({ symbol, interval });
      const newest = columns.at(-1);
      if (newest) {
        query.set("from", String(newest.time));
      }
      try {
        const answer = await apiRequest<OrderBookResponse>("GET", `${MARKET_PATH}/orderbook?${query.toString()}`);
        if (cancelled) {
          return;
        }
        columns = mergeOrderBookColumns(columns, answer.columns);
        let problem: Problem | null = null;
        if (!answer.recorded) {
          problem = answer.symbols.length > 0 ? "notRecorded" : "nothingRecorded";
        } else if (columns.length === 0) {
          problem = "noRecordingYet";
        }
        setState({ key, columns, symbols: answer.symbols, problem });
      } catch {
        if (!cancelled && columns.length === 0) {
          setState({ key, columns, symbols: [], problem: "unavailable" });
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
  /** The chart's bars: their highs and lows end the liquidation levels the price reached. */
  candles: readonly Candle[];
  /** The symbol's asset class; null while that is not known yet (its bars are loading). Only crypto pairs have these data. */
  assetClass: AssetClass | null;
};

/** The indicators with the liquidity heatmaps attached, or the reason they show nothing. */
export function useLiquidityHeatmaps(indicators: RenderedIndicator[], { symbol, interval, barSeconds, candles, assetClass }: ChartContext): RenderedIndicator[] {
  const t = useTranslations("liquidity");
  const liquidation = indicators.find((indicator) => indicator.config.type === LIQUIDATION_HEATMAP && indicator.config.visible);
  const book = indicators.find((indicator) => indicator.config.type === ORDER_BOOK_HEATMAP && indicator.config.visible);
  const days = Number(liquidation?.config.inputs.days ?? DEFAULT_DAYS);
  const crypto = assetClass === "crypto";
  const liquidationState = useLiquidationModel(liquidation && crypto ? `${symbol}|${days}` : null, symbol, days);
  const bookState = useOrderBook(book && crypto ? `${symbol}|${interval}` : null, symbol, interval);
  const model = liquidationState?.model ?? null;
  const liquidationMap = useMemo(() => (model ? liquidationHeatmap(model, candles, barSeconds) : undefined), [model, candles, barSeconds]);
  const bookMap = useMemo(
    () => (bookState && bookState.columns.length > 0 ? orderBookHeatmap(bookState.columns, Math.max(MIN_ORDER_BOOK_PERIOD, barSeconds)) : undefined),
    [bookState, barSeconds],
  );

  return useMemo(() => {
    if (!liquidation && !book) {
      return indicators;
    }
    return indicators.map((indicator) => {
      const { type, visible } = indicator.config;
      if (!visible || (type !== LIQUIDATION_HEATMAP && type !== ORDER_BOOK_HEATMAP)) {
        return indicator;
      }
      if (assetClass !== null && !crypto) {
        return { ...indicator, error: t("cryptoOnly") };
      }
      if (type === LIQUIDATION_HEATMAP) {
        const problem = liquidationState?.problem;
        return { ...indicator, heatmap: liquidationMap, error: problem ? t(problem) : undefined, note: problem ? undefined : liquidationNote(liquidationState, symbol, days, t) };
      }
      const problem = bookState?.problem;
      const error = problem === "notRecorded" ? t("notRecorded", { symbol, symbols: bookState?.symbols.join(", ") ?? "" }) : problem ? t(problem) : undefined;
      return { ...indicator, heatmap: bookMap, error };
    });
  }, [indicators, liquidation, book, assetClass, crypto, liquidationState, liquidationMap, bookState, bookMap, symbol, days, t]);
}

/**
 * The remarks under the liquidation heatmap: which contract stands for a pair without a perpetual
 * of its own, and how far the readings reach back when that is less than the lookback.
 */
function liquidationNote(
  state: LiquidationState | null,
  symbol: string,
  days: number,
  t: (key: "fromPerpetual" | "shortHistory" | "notRecordedContract", values: Record<string, string | number>) => string,
): string | undefined {
  if (!state) {
    return undefined;
  }
  const { perpetual, recorded, reach } = state;
  const parts: string[] = [];
  if (perpetual && perpetual !== symbol) {
    parts.push(t("fromPerpetual", { perpetual }));
  }
  if (reach !== null) {
    // Beyond the provider's month only a recorded contract has readings.
    parts.push(!recorded && days > PROVIDER_DAYS && perpetual ? t("notRecordedContract", { days: reach, perpetual }) : t("shortHistory", { days: reach }));
  }
  return parts.length > 0 ? parts.join(" ") : undefined;
}
