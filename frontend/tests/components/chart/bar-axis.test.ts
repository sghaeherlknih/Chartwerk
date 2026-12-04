import { describe, expect, it } from "vitest";
import { barAxis } from "@/components/chart/bar-axis";

// Like lightweight-charts: bar 0 is centred on x = 40 with 8 px per bar, and only whole bar
// positions are converted (a fraction gives 0).
const timeScale = { logicalToCoordinate: (logical: number) => (Number.isInteger(logical) ? 40 + logical * 8 : 0) };

describe("barAxis", () => {
  it("converts positions between two bars, in both directions", () => {
    const axis = barAxis(timeScale as never)!;

    expect(axis.toX(2)).toBe(56);
    expect(axis.toX(2.25)).toBe(58);
    expect(axis.toX(-1.5)).toBe(28);
    expect(axis.toLogical(58)).toBe(2.25);
    expect(axis.toLogical(28)).toBe(-1.5);
  });

  it("is not available while the chart is empty", () => {
    expect(barAxis({ logicalToCoordinate: () => null } as never)).toBeNull();
  });
});
