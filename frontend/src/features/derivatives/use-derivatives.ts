"use client";

/**
 * Loads the data of the derivatives indicators (funding, premium, open interest of the perpetual
 * behind a crypto pair, and what all recorded venues held) and puts it on the chart's bars, in the
 * unit and rate each indicator's settings ask for. Data is read only while such an indicator
 * is visible: first for the loaded bars, then every minute from the newest value on, and again
 * when older bars are loaded. Stocks have no
 * perpetual and no split of their volume, so the volume delta and CVD say so too.
 */
import { useFormatter, useTranslations } from "next-intl";
import { useEffect, useMemo, useRef, useState } from "react";
import type { AssetClass, Candle } from "@/features/chart/types";
import { COLORS } from "@/features/indicators/definitions/shared";
import type { IndicatorOutput, RenderedIndicator } from "@/features/indicators/types";
import type { OpenInterestPoint, OpenInterestResponse } from "@/features/liquidity/types";
import { LIQUIDITY_REFRESH_MS } from "@/features/liquidity/use-liquidity";
import { apiRequest } from "@/lib/api";
import {
  basisPerBar,
  coinbasePremiumPerBar,
  fundingPerBar,
  mergeByTime,
  missingVenues,
  openInterestChanges,
  openInterestLimit,
  openInterestPerBar,
  openInterestPeriod,
  openInterestWeightedPrices,
  premiumPerBar,
  smoothed,
  VENUES,
  venuesPerBar,
} from "./align";
import type {
  BasisPoint,
  BasisResponse,
  FundingEstimate,
  FundingPoint,
  FundingResponse,
  PremiumBar,
  PremiumResponse,
  SpotPremiumPoint,
  SpotPremiumResponse,
  VenuesBar,
  VenuesResponse,
} from "./types";

export const FUNDING = "funding";
export const PREMIUM = "premium";
export const OPEN_INTEREST = "openInterest";
export const BASIS = "basis";
export const COINBASE_PREMIUM = "coinbasePremium";
export const OPEN_INTEREST_ALL = "openInterestAll";
export const OPEN_INTEREST_CHANGE = "openInterestChange";
export const FUNDING_ALL = "fundingAll";
export const OIWAP = "oiwap";
const DERIVATIVES = new Set([FUNDING, PREMIUM, OPEN_INTEREST, BASIS, COINBASE_PREMIUM, OPEN_INTEREST_ALL, OPEN_INTEREST_CHANGE, FUNDING_ALL, OIWAP]);
/** The indicators a commodity contract has no data for: they need a crypto asset on other markets. */
const CRYPTO_ONLY = new Set([BASIS, COINBASE_PREMIUM, OPEN_INTEREST_ALL, OPEN_INTEREST_CHANGE, FUNDING_ALL, OIWAP]);
/** Funding rates are per eight hours: three settlements a day. */
const FUNDINGS_PER_YEAR = 3 * 365;
/** Computed from the bars, but only the bars of crypto pairs and commodity contracts carry the split of their volume. */
const VOLUME_SPLIT = new Set(["volumeDelta", "cvd"]);
const MARKET_PATH = "/api/v1/market";
/** Neither the premium index nor Coinbase has bars shorter than a minute. */
const MIN_PREMIUM_BAR = 60;

/** Why an indicator shows nothing; the keys of the "derivatives" messages. */
type Problem = "noPerpetual" | "noQuarterly" | "noCoinbase" | "notRecorded" | "nothingRecorded" | "noRecordingYet" | "unavailable";

/** What was read for key (null when nothing could be read); `revision` counts the reads, so the chart redraws after each one. */
type Loaded<T> = { key: string; data: T | null; perpetual: string; revision: number; problem: Problem | null };

/**
 * `perpetual` names where the data comes from; empty means the pair has no perpetual unless
 * `problem` says otherwise. `oldest` is the open time of the oldest bar to read for.
 */
