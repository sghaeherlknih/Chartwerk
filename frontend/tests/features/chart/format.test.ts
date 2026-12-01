import { describe, expect, it } from "vitest";
import { formatCrosshairTime, formatPercent, formatTickMark, formatVolume, priceFormatter, TICK_MARK } from "@/features/chart/format";

// 2026-12-01 14:05:09 UTC = 15:05:09 in Berlin (CET).
const TIME = Date.UTC(2026, 11, 1, 14, 5, 9) / 1000;

describe("formatTickMark", () => {
  it("formats each tick kind in the viewer's time zone", () => {
    expect(formatTickMark(TIME, TICK_MARK.time, "de", "Europe/Berlin")).toBe("15:05");
    expect(formatTickMark(TIME, TICK_MARK.timeWithSeconds, "de", "Europe/Berlin")).toBe("15:05:09");
    expect(formatTickMark(TIME, TICK_MARK.dayOfMonth, "de", "Europe/Berlin")).toBe("1. Dez.");
    expect(formatTickMark(TIME, TICK_MARK.year, "de", "Europe/Berlin")).toBe("2026");
  });

  it("falls back to the time format for unknown tick kinds", () => {
    expect(formatTickMark(TIME, 99, "en-GB", "UTC")).toBe("14:05");
  });
});

describe("formatCrosshairTime", () => {
  it("shows seconds only when asked", () => {
    expect(formatCrosshairTime(TIME, false, "de", "Europe/Berlin")).toBe("01.12.2026, 15:05");
    expect(formatCrosshairTime(TIME, true, "de", "Europe/Berlin")).toBe("01.12.2026, 15:05:09");
  });
});

describe("number formats", () => {
  it("formats prices with the symbol's precision", () => {
    expect(priceFormatter("de", 2)(60524.014)).toBe("60.524,01");
    expect(priceFormatter("en", 5)(0.000123)).toBe("0.00012");
  });

  it("formats signed percentages", () => {
    expect(formatPercent(2.345, "en")).toBe("+2.35%");
    expect(formatPercent(-1.5, "en")).toBe("-1.50%");
    expect(formatPercent(0, "en")).toBe("0.00%");
  });

  it("formats volumes compactly", () => {
    expect(formatVolume(12_345, "en")).toBe("12.35K");
  });
});
