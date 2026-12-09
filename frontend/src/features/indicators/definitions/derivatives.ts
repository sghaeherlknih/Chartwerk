/**
 * Data of the perpetual futures that stand for a crypto pair, each in its own pane: funding rate,
 * premium over the index and open interest. Their data comes from the backend (features/derivatives),
 * not from the bars, so compute returns nothing until it arrived.
 */
import type { IndicatorDefinition } from "../types";
import { COLORS } from "./shared";

export const derivativesIndicators: IndicatorDefinition[] = [
  {
    type: "funding",
    category: "derivatives",
    placement: "pane",
    format: "percent",
    inputs: [],
    plots: [{ key: "value", style: "histogram", color: COLORS.up }],
    levels: [0],
    compute: () => ({ plots: {} }),
  },
  {
    type: "premium",
    category: "derivatives",
    placement: "pane",
    format: "percent",
    inputs: [],
    plots: [{ key: "value", style: "line", color: COLORS.violet, width: 2 }],
    levels: [0],
    compute: () => ({ plots: {} }),
  },
  {
    type: "openInterest",
    category: "derivatives",
    placement: "pane",
    format: "volume",
    inputs: [],
    plots: [{ key: "value", style: "line", color: COLORS.sky, width: 2 }],
    compute: () => ({ plots: {} }),
  },
];
