import { describe, expect, it } from "vitest";
import { DEFAULT_TIMEFRAME, findTimeframe, TIMEFRAMES } from "@/features/chart/timeframes";

describe("timeframes", () => {
  it("offers second candles and lists intervals from short to long", () => {
    expect(TIMEFRAMES[0].value).toBe("1s");
    const seconds = TIMEFRAMES.map((timeframe) => timeframe.seconds);
    expect(seconds).toEqual([...seconds].sort((a, b) => a - b));
  });

  it("uses unique interval codes", () => {
    const values = TIMEFRAMES.map((timeframe) => timeframe.value);
    expect(new Set(values).size).toBe(values.length);
  });

  it("finds timeframes by code and knows the default", () => {
    expect(findTimeframe("4h")?.label).toBe("4H");
    expect(findTimeframe("2m")).toBeUndefined();
    expect(findTimeframe(DEFAULT_TIMEFRAME)).toBeDefined();
  });
});
