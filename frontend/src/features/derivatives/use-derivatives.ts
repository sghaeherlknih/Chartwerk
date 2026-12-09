"use client";

/**
 * Loads the data of the derivatives indicators (funding, premium, open interest of the perpetual
 * behind a crypto pair) and puts it on the chart's bars. Data is read only while such an indicator
 * is visible: first for the loaded bars, then every minute from the newest value on. Stocks have no
 * perpetual and no split of their volume, so the volume delta and CVD say so too.
 */
import { useTranslations } from "next-intl";
import { useEffect, useMemo, useRef, useState } from "react";
import type { Candle } from "@/features/chart/types";
import { COLORS } from "@/features/indicators/definitions/shared";
import type { IndicatorOutput, RenderedIndicator } from "@/features/indicators/types";
import type { OpenInterestPoint, OpenInterestResponse } from "@/features/liquidity/types";
import { LIQUIDITY_REFRESH_MS } from "@/features/liquidity/use-liquidity";
import { apiRequest } from "@/lib/api";
import { fundingPerBar, mergeByTime, openInterestLimit, openInterestPerBar, openInterestPeriod, premiumPerBar } from "./align";
import type { FundingEstimate, FundingPoint, FundingResponse, PremiumBar, PremiumResponse } from "./types";

export const FUNDING = "funding";
export const PREMIUM = "premium";
export const OPEN_INTEREST = "openInterest";
const DERIVATIVES = new Set([FUNDING, PREMIUM, OPEN_INTEREST]);
/** Computed from the bars, but only crypto bars carry the split of their volume. */
const VOLUME_SPLIT = new Set(["volumeDelta", "cvd"]);
const MARKET_PATH = "/api/v1/market";
/** The provider has no premium bars shorter than a minute. */
const MIN_PREMIUM_BAR = 60;

/** Why an indicator shows nothing; the keys of the "derivatives" messages. */
type Problem = "noPerpetual" | "unavailable";

/** What was read for key (null when nothing could be read); `revision` counts the reads, so the chart redraws after each one. */
type Loaded<T> = { key: string; data: T | null; perpetual: string; revision: number; problem: Problem | null };

type Read<T> = (previous: T | null) => Promise<{ data: T; perpetual: string }>;

/**
 * Reads for key at once and then every minute; `read` gets what was read before (null at first).
 * A failed first read reports "unavailable", a failed refresh keeps what was read.
 */
function usePolled<T>(key: string | null, read: Read<T>): Loaded<T> | null {
  const [state, setState] = useState<Loaded<T> | null>(null);
  // The key names everything a read depends on; the newest function is used for it.
  const readRef = useRef(read);
  useEffect(() => {
    readRef.current = read;
  });
  useEffect(() => {
    if (key === null) {
      return;
    }
    let cancelled = false;
    let previous: T | null = null;
    let revision = 0;
    const load = async () => {
      try {
        const { data, perpetual } = await readRef.current(previous);
        if (cancelled) {
          return;
        }
        previous = data;
        revision++;
        setState({ key, data, perpetual, revision, problem: perpetual === "" ? "noPerpetual" : null });
      } catch {
        if (!cancelled && previous === null) {
          setState({ key, data: null, perpetual: "", revision, problem: "unavailable" });
        }
      }
    };
    void load();
    const timer = setInterval(() => void load(), LIQUIDITY_REFRESH_MS);
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  }, [key]);
  return state?.key === key ? state : null;
}

type Funding = { points: FundingPoint[]; estimate: FundingEstimate | null };

type ChartContext = {
  symbol: string;
  interval: string;
  barSeconds: number;
  candles: readonly Candle[];
  /** Whether the pair is a stock; null while that is not known yet (its bars are loading). */
  stock: boolean | null;
  /** The pair's base asset, the unit of the open interest. */
  base: string;
};

