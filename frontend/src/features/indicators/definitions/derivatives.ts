/**
 * Data of the perpetual futures that stand for a crypto pair, each in its own pane: funding rate,
 * premium over the index and open interest of the Binance perpetual, the basis of its quarterly
 * contract, the Coinbase premium, and open interest, its change and funding of all recorded venues
 * together, and on the price chart the price weighted by the open interest's changes (OIWAP). Open
 * interest can be shown in the base asset or as its value in the quote currency, funding per eight
 * hours or scaled to a year, the basis smoothed. Their data comes from the backend
 * (features/derivatives), not from the bars, so compute returns nothing until it arrived.
 */
import type { IndicatorDefinition } from "../types";
import { choiceInput, COLORS, lengthInput } from "./shared";

/** Open interest in units of the base asset, or as its value at each bar's close. */
const UNIT = choiceInput("unit", ["base", "quote"]);

export const derivativesIndicators: IndicatorDefinition[] = [
  {
    type: "funding",
    category: "derivatives",
    placement: "pane",
    format: "percent",
    inputs: [choiceInput("rate", ["8h", "year"])],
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
    inputs: [UNIT],
    plots: [{ key: "value", style: "line", color: COLORS.sky, width: 2 }],
    compute: () => ({ plots: {} }),
  },
  {
    type: "basis",
    category: "derivatives",
    placement: "pane",
    format: "percent",
    // The annualised basis jumps near expiry; the mean of the last bars calms it (1: as read).
    inputs: [lengthInput("smoothing", 1, 1, 200)],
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
    inputs: [UNIT],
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
    type: "openInterestChange",
    category: "derivatives",
    placement: "pane",
    format: "volume",
    inputs: [UNIT],
    plots: [{ key: "value", style: "histogram", color: COLORS.up }],
    levels: [0],
    compute: () => ({ plots: {} }),
  },
  {
    type: "fundingAll",
    category: "derivatives",
    placement: "pane",
    format: "percent",
    inputs: [choiceInput("rate", ["8h", "year"])],
    plots: [{ key: "value", style: "histogram", color: COLORS.up }],
    levels: [0],
    compute: () => ({ plots: {} }),
  },
  {
    type: "oiwap",
    category: "derivatives",
    placement: "overlay",
    format: "price",
    inputs: [lengthInput("length", 30)],
    plots: [{ key: "value", style: "line", color: COLORS.teal, width: 2 }],
    compute: () => ({ plots: {} }),
  },
];
