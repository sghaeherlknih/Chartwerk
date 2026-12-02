"use client";

/**
 * The signed-in user's drawings on one symbol: loaded from and saved to the backend, with undo and
 * redo (on the chart pane's shared undo clock, undo.ts). Every change is applied on screen at once
 * and sent to the server in the background.
 * Writes go out one after another, so the server sees them in the order they were made (a quick
 * "draw, undo" must not end with the drawing recreated because the PUT overtook the DELETE).
 */
import { useCallback, useEffect, useRef, useState } from "react";
import { nextUndoSeq, type UndoSource } from "@/features/chart/undo";
import { apiRequest } from "@/lib/api";
import { sanitizeDrawing } from "./model";
import type { Drawing } from "./types";

const DRAWINGS_PATH = "/api/v1/drawings";

/** Upper bound of remembered undo steps. */
const MAX_HISTORY = 100;

/** One undoable change: the drawing before and after (null = did not exist). */
type Change = { before: Drawing | null; after: Drawing | null };
/** A change in the undo or redo list with its number on the undo clock. */
type Entry = Change & { seq: number };
type History = { symbol: string; undo: Entry[]; redo: Entry[]; fresh: number };

export type DrawingsApi = UndoSource & {
  drawings: Drawing[];
  loading: boolean;
  /** Error of the last failed load or save, cleared by the next success. */
  error: unknown;
  /** Adds a new drawing or replaces one with the same id. */
  save: (drawing: Drawing) => void;
  remove: (id: string) => void;
  /** Deletes every drawing of the symbol (not undoable). */
  clearAll: () => void;
  canUndo: boolean;
  canRedo: boolean;
};

type State = { symbol: string; items: Drawing[]; error: unknown };

export function useDrawings(symbol: string): DrawingsApi {
  const [state, setState] = useState<State>({ symbol: "", items: [], error: null });
  const [history, setHistory] = useState<History>({ symbol: "", undo: [], redo: [], fresh: 0 });
  const itemsRef = useRef<Drawing[]>([]);
  const queueRef = useRef<Promise<unknown>>(Promise.resolve());

  /** Runs a write after all earlier ones; a failure is shown but does not block later writes. */
  const enqueue = useCallback((write: () => Promise<unknown>, failure: string) => {
    const owner = symbol;
    queueRef.current = queueRef.current.then(write).catch((error: unknown) => {
      console.warn(failure, error);
      setState((previous) => (previous.symbol === owner ? { ...previous, error } : previous));
    });
  }, [symbol]);

  useEffect(() => {
    let cancelled = false;
    apiRequest<{ items: unknown[] }>("GET", `${DRAWINGS_PATH}?${new URLSearchParams({ symbol }).toString()}`).then(
      (response) => {
        if (cancelled) return;
        const raw = Array.isArray(response?.items) ? response.items : [];
        const items = raw.flatMap((entry) => {
          const drawing = sanitizeDrawing(entry);
          return drawing ? [drawing] : [];
        });
        itemsRef.current = items;
        setState({ symbol, items, error: null });
        setHistory((previous) => ({ symbol, undo: [], redo: [], fresh: previous.fresh }));
      },
      (error: unknown) => {
        if (!cancelled) {
          itemsRef.current = [];
          setState({ symbol, items: [], error });
        }
      },
    );
    return () => {
      cancelled = true;
    };
  }, [symbol]);

  const current = state.symbol === symbol ? state : { symbol, items: [], error: null };

  /** Applies a change locally and on the server. */
  const apply = useCallback(
    (change: Change) => {
      const next = change.after
        ? itemsRef.current.some((d) => d.id === change.after!.id)
          ? itemsRef.current.map((d) => (d.id === change.after!.id ? change.after! : d))
          : [...itemsRef.current, change.after]
        : itemsRef.current.filter((d) => d.id !== change.before?.id);
      itemsRef.current = next;
      setState({ symbol, items: next, error: null });
      const { after, before } = change;
      enqueue(
        () =>
          after
            ? apiRequest("PUT", `${DRAWINGS_PATH}/${encodeURIComponent(after.id)}`, after)
            : apiRequest("DELETE", `${DRAWINGS_PATH}/${encodeURIComponent(before!.id)}`),
        "Drawing could not be saved",
      );
    },
    [enqueue, symbol],
  );

  const record = useCallback(
    (change: Change) => {
      apply(change);
      const seq = nextUndoSeq();
      setHistory((previous) => ({
        symbol,
        undo: [...(previous.symbol === symbol ? previous.undo : []), { ...change, seq }].slice(-MAX_HISTORY),
        redo: [],
        fresh: seq,
      }));
    },
    [apply, symbol],
  );

  const save = useCallback(
    (drawing: Drawing) => record({ before: itemsRef.current.find((d) => d.id === drawing.id) ?? null, after: drawing }),
    [record],
  );

  const remove = useCallback(
    (id: string) => {
      const before = itemsRef.current.find((d) => d.id === id);
      if (before) {
        record({ before, after: null });
      }
    },
    [record],
  );

  const undo = useCallback(() => {
    const change = history.symbol === symbol ? history.undo.at(-1) : undefined;
    if (!change) return;
    apply({ before: change.after, after: change.before });
    setHistory({ symbol, undo: history.undo.slice(0, -1), redo: [...history.redo, { ...change, seq: nextUndoSeq() }], fresh: history.fresh });
  }, [apply, history, symbol]);

  const redo = useCallback(() => {
    const change = history.symbol === symbol ? history.redo.at(-1) : undefined;
    if (!change) return;
    apply(change);
    setHistory({ symbol, undo: [...history.undo, { ...change, seq: nextUndoSeq() }], redo: history.redo.slice(0, -1), fresh: history.fresh });
  }, [apply, history, symbol]);

  const clearAll = useCallback(() => {
    itemsRef.current = [];
    setState({ symbol, items: [], error: null });
    // A new change, though not undoable: what was undone before it cannot be redone either.
    setHistory({ symbol, undo: [], redo: [], fresh: nextUndoSeq() });
    enqueue(() => apiRequest("DELETE", `${DRAWINGS_PATH}?${new URLSearchParams({ symbol }).toString()}`), "Drawings could not be deleted");
  }, [enqueue, symbol]);

  const ownHistory = history.symbol === symbol ? history : { undo: [], redo: [] };
  return {
    drawings: current.items,
    loading: state.symbol !== symbol,
    error: current.error,
    save,
    remove,
    clearAll,
    undo,
    redo,
    canUndo: ownHistory.undo.length > 0,
    canRedo: ownHistory.redo.length > 0,
    undoSeq: ownHistory.undo.at(-1)?.seq ?? 0,
    redoSeq: ownHistory.redo.at(-1)?.seq ?? 0,
    freshSeq: history.fresh,
  };
}
