/**
 * Liquidity heatmaps drawn behind the candles: the estimated liquidation levels of the pair's
 * perpetual futures and the recorded order book. Their data comes from the backend
 * (features/liquidity), not from the bars, so compute returns nothing; the heatmap layer draws them.
 */
import { MAX_LOOKBACK_DAYS } from "@/features/liquidity/liquidation-model";
import type { IndicatorDefinition } from "../types";
import { COLORS } from "./shared";

const contrast = { key: "contrast", kind: "float", default: 1.5, min: 0.5, max: 5, step: 0.5 } as const;

export const liquidityIndicators: IndicatorDefinition[] = [
  {
    type: "liqHeatmap",
    category: "liquidity",
    placement: "overlay",
    render: "heatmap",
    format: "volume",
    // The lookback: positions opened before it are not in the estimate. The provider keeps 30 days;
    // for the contracts the backend records, the history reaches back up to a year.
    inputs: [{ key: "days", kind: "int", default: 7, min: 1, max: MAX_LOOKBACK_DAYS }, contrast],
    plots: [],
    compute: () => ({ plots: {} }),
  },
  {
    type: "bookHeatmap",
    category: "liquidity",
    placement: "overlay",
    render: "heatmap",
    format: "volume",
    inputs: [contrast],
    plots: [
      { key: "bids", style: "histogram", color: COLORS.up },
      { key: "asks", style: "histogram", color: COLORS.down },
    ],
    compute: () => ({ plots: {} }),
  },
];