type Read<T> = (previous: T | null, oldest: number) => Promise<{ data: T; perpetual: string; problem?: Problem }>;

/**
 * Reads for key at once and then every minute; `read` gets what was read before (null at first).
 * `first` is the chart's oldest bar: when older bars are loaded, everything is read again from
 * there, and what was read before stays shown meanwhile. A chart that only drops its oldest bars
 * (a full window that moves on with every new bar) reads nothing again. A failed first read
 * reports "unavailable", a failed later one keeps what was read.
 */
function usePolled<T>(key: string | null, first: number, read: Read<T>): Loaded<T> | null {
  const [state, setState] = useState<Loaded<T> | null>(null);
  // The oldest bar that was read for; it only moves back while the key stays.
  const [span, setSpan] = useState<{ key: string; oldest: number } | null>(null);
  if (key !== null && (span === null || span.key !== key || first < span.oldest)) {
    setSpan({ key, oldest: first });
  }
  const oldest = span !== null && span.key === key ? span.oldest : first;
  // The key names everything a read depends on; the newest function is used for it.
  const readRef = useRef(read);
  useEffect(() => {
    readRef.current = read;
  });
  // Counts every read of this indicator, so no two answers share a revision.
  const revisionRef = useRef(0);
  useEffect(() => {
    if (key === null) {
      return;
    }
    let cancelled = false;
    let previous: T | null = null;
    const load = async () => {
      try {
        const { data, perpetual, problem } = await readRef.current(previous, oldest);
        if (cancelled) {
          return;
        }
        previous = data;
        revisionRef.current++;
        setState({ key, data, perpetual, revision: revisionRef.current, problem: problem ?? (perpetual === "" ? "noPerpetual" : null) });
      } catch {
        if (!cancelled && previous === null) {
          // Data read for an earlier span of the same key is better than nothing.
          setState((current) => (current?.key === key && current.data !== null ? current : { key, data: null, perpetual: "", revision: revisionRef.current, problem: "unavailable" }));
        }
      }
    };
    void load();
    const timer = setInterval(() => void load(), LIQUIDITY_REFRESH_MS);
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  }, [key, oldest]);
  return state?.key === key ? state : null;
}

type Funding = { points: FundingPoint[]; estimate: FundingEstimate | null };

type Venues = { bars: VenuesBar[]; assets: string[] };

type Basis = { points: BasisPoint[]; periodSeconds: number };

type SpotPremium = { points: SpotPremiumPoint[]; binance: string };

type ChartContext = {
  symbol: string;
  interval: string;
  barSeconds: number;
  candles: readonly Candle[];
  /** The symbol's asset class; null while that is not known yet (its bars are loading). */
  assetClass: AssetClass | null;
  /** The pair's base asset, the unit of the open interest. */
  base: string;
  /** The pair's quote asset, the unit of the open interest's value. */
  quote: string;
};

