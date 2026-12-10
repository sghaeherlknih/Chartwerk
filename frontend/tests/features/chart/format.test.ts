import { describe, expect, it } from "vitest";
import {
  axisPriceFormatter,
  axisTickmarksFormatter,
  axisVolumeFormatter,
  axisVolumeTickmarksFormatter,
  formatCrosshairTime,
  formatDuration,
  formatPercent,
  formatTickMark,
  formatVolume,
  priceFormatter,
  TICK_MARK,
} from "@/features/chart/format";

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

  it("gives small axis values enough decimals for two significant digits", () => {
    const label = axisPriceFormatter("de", 2);

    expect(label(60524.014)).toBe("60.524,01");
    expect(label(0.0003)).toBe("0,00030");
    expect(label(-0.0801)).toBe("-0,080");
    expect(label(0)).toBe("0,00");
    expect(axisPriceFormatter("en", 5)(0.000123)).toBe("0.00012");
  });

  it("formats the tick marks of one scale with the decimals their spacing needs", () => {
    expect(axisTickmarksFormatter("de", 2)([0.01, 0.005, 0, -0.005])).toEqual(["0,010", "0,005", "0,000", "-0,005"]);
    expect(axisTickmarksFormatter("de", 2)([52000, 51600])).toEqual(["52.000,00", "51.600,00"]);
    expect(axisTickmarksFormatter("en", 2)([1])).toEqual(["1.00"]);
  });

  it("writes amounts on an axis compactly, with the decimals the tick spacing needs", () => {
    expect(axisVolumeFormatter("de")(12_512_323_346.78)).toBe("12,51\u00a0Mrd.");
    expect(axisVolumeFormatter("en")(751_180_000)).toBe("751.18M");
    const ticks = axisVolumeTickmarksFormatter("de");
    expect(ticks([12_500_000_000, 12_502_000_000]), "a narrow range").toEqual(["12,500\u00a0Mrd.", "12,502\u00a0Mrd."]);
    expect(ticks([800_000_000, 1_000_000_000, 1_200_000_000]), "across Mio. and Mrd.").toEqual(["800,0\u00a0Mio.", "1,0\u00a0Mrd.", "1,2\u00a0Mrd."]);
    expect(axisVolumeTickmarksFormatter("en")([200_000, 250_000])).toEqual(["200K", "250K"]);
    expect(ticks([5]), "a single tick").toEqual(["5"]);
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

describe("formatDuration", () => {
  const units = { days: "T", hours: "Std", minutes: "Min", seconds: "s" };

  it("shows the two largest units", () => {
    expect(formatDuration(3 * 86_400 + 4 * 3_600 + 5 * 60, units)).toBe("3 T 4 Std");
    expect(formatDuration(90, units)).toBe("1 Min 30 s");
    expect(formatDuration(45, units)).toBe("45 s");
  });

  it("leaves out an empty second unit and never skips one", () => {
    expect(formatDuration(2 * 86_400 + 30, units)).toBe("2 T");
    expect(formatDuration(3_600 + 5, units)).toBe("1 Std");
    expect(formatDuration(3_600, units)).toBe("1 Std");
  });

  it("handles zero and negative spans", () => {
    expect(formatDuration(0, units)).toBe("0 s");
    expect(formatDuration(-150, units)).toBe("-2 Min 30 s");
  });
});
