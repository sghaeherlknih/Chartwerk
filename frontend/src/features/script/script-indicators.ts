/**
 * Turns scripts applied to a chart pane into indicators the chart and legend already know how to
 * draw: one line per plot, on the price chart or in a pane of their own.
 */
import type { Candle } from "@/features/chart/types";
import type { IndicatorDefinition, PlotStyleConfig, RenderedIndicator } from "@/features/indicators/types";
import { executeScript } from "./interpreter";
import { ScriptError } from "./language";
import type { Script } from "./scripts-provider";

/** A script applied to a pane, as stored in the chart settings. */
export type AppliedScript = { id: string; visible: boolean };

export const SCRIPT_INDICATOR_PREFIX = "script-";
export const MAX_APPLIED_SCRIPTS = 10;

/** Formats a ScriptError for display; `translate` maps the code and detail to a message. */
export type ErrorFormatter = (error: ScriptError) => string;

export function scriptIndicators(applied: readonly AppliedScript[], scripts: readonly Script[], candles: readonly Candle[], formatError: ErrorFormatter): RenderedIndicator[] {
  return applied.flatMap((entry) => {
    const script = scripts.find((candidate) => candidate.id === entry.id);
    if (!script) return [];
    const id = `${SCRIPT_INDICATOR_PREFIX}${script.id}`;
    try {
      const result = executeScript(script.source, candles);
      const keys = result.plots.map((_, index) => `p${index}`);
      const definition: IndicatorDefinition = {
        type: "script",
        category: "trend",
        placement: result.pane ? "pane" : "overlay",
        inputs: [],
        plots: result.plots.map((plot, index) => ({ key: keys[index], style: "line", color: plot.color, width: 2 })),
        format: result.pane ? "number" : "price",
        compute: () => ({ plots: {} }),
      };
      const plots: Record<string, PlotStyleConfig> = Object.fromEntries(result.plots.map((plot, index) => [keys[index], { color: plot.color, width: 2 }]));
      return [
        {
          config: { id, type: "script", inputs: {}, plots, visible: entry.visible },
          definition,
          output: { plots: Object.fromEntries(result.plots.map((plot, index) => [keys[index], plot.values])) },
          label: script.name,
        },
      ];
    } catch (error) {
      const message = error instanceof ScriptError ? formatError(error) : String(error);
      return [
        {
          config: { id, type: "script", inputs: {}, plots: {}, visible: entry.visible },
          definition: { type: "script", category: "trend", placement: "overlay", inputs: [], plots: [], format: "price", compute: () => ({ plots: {} }) },
          output: { plots: {} },
          label: script.name,
          error: message,
        },
      ];
    }
  });
}