/** The indicators with their derivatives data attached, or the reason they show nothing. */
export function useDerivatives(indicators: RenderedIndicator[], { symbol, interval, barSeconds, candles, assetClass, base, quote }: ChartContext): RenderedIndicator[] {
  const t = useTranslations("derivatives");
  const tIndicators = useTranslations("indicators");
  const format = useFormatter();
  const shown =(type: string) => indicators.some((indicator) => indicator.config.type === type && indicator.config.visible);
  // Crypto pairs and commodity contracts have a Binance perpetual (a commodity is its own); the other
  // venues, quarterly contracts and Coinbase are read for crypto pairs only.
  const perpetual = (assetClass === "crypto" || assetClass === "commodity") && candles.length > 0;
  const crypto = assetClass === "crypto" && candles.length > 0;
  const first = candles[0]?.time ?? 0;
  const { period, seconds: periodSeconds } = openInterestPeriod(barSeconds);
  const limit = openInterestLimit(candles, barSeconds, periodSeconds);
  const premiumOffered = barSeconds >= MIN_PREMIUM_BAR;

  const funding = usePolled<Funding>(shown(FUNDING) && perpetual ? symbol : null, first, async (previous, oldest) => {
    const from = previous?.points.at(-1)?.time ?? oldest;
    const answer = await apiRequest<FundingResponse>("GET", `${MARKET_PATH}/funding?${new URLSearchParams({ symbol, from: String(from) })}`);
    return { data: { points: mergeByTime(previous?.points ?? [], answer.points), estimate: answer.estimate }, perpetual: answer.perpetual };
  });
  const premium = usePolled<PremiumBar[]>(shown(PREMIUM) && perpetual && premiumOffered ? `${symbol}|${interval}` : null, first, async (previous, oldest) => {
    const from = previous?.at(-1)?.time ?? oldest;
    const answer = await apiRequest<PremiumResponse>("GET", `${MARKET_PATH}/premium?${new URLSearchParams({ symbol, interval, from: String(from) })}`);
    return { data: mergeByTime(previous ?? [], answer.bars), perpetual: answer.perpetual };
  });
  const interest = usePolled<OpenInterestPoint[]>(shown(OPEN_INTEREST) && perpetual ? `${symbol}|${period}` : null, first, async () => {
    const answer = await apiRequest<OpenInterestResponse>("GET", `${MARKET_PATH}/open-interest?${new URLSearchParams({ symbol, period, limit: String(limit) })}`);
    return { data: answer.points, perpetual: answer.perpetual };
  });

  const basis = usePolled<Basis>(shown(BASIS) && crypto ? `${symbol}|${interval}` : null, first, async (previous, oldest) => {
    const from = previous?.points.at(-1)?.time ?? oldest;
    const answer = await apiRequest<BasisResponse>("GET", `${MARKET_PATH}/basis?${new URLSearchParams({ symbol, interval, from: String(from) })}`);
    const data = { points: mergeByTime(previous?.points ?? [], answer.points), periodSeconds: answer.periodSeconds };
    return { data, perpetual: answer.pair, problem: answer.pair === "" ? "noQuarterly" : undefined };
  });
  const coinbase = usePolled<SpotPremium>(shown(COINBASE_PREMIUM) && crypto && premiumOffered ? `${symbol}|${interval}` : null, first, async (previous, oldest) => {
    const from = previous?.points.at(-1)?.time ?? oldest;
    const answer = await apiRequest<SpotPremiumResponse>("GET", `${MARKET_PATH}/coinbase-premium?${new URLSearchParams({ symbol, interval, from: String(from) })}`);
    const data = { points: mergeByTime(previous?.points ?? [], answer.points), binance: answer.binance };
    return { data, perpetual: answer.product, problem: answer.product === "" ? "noCoinbase" : undefined };
  });
  const allVenues = shown(OPEN_INTEREST_ALL) || shown(OPEN_INTEREST_CHANGE) || shown(FUNDING_ALL) || shown(OIWAP);
  const venues = usePolled<Venues>(allVenues && crypto ? `${symbol}|${interval}` : null, first, async (previous, oldest) => {
    const from = previous?.bars.at(-1)?.time ?? oldest;
    const answer = await apiRequest<VenuesResponse>("GET", `${MARKET_PATH}/derivatives?${new URLSearchParams({ symbol, interval, from: String(from) })}`);
    const bars = mergeByTime(previous?.bars ?? [], answer.bars);
    let problem: Problem | undefined;
    if (!answer.recorded) {
      problem = answer.assets.length > 0 ? "notRecorded" : "nothingRecorded";
    } else if (bars.length === 0) {
      problem = "noRecordingYet";
    }
    return { data: { bars, assets: answer.assets }, perpetual: answer.asset, problem };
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

  const basisValues = useMemo(
    () => (basis?.data ? basisPerBar(basis.data.points, candles, barSeconds, basis.data.periodSeconds) : null),
    [basis, candles, barSeconds],
  );
  const coinbaseValues = useMemo(() => (coinbase?.data ? coinbasePremiumPerBar(coinbase.data.points, candles) : null), [coinbase, candles]);
  const venueRows = useMemo(() => (venues?.data ? venuesPerBar(venues.data.bars, candles) : null), [venues, candles]);

  return useMemo(() => {
    const explain = (problem: Problem): string => {
      switch (problem) {
        case "noPerpetual":
          return t("noPerpetual", { symbol });
        case "noQuarterly":
          return t("noQuarterly", { symbol });
        case "noCoinbase":
          return t("noCoinbase", { base });
        case "notRecorded":
          return t("notRecorded", { asset: base, assets: venues?.data?.assets.join(", ") ?? "" });
        default:
          return t(problem);
      }
    };
    const yearly = (indicator: RenderedIndicator) => indicator.config.inputs.rate === "year";
    const inQuote = (indicator: RenderedIndicator) => indicator.config.inputs.unit === "quote" && quote !== "";
    const unitOf = (indicator: RenderedIndicator) => (inQuote(indicator) ? quote : base);
    /** Amounts in the base asset as the indicator shows them: unchanged, or their value at each bar's close. */
    const amounts = (indicator: RenderedIndicator, values: readonly number[]): number[] =>
      inQuote(indicator) ? values.map((value, i) => value * (candles[i]?.close ?? NaN)) : [...values];
    const signColors = (indicator: RenderedIndicator, values: readonly number[]) => {
      const positive = indicator.config.plots.value?.color ?? COLORS.up;
      return values.map((value) => (Number.isNaN(value) ? undefined : value >= 0 ? positive : COLORS.down));
    };
    /** The open interest of all venues and of each one, its change, their funding weighted by open interest, or the price weighted by its changes. */
    const attachVenues = (indicator: RenderedIndicator): RenderedIndicator => {
      if (!venues) {
        return indicator;
      }
      if (venues.problem || !venueRows) {
        return { ...indicator, error: explain(venues.problem ?? "unavailable") };
      }
      const revision = String(venues.revision);
      const venueCount = (row: VenuesBar | null) => Object.keys(row?.venues ?? {}).length;
      const count = venueCount(venueRows.findLast((row) => row !== null) ?? null);
      // A venue that drops out lowers the sum; the legend names it instead of only counting fewer.
      const missing = missingVenues(venueRows);
      const missingNote = missing.length > 0 ? t("missing", { count: missing.length, venues: format.list(missing.map((venue) => tIndicators(`plots.${venue}`))) }) : "";
      const withMissing = (...notes: string[]) => [...notes, missingNote].filter(Boolean).join(" ");
      if (indicator.config.type === FUNDING_ALL) {
        const scale = yearly(indicator) ? 100 * FUNDINGS_PER_YEAR : 100;
        const value = venueRows.map((row) => (row?.funding == null ? NaN : row.funding * scale));
        const note = withMissing(t("weighted", { count }), yearly(indicator) ? t("annualized") : "");
        return { ...indicator, output: { plots: { value }, colors: { value: signColors(indicator, value) }, revision }, note };
      }
      if (indicator.config.type === OPEN_INTEREST_CHANGE) {
        const value = amounts(indicator, openInterestChanges(venueRows));
        return { ...indicator, output: { plots: { value }, colors: { value: signColors(indicator, value) }, revision }, note: withMissing(t("perBar", { unit: unitOf(indicator) })) };
      }
      if (indicator.config.type === OIWAP) {
        const value = openInterestWeightedPrices(venueRows, candles, Number(indicator.config.inputs.length));
        return { ...indicator, output: { plots: { value }, revision }, note: withMissing() || undefined };
      }
      const plots: Record<string, number[]> = { total: amounts(indicator, venueRows.map((row) => row?.openInterest ?? NaN)) };
      for (const venue of VENUES) {
        plots[venue] = amounts(indicator, venueRows.map((row) => row?.venues[venue] ?? NaN));
      }
      const notes = [t("allVenues", { base: unitOf(indicator), count })];
      // Venues without a history join with the installation, which looks like a jump of the sum.
      const complete = venueRows.find((row) => row !== null && venueCount(row) >= count);
      if (missingNote) {
        notes.push(missingNote);
      } else if (complete && complete !== venueRows.find((row) => row !== null)) {
        notes.push(t("completeSince", { since: format.dateTime(new Date(complete.time * 1000), { dateStyle: "medium", timeStyle: "short" }) }));
      }
      return { ...indicator, output: { plots, revision }, note: notes.join(" ") };
    };
    /** `note` replaces the remark about the perpetual the data comes from. */
    const attach = (
      indicator: RenderedIndicator,
      state: Loaded<unknown> | null,
      values: number[] | null,
      colors?: (value: number) => string | undefined,
      note?: string,
    ): RenderedIndicator => {
      if (!state) {
        return indicator;
      }
      if (state.problem) {
        return { ...indicator, error: explain(state.problem) };
      }
      const output: IndicatorOutput = { plots: { value: values ?? [] }, revision: String(state.revision) };
      if (colors && values) {
        output.colors = { value: values.map((value) => (Number.isNaN(value) ? undefined : colors(value))) };
      }
      const notes: string[] = note ? [note] : [];
      if (note === undefined && state.perpetual !== symbol) {
        notes.push(t("fromPerpetual", { perpetual: state.perpetual }));
      }
      if (indicator.config.type === OPEN_INTEREST) {
        notes.push(t("inBase", { base: unitOf(indicator) }));
      }
      if (yearly(indicator)) {
        notes.push(t("annualized"));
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
      if (assetClass === "stock" || (assetClass === "commodity" && CRYPTO_ONLY.has(type))) {
        return { ...indicator, output: { plots: {} }, error: t("cryptoOnly") };
      }
      switch (type) {
        case FUNDING: {
          const positive = indicator.config.plots.value?.color ?? COLORS.up;
          const values = fundingValues && yearly(indicator) ? fundingValues.map((value) => value * FUNDINGS_PER_YEAR) : fundingValues;
          return attach(indicator, funding, values, (value) => (value >= 0 ? positive : COLORS.down));
        }
        case PREMIUM:
          return premiumOffered ? attach(indicator, premium, premiumValues) : { ...indicator, error: t("noSecondBars") };
        case OPEN_INTEREST:
          return attach(indicator, interest, interestValues && amounts(indicator, interestValues));
        case BASIS: {
          const smoothing = Number(indicator.config.inputs.smoothing);
          const values = basisValues && smoothing > 1 ? smoothed(basisValues, smoothing) : basisValues;
          // The remarks say only what the name does not: another pair's contract, other markets.
          return attach(indicator, basis, values, undefined, basis && basis.perpetual !== symbol ? t("quarterly", { pair: basis.perpetual }) : "");
        }
        case COINBASE_PREMIUM: {
          if (!premiumOffered) {
            return { ...indicator, error: t("noSecondBars") };
          }
          const positive = indicator.config.plots.value?.color ?? COLORS.up;
          const binance = coinbase?.data?.binance ?? "";
          const against = binance !== "" && binance !== symbol ? t("coinbaseAgainst", { product: coinbase?.perpetual ?? "", binance }) : "";
          return attach(indicator, coinbase, coinbaseValues, (value) => (value >= 0 ? positive : COLORS.down), against);
        }
        case OPEN_INTEREST_ALL:
        case OPEN_INTEREST_CHANGE:
        case FUNDING_ALL:
        case OIWAP:
          return attachVenues(indicator);
        default:
          return indicator;
      }
    });
  }, [indicators, assetClass, candles, funding, fundingValues, premium, premiumValues, premiumOffered, interest, interestValues, basis, basisValues, coinbase, coinbaseValues, venues, venueRows, symbol, base, quote, t, tIndicators, format]);
}
