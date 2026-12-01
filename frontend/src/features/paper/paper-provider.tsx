"use client";

/**
 * The signed-in user's paper trading account for the whole app: balance, positions, open orders,
 * the fill history and live notifications of executions done by the backend (limit, stop,
 * take-profit, stop-loss), shown as toasts.
 */
import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { apiRequest } from "@/lib/api";
import type { OrderInput, PaperFill, PaperNotification, PaperOrder, PaperPosition, PaperSnapshot } from "./types";

const PATH = "/api/v1/paper";
const MAX_TOASTS = 4;

export type PaperToast = { id: string; notification: PaperNotification };

export type PaperApi = {
  snapshot: PaperSnapshot | null;
  fills: PaperFill[];
  toasts: PaperToast[];
  dismissToast: (id: string) => void;
  placeOrder: (input: OrderInput) => Promise<{ order: PaperOrder; fill: PaperFill | null }>;
  cancelOrder: (id: string) => Promise<void>;
  closePosition: (symbol: string) => Promise<void>;
  setBrackets: (symbol: string, takeProfit: number | null, stopLoss: number | null) => Promise<PaperPosition>;
  reset: (startingBalance: number) => Promise<void>;
  /** Loads the fill history again (the panel calls it when the history is shown). */
  reloadFills: () => Promise<void>;
};

const PaperContext = createContext<PaperApi | null>(null);

/** The paper account; must be used below PaperProvider. */
export function usePaper(): PaperApi {
  const api = useContext(PaperContext);
  if (!api) {
    throw new Error("usePaper must be used inside PaperProvider");
  }
  return api;
}

/** Like usePaper, but null where no provider is mounted. */
export function useOptionalPaper(): PaperApi | null {
  return useContext(PaperContext);
}

function fetchSnapshot() {
  return apiRequest<PaperSnapshot>("GET", `${PATH}/account`);
}

function fetchFills() {
  return apiRequest<{ items: PaperFill[] }>("GET", `${PATH}/history?limit=200`).then((response) => response.items);
}

export function PaperProvider({ children }: { children: ReactNode }) {
  const [snapshot, setSnapshot] = useState<PaperSnapshot | null>(null);
  const [fills, setFills] = useState<PaperFill[]>([]);
  const [toasts, setToasts] = useState<PaperToast[]>([]);

  const reloadSnapshot = useCallback(
    () =>
      fetchSnapshot().then(setSnapshot, (error: unknown) => {
        console.warn("Paper account could not be loaded", error);
      }),
    [],
  );
  const reloadFills = useCallback(
    () =>
      fetchFills().then(setFills, (error: unknown) => {
        console.warn("Paper history could not be loaded", error);
      }),
    [],
  );

  useEffect(() => {
    let cancelled = false;
    const refresh = () => {
      fetchSnapshot().then(
        (next) => {
          if (!cancelled) setSnapshot(next);
        },
        (error: unknown) => console.warn("Paper account could not be loaded", error),
      );
      fetchFills().then(
        (next) => {
          if (!cancelled) setFills(next);
        },
        (error: unknown) => console.warn("Paper history could not be loaded", error),
      );
    };
    refresh();
    let opens = 0;
    const source = new EventSource(`${PATH}/stream`);
    source.addEventListener("open", () => {
      opens += 1;
      if (opens > 1) refresh();
    });
    source.addEventListener("paper", (message) => {
      const notification = JSON.parse((message as MessageEvent<string>).data) as PaperNotification;
      const id = notification.fill?.id ?? notification.order?.id ?? String(Date.now());
      setToasts((current) => [...current, { id, notification }].slice(-MAX_TOASTS));
      refresh();
    });
    return () => {
      cancelled = true;
      source.close();
    };
  }, []);

  const dismissToast = useCallback((id: string) => setToasts((current) => current.filter((toast) => toast.id !== id)), []);

  const placeOrder = useCallback(
    async (input: OrderInput) => {
      try {
        return await apiRequest<{ order: PaperOrder; fill: PaperFill | null }>("POST", `${PATH}/orders`, input);
      } finally {
        // Rejected orders change the history, filled ones the account: reload either way.
        void reloadSnapshot();
        void reloadFills();
      }
    },
    [reloadSnapshot, reloadFills],
  );

  const cancelOrder = useCallback(
    async (id: string) => {
      await apiRequest("DELETE", `${PATH}/orders/${encodeURIComponent(id)}`);
      await reloadSnapshot();
    },
    [reloadSnapshot],
  );

  const closePosition = useCallback(
    async (symbol: string) => {
      await apiRequest("POST", `${PATH}/positions/${encodeURIComponent(symbol)}/close`);
      await Promise.all([reloadSnapshot(), reloadFills()]);
    },
    [reloadSnapshot, reloadFills],
  );

  const setBrackets = useCallback(
    async (symbol: string, takeProfit: number | null, stopLoss: number | null) => {
      const position = await apiRequest<PaperPosition>("PUT", `${PATH}/positions/${encodeURIComponent(symbol)}/brackets`, { takeProfit, stopLoss });
      setSnapshot((current) => (current ? { ...current, positions: current.positions.map((entry) => (entry.symbol === symbol ? position : entry)) } : current));
      return position;
    },
    [],
  );

  const reset = useCallback(
    async (startingBalance: number) => {
      await apiRequest("POST", `${PATH}/reset`, { startingBalance });
      await Promise.all([reloadSnapshot(), reloadFills()]);
    },
    [reloadSnapshot, reloadFills],
  );

  const api = useMemo<PaperApi>(
    () => ({ snapshot, fills, toasts, dismissToast, placeOrder, cancelOrder, closePosition, setBrackets, reset, reloadFills }),
    [snapshot, fills, toasts, dismissToast, placeOrder, cancelOrder, closePosition, setBrackets, reset, reloadFills],
  );
  return <PaperContext.Provider value={api}>{children}</PaperContext.Provider>;
}
