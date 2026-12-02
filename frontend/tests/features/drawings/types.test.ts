import { describe, expect, it } from "vitest";
import { ANCHOR_COUNT, DRAWING_KINDS, PLACEMENT, TOOL_GROUPS } from "@/features/drawings/types";

describe("drawing tool catalogue", () => {
  it("puts every tool into exactly one toolbar group", () => {
    const grouped = TOOL_GROUPS.flatMap((group) => group.kinds);
    expect([...grouped].sort()).toEqual([...DRAWING_KINDS].sort());
  });

  it("derives how each tool is placed from its anchors", () => {
    expect(PLACEMENT.trendLine).toBe("pair");
    expect(PLACEMENT.horizontalLine).toBe("single");
    expect(PLACEMENT.longPosition).toBe("single");
    expect(PLACEMENT.pitchfork).toBe("clicks");
    expect(PLACEMENT.headShoulders).toBe("clicks");
    expect(PLACEMENT.highlighter).toBe("freehand");
    expect(ANCHOR_COUNT.headShoulders).toBe(7);
  });
});
