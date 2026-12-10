/**
 * Data of the perpetual futures that stand for a crypto pair, each in its own pane: funding rate,
 * premium over the index and open interest of the Binance perpetual, the basis of its quarterly
 * contract, the Coinbase premium, and open interest and funding of all recorded venues together.
 * Their data comes from the backend (features/derivatives), not from the bars, so compute returns
 * nothing until it arrived.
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
  {
    type: "basis",
    category: "derivatives",
    placement: "pane",
    format: "percent",
    inputs: [],
    plots: [{ key: "value", style: "line", color: COLORS.orange, width: 2 }],
    levels: [0],
    compute: () => ({ plots: {} }),
  },
  {
    type: "coinbasePremium",
    category: "derivatives",
    placement: "pane",
    format: "percent",
    inputs: [],
    plots: [{ key: "value", style: "histogram", color: COLORS.up }],
    levels: [0],
    compute: () => ({ plots: {} }),
  },
  {
    type: "openInterestAll",
    category: "derivatives",
    placement: "pane",
    format: "volume",
    inputs: [],
    plots: [
      { key: "total", style: "line", color: COLORS.sky, width: 2 },
      { key: "binance", style: "line", color: COLORS.amber },
      { key: "bybit", style: "line", color: COLORS.orange },
      { key: "okx", style: "line", color: COLORS.lime },
      { key: "hyperliquid", style: "line", color: COLORS.teal },
      { key: "deribit", style: "line", color: COLORS.violet },
    ],
    compute: () => ({ plots: {} }),
  },
  {
    type: "fundingAll",
    category: "derivatives",
    placement: "pane",
    format: "percent",
    inputs: [],
    plots: [{ key: "value", style: "histogram", color: COLORS.up }],
    levels: [0],
    compute: () => ({ plots: {} }),
  },
];
