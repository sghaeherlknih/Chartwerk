import { act, renderHook } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { ChartPreferences, PreferencesPatch } from "@/features/chart/preferences";
import { useIndicatorHistory } from "@/features/chart/use-indicator-history";
import type { IndicatorConfig } from "@/features/indicators/types";

const rsi = { id: "rsi-1", type: "rsi", inputs: { length: 14 }, visible: true } as unknown as IndicatorConfig;
const ema = { id: "ema-1", type: "ema", inputs: { length: 20 }, visible: true } as unknown as IndicatorConfig;

/** A settings store like useChartPreferences: a function patch sees the latest values. */
function store() {
  let current = { indicators: [], scripts: [] } as unknown as ChartPreferences;
  const update = (patch: PreferencesPatch) => {
    current = { ...current, ...(typeof patch === "function" ? patch(current) : patch) };
  };
  return { update, get: () => current };
}

describe("useIndicatorHistory", () => {
  it("undoes and redoes adding, changing and removing indicators", () => {
    const settings = store();
    const { result } = renderHook(() => useIndicatorHistory(settings.update));

    act(() => result.current.change("indicators", (list) => [...list, rsi]));
    act(() => result.current.change("indicators", (list) => [...list, ema]));
    act(() => result.current.change("indicators", (list) => list.map((c) => (c.id === "rsi-1" ? { ...c, visible: false } : c))));
    expect(settings.get().indicators.map((c) => `${c.id}:${c.visible}`)).toEqual(["rsi-1:false", "ema-1:true"]);

    act(() => result.current.undo());
    expect(settings.get().indicators.map((c) => `${c.id}:${c.visible}`)).toEqual(["rsi-1:true", "ema-1:true"]);
    act(() => result.current.undo());
    expect(settings.get().indicators.map((c) => c.id)).toEqual(["rsi-1"]);
    expect(result.current.redoSeq).toBeGreaterThan(result.current.undoSeq);

    act(() => result.current.redo());
    expect(settings.get().indicators.map((c) => c.id)).toEqual(["rsi-1", "ema-1"]);

    // A new change drops what is left to redo.
    act(() => result.current.change("indicators", (list) => list.filter((c) => c.id !== "ema-1")));
    expect(result.current.redoSeq).toBe(0);
    expect(result.current.freshSeq).toBe(result.current.undoSeq);
  });

  it("covers the applied scripts as well", () => {
    const settings = store();
    const { result } = renderHook(() => useIndicatorHistory(settings.update));
    const id = "0a0a0a0a-0a0a-4a0a-8a0a-0a0a0a0a0a0a";

    act(() => result.current.change("scripts", (list) => [...list, { id, visible: true }]));
    act(() => result.current.undo());

    expect(settings.get().scripts).toEqual([]);
  });

  it("adds no step when nothing changes", () => {
    const settings = store();
    const { result } = renderHook(() => useIndicatorHistory(settings.update));

    act(() => result.current.change("indicators", (list) => list));

    expect(result.current.undoSeq).toBe(0);
    expect(result.current.freshSeq).toBe(0);
  });
});
