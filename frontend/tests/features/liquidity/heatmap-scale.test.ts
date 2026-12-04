import { describe, expect, it } from "vitest";
import { fullStrengthValue } from "@/features/liquidity/heatmap-scale";
import type { HeatmapColumn } from "@/features/liquidity/types";

const column = (lower: number[], upper: number[] = []): HeatmapColumn => ({ time: 0, step: 1, lowerFrom: 0, lower, upperFrom: 1000, upper });

/** The values 1 to count, shuffled in a fixed way. */
const shuffled = (count: number) => Array.from({ length: count }, (_, index) => ((index * 7919) % count) + 1);

describe("fullStrengthValue", () => {
  it("is 0 for a heatmap without values", () => {
    expect(fullStrengthValue([])).toBe(0);
    expect(fullStrengthValue([column([0, 0], [0])])).toBe(0);
  });

  it("is the only value of a heatmap with one cell", () => {
    expect(fullStrengthValue([column([], [7])])).toBe(7);
  });

  it("lets the strongest hundredth of the cells share the full strength", () => {
    const values = shuffled(200);

    // Over both sides and several columns: 199 and 200 are the strongest hundredth.
    expect(fullStrengthValue([column(values.slice(0, 80), values.slice(80, 120)), column(values.slice(120))])).toBe(199);
  });

  it("is not carried away by one huge cell, and ignores empty ones", () => {
    const values = shuffled(199).flatMap((value) => [value, 0]);

    expect(fullStrengthValue([column(values, [1e9])])).toBe(199);
  });

  it("samples large heatmaps", () => {
    const columns = Array.from({ length: 100 }, (_, index) => column(Array.from({ length: 1000 }, (_unused, cell) => index * 1000 + cell + 1)));

    const value = fullStrengthValue(columns);

    expect(value).toBeGreaterThan(98_900);
    expect(value).toBeLessThan(99_100);
  });
});
