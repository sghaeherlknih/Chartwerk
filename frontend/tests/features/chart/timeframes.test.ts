import { describe, expect, it } from "vitest";
import { DEFAULT_TIMEFRAME, findTimeframe, intervalCode, isPreset, maxCount, parseInterval, TIMEFRAMES } from "@/features/chart/timeframes";

describe("timeframes", () => {
  it("offers second candles and lists presets from short to long", () => {
    expect(TIMEFRAMES[0].value).toBe("1s");
    expect(TIMEFRAMES.map((t) => t.value)).toEqual(expect.arrayContaining(["5s", "10s", "15s", "30s"]));
    const seconds = TIMEFRAMES.map((timeframe) => timeframe.seconds);
    expect(seconds).toEqual([...seconds].sort((a, b) => a - b));
  });

  it("uses unique interval codes that are all valid", () => {
    const values = TIMEFRAMES.map((timeframe) => timeframe.value);
    expect(new Set(values).size).toBe(values.length);
    for (const timeframe of TIMEFRAMES) {
      expect(parseInterval(timeframe.value)).toMatchObject({ label: timeframe.label, seconds: timeframe.seconds });
    }
  });

  it("finds presets and custom timeframes by code", () => {
    expect(findTimeframe("4h")?.label).toBe("4H");
    expect(findTimeframe("4h")?.primary).toBe(true);
    expect(findTimeframe("90m")).toEqual({ value: "90m", label: "90m", seconds: 5400, primary: false });
    expect(findTimeframe("10h")?.label).toBe("10H");
    expect(findTimeframe("2w")?.label).toBe("2W");
    expect(findTimeframe(DEFAULT_TIMEFRAME)).toBeDefined();
  });

  it("accepts what the backend can build and nothing else", () => {
    for (const code of ["7s", "59s", "2m", "45m", "720m", "7h", "36h", "168h", "60d", "52w", "12M"]) {
      expect(parseInterval(code), code).toBeDefined();
    }
    for (const code of ["", "0m", "01m", "60s", "97m", "721m", "169h", "61d", "53w", "13M", "1y", "5S", "1000m"]) {
      expect(parseInterval(code), code).toBeUndefined();
    }
  });

  it("knows presets, codes and the largest counts", () => {
    expect(isPreset("15m")).toBe(true);
    expect(isPreset("90m")).toBe(false);
    expect(intervalCode(45, "m")).toBe("45m");
    expect(maxCount("s")).toBe(59);
    expect(maxCount("d")).toBe(60);
    expect(maxCount("m")).toBe(720);
  });
});
