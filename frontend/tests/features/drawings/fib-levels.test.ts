import { describe, expect, it } from "vitest";
import { defaultFibLevels, isDefaultFibLevels, MAX_FIB_LEVELS, sanitizeFibLevels, shownFibLevels } from "@/features/drawings/fib-levels";
import { fibExtensionPrices, fibFanTargets, fibPrices, fibTimeZoneXs } from "@/features/drawings/geometry";
import { sanitizeDrawing } from "@/features/drawings/model";
import type { Drawing } from "@/features/drawings/types";

const FIB: Drawing = {
  id: "4d3c2b1a-0f9e-4d8c-8b7a-6f5e4d3c2b1a",
  symbol: "BTCUSDT",
  kind: "fibRetracement",
  points: [
    { time: 60, price: 100 },
    { time: 120, price: 200 },
  ],
  style: { color: "#f9ad2b", width: 1, lineStyle: "solid" },
  text: "",
  locked: false,
  visible: true,
};

describe("Fibonacci levels", () => {
  it("shows the classic levels by default", () => {
    expect(shownFibLevels(FIB).map((level) => level.value)).toEqual([0, 0.236, 0.382, 0.5, 0.618, 0.786, 1]);
    expect(shownFibLevels({ ...FIB, kind: "fibTimeZone" }).map((level) => level.value)).toEqual([0, 1, 2, 3, 5, 8, 13, 21, 34, 55, 89, 144, 233]);
    expect(shownFibLevels({ ...FIB, kind: "trendLine" })).toEqual([]);
  });

  it("shows a drawing's own visible levels sorted, each in its colour", () => {
    const drawing = {
      ...FIB,
      levels: [
        { value: 1.618, visible: true, color: "#26a69a" },
        { value: 0.5, visible: true },
        { value: 0.382, visible: false },
      ],
    };

    expect(shownFibLevels(drawing)).toEqual([
      { value: 0.5, color: "#f9ad2b" },
      { value: 1.618, color: "#26a69a" },
    ]);
  });

  it("recognises the default list", () => {
    expect(isDefaultFibLevels("fibFan", defaultFibLevels("fibFan"))).toBe(true);
    expect(isDefaultFibLevels("fibFan", defaultFibLevels("fibFan").slice(1))).toBe(false);
    expect(isDefaultFibLevels("fibFan", defaultFibLevels("fibFan").map((level, i) => (i === 0 ? { ...level, color: "#000000" } : level)))).toBe(false);
  });

  it("accepts stored levels only when every one is valid", () => {
    expect(sanitizeFibLevels("fibExtension", [{ value: 2, visible: false, color: "red" }])).toEqual([{ value: 2, visible: false }]);
    expect(sanitizeFibLevels("fibExtension", [{ value: 2 }, { value: "3" }])).toBeUndefined();
    expect(sanitizeFibLevels("fibExtension", [{ value: 1e6, visible: true }])).toBeUndefined();
    expect(sanitizeFibLevels("fibExtension", Array.from({ length: MAX_FIB_LEVELS + 1 }, () => ({ value: 1, visible: true })))).toBeUndefined();
    expect(sanitizeFibLevels("rectangle", [{ value: 1, visible: true }])).toBeUndefined();
    expect(sanitizeDrawing({ ...FIB, levels: [{ value: 0.5, visible: true }] })?.levels).toEqual([{ value: 0.5, visible: true }]);
    expect(sanitizeDrawing(FIB)).not.toHaveProperty("levels");
  });

  it("computes the geometry of chosen levels", () => {
    expect(fibPrices(200, 100, [0.5, 2])).toEqual([
      { level: 0.5, price: 150 },
      { level: 2, price: 300 },
    ]);
    expect(fibExtensionPrices(100, 200, 150, [1.5]).map((level) => level.price)).toEqual([300]);
    expect(fibTimeZoneXs(100, 120, 300, [0, 4]).map((zone) => zone.x)).toEqual([100, 180]);
    expect(fibTimeZoneXs(100, 100, 300, [])).toEqual([]);
    expect(fibFanTargets({ x: 0, y: 100 }, { x: 50, y: 0 }, [0.25]).map((target) => target.point)).toEqual([{ x: 50, y: 25 }]);
  });
});
