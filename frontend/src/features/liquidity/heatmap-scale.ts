/**
 * The colour scale of a heatmap: the value that is drawn at full strength. It is taken from all
 * columns, not from the visible part, so a cell keeps its colour while the chart is scrolled or
 * zoomed. A few very large cells (one wall in the order book, one cluster of liquidations) would
 * leave everything else dark, so the strongest cells share the full strength.
 */
import type { HeatmapColumn } from "./types";

/** Share of the cells that are drawn at full strength. */
export const FULL_STRENGTH_SHARE = 0.01;
/** Cells looked at; larger heatmaps are sampled evenly. */
const MAX_SAMPLES = 40_000;

/** The value from which a cell is drawn at full strength; 0 for an empty heatmap. */
export function fullStrengthValue(columns: readonly HeatmapColumn[]): number {
  let cells = 0;
  for (const column of columns) {
    cells += countPositive(column.lower) + countPositive(column.upper);
  }
  if (cells === 0) {
    return 0;
  }
  const stride = Math.ceil(cells / MAX_SAMPLES);
  const samples = new Float64Array(Math.ceil(cells / stride));
  let seen = 0;
  let taken = 0;
  for (const column of columns) {
    for (const values of [column.lower, column.upper]) {
      for (let i = 0; i < values.length; i++) {
        const value = values[i];
        if (value > 0 && seen++ % stride === 0) {
          samples[taken++] = value;
        }
      }
    }
  }
  const sorted = samples.subarray(0, taken).sort();
  return sorted[Math.min(taken - 1, Math.floor(taken * (1 - FULL_STRENGTH_SHARE)))];
}

function countPositive(values: ArrayLike<number>): number {
  let count = 0;
  for (let i = 0; i < values.length; i++) {
    if (values[i] > 0) count++;
  }
  return count;
}
