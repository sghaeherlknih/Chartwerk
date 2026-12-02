"use client";

/**
 * Undo and redo for the indicators and scripts shown on one chart pane: adding, removing, hiding
 * and changing settings. Each change remembers its list before and after; undo puts the list back
 * as it was. The entries share the undo clock with the drawings (undo.ts).
 */
import { useCallback, useMemo, useState } from "react";
import type { IndicatorConfig } from "@/features/indicators/types";
import type { AppliedScript } from "@/features/script/script-indicators";
import type { ChartPreferences, PreferencesPatch } from "./preferences";
import { nextUndoSeq, type UndoSource } from "./undo";

/** Upper bound of remembered undo steps. */
const MAX_HISTORY = 100;

type Lists = { indicators: IndicatorConfig[]; scripts: AppliedScript[] };
type ListName = keyof Lists;
type Entry = { [K in ListName]: { list: K; before: Lists[K]; after: Lists[K]; seq: number } }[ListName];
type History = { undo: Entry[]; redo: Entry[]; fresh: number };

export type IndicatorHistory = UndoSource & {
  /**
   * Changes one list, starting from its latest stored value. Returning the same array leaves the
   * list as it is and adds no undo step.
   */
  change: <K extends ListName>(list: K, compute: (current: Lists[K]) => Lists[K]) => void;
};

/**
 * `update` changes the pane's settings; it runs a function patch once and at once
 * (useChartPreferences), which is where a change is recorded.
 */
export function useIndicatorHistory(update: (patch: PreferencesPatch) => void): IndicatorHistory {
  const [history, setHistory] = useState<History>({ undo: [], redo: [], fresh: 0 });

  const change = useCallback(
    <K extends ListName>(list: K, compute: (current: Lists[K]) => Lists[K]) =>
      update((current) => {
        const before = current[list] as Lists[K];
        const after = compute(before);
        if (after === before) {
          return {};
        }
        const seq = nextUndoSeq();
        const entry = { list, before, after, seq } as Entry;
        setHistory((previous) => ({ undo: [...previous.undo, entry].slice(-MAX_HISTORY), redo: [], fresh: seq }));
        return { [list]: after } as Partial<ChartPreferences>;
      }),
    [update],
  );

  const undo = useCallback(() => {
    const entry = history.undo.at(-1);
    if (!entry) return;
    update({ [entry.list]: entry.before } as Partial<ChartPreferences>);
    setHistory({ undo: history.undo.slice(0, -1), redo: [...history.redo, { ...entry, seq: nextUndoSeq() }], fresh: history.fresh });
  }, [history, update]);

  const redo = useCallback(() => {
    const entry = history.redo.at(-1);
    if (!entry) return;
    update({ [entry.list]: entry.after } as Partial<ChartPreferences>);
    setHistory({ undo: [...history.undo, { ...entry, seq: nextUndoSeq() }], redo: history.redo.slice(0, -1), fresh: history.fresh });
  }, [history, update]);

  return useMemo(
    () => ({
      change,
      undo,
      redo,
      undoSeq: history.undo.at(-1)?.seq ?? 0,
      redoSeq: history.redo.at(-1)?.seq ?? 0,
      freshSeq: history.fresh,
    }),
    [change, undo, redo, history],
  );
}