/** The indicators with their derivatives data attached, or the reason they show nothing. */
export function useDerivatives(indicators: RenderedIndicator[], { symbol, interval, barSeconds, candles, stock, base }: ChartContext): RenderedIndicator[] {
  const t = useTranslations("derivatives");
  const shown = (type: string) => indicators.some((indicator) => indicator.config.type === type && indicator.config.visible);
  const crypto = stock === false && candles.length > 0;
  // A new first bar (older history was loaded) needs the data from there on.
  const first = candles[0]?.time ?? 0;
  const { period, seconds: periodSeconds } = openInterestPeriod(barSeconds);
  const limit = openInterestLimit(candles, barSeconds, periodSeconds);
  const premiumOffered = barSeconds >= MIN_PREMIUM_BAR;

  const funding = usePolled<Funding>(shown(FUNDING) && crypto ? `${symbol}|${first}` : null, async (previous) => {
    const from = previous?.points.at(-1)?.time ?? first;
    const answer = await apiRequest<FundingResponse>("GET", `${MARKET_PATH}/funding?${new URLSearchParams({ symbol, from: String(from) })}`);
    return { data: { points: mergeByTime(previous?.points ?? [], answer.points), estimate: answer.estimate }, perpetual: answer.perpetual };
  });
  const premium = usePolled<PremiumBar[]>(shown(PREMIUM) && crypto && premiumOffered ? `${symbol}|${interval}|${first}` : null, async (previous) => {
    const from = previous?.at(-1)?.time ?? first;
    const answer = await apiRequest<PremiumResponse>("GET", `${MARKET_PATH}/premium?${new URLSearchParams({ symbol, interval, from: String(from) })}`);
    return { data: mergeByTime(previous ?? [], answer.bars), perpetual: answer.perpetual };
  });
  const interest = usePolled<OpenInterestPoint[]>(shown(OPEN_INTEREST) && crypto ? `${symbol}|${period}|${limit}` : null, async () => {
    const answer = await apiRequest<OpenInterestResponse>("GET", `${MARKET_PATH}/open-interest?${new URLSearchParams({ symbol, period, limit: String(limit) })}`);
    return { data: answer.points, perpetual: answer.perpetual };
  });

  const fundingValues = useMemo(
    () => (funding?.data ? fundingPerBar(funding.data.points, funding.data.estimate, candles, barSeconds) : null),
    [funding, candles, barSeconds],
  );
  const premiumValues = useMemo(() => (premium?.data ? premiumPerBar(premium.data, candles) : null), [premium, candles]);
  const interestValues = useMemo(
    () => (interest?.data ? openInterestPerBar(interest.data, candles, barSeconds, periodSeconds) : null),
    [interest, candles, barSeconds, periodSeconds],
  );

  return useMemo(() => {
    const attach = (indicator: RenderedIndicator, state: Loaded<unknown> | null, values: number[] | null, colors?: (value: number) => string | undefined): RenderedIndicator => {
      if (!state) {
        return indicator;
      }
      if (state.problem) {
        return { ...indicator, error: state.problem === "noPerpetual" ? t("noPerpetual", { symbol }) : t("unavailable") };
      }
      const output: IndicatorOutput = { plots: { value: values ?? [] }, revision: String(state.revision) };
      if (colors && values) {
        output.colors = { value: values.map((value) => (Number.isNaN(value) ? undefined : colors(value))) };
      }
      const notes: string[] = [];
      if (state.perpetual !== symbol) {
        notes.push(t("fromPerpetual", { perpetual: state.perpetual }));
      }
      if (indicator.config.type === OPEN_INTEREST) {
        notes.push(t("inBase", { base }));
      }
      return { ...indicator, output, note: notes.length > 0 ? notes.join(" ") : undefined };
    };
    const concerned = ({ config }: RenderedIndicator) => config.visible && (DERIVATIVES.has(config.type) || VOLUME_SPLIT.has(config.type));
    if (!indicators.some(concerned)) {
      return indicators;
    }
    return indicators.map((indicator) => {
      const { type } = indicator.config;
      if (!concerned(indicator)) {
        return indicator;
      }
      if (stock) {
        return { ...indicator, output: { plots: {} }, error: t("cryptoOnly") };
      }
      switch (type) {
        case FUNDING: {
          const positive = indicator.config.plots.value?.color ?? COLORS.up;
          return attach(indicator, funding, fundingValues, (value) => (value >= 0 ? positive : COLORS.down));
        }
        case PREMIUM:
          return premiumOffered ? attach(indicator, premium, premiumValues) : { ...indicator, error: t("noSecondBars") };
        case OPEN_INTEREST:
          return attach(indicator, interest, interestValues);
        default:
          return indicator;
      }
    });
  }, [indicators, stock, funding, fundingValues, premium, premiumValues, premiumOffered, interest, interestValues, symbol, base, t]);
}
