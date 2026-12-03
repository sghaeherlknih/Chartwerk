"use client";

/**
 * Loads the owner's purchases from the backend while a chart shows BTCEUR or BTCUSD, and again
 * every minute. A 404 means the bridge to BTCTracker is off or the account may not see it: the
 * chart then shows nothing and stops asking until it shows another BTC pair. Nothing is kept in
 * browser storage.
 */
import { useEffect, useState } from "react";
import { ApiError, apiRequest } from "@/lib/api";
import type { Lot, LotsResponse } from "./portfolio";

export const PORTFOLIO_REFRESH_MS = 60_000;
const LOTS_PATH = "/api/v1/portfolio/lots";

export type PortfolioState =
  /** The chart shows no BTC pair, or the bridge is off for this account. */
  | { status: "off" }
  | { status: "loading" }
  | { status: "ready"; lots: Lot[]; fetchedAt: string; stale: boolean }
  | { status: "error" };

/** The purchases for a chart; enabled while it shows a pair that displays them. */
export function usePortfolio(enabled: boolean): PortfolioState {
  const [state, setState] = useState<PortfolioState>({ status: "loading" });
  useEffect(() => {
    if (!enabled) {
      return;
    }
    let cancelled = false;
    // Set by a 404: this account sees no purchases, so the refreshes stop asking.
    let refused = false;
    const load = async () => {
      if (refused) return;
      try {
        const answer = await apiRequest<LotsResponse>("GET", LOTS_PATH);
        if (!cancelled) setState({ status: "ready", lots: answer.lots, fetchedAt: answer.fetchedAt, stale: answer.stale });
      } catch (error) {
        if (cancelled) return;
        if (error instanceof ApiError && error.status === 404) {
          refused = true;
          setState({ status: "off" });
          return;
        }
        // A failed refresh keeps the purchases shown so far.
        setState((current) => (current.status === "ready" ? current : { status: "error" }));
      }
    };
    void load();
    const timer = setInterval(() => void load(), PORTFOLIO_REFRESH_MS);
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  }, [enabled]);
  return enabled ? state : { status: "off" };
}
