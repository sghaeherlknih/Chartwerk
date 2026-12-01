import { describe, expect, it } from "vitest";
import type { Candle } from "@/features/chart/types";
import { computeVolumeProfile, visibleBars } from "@/features/indicators/volume-profile";

function candle(low: number, high: number, volume: number, rising = true): Candle {
  return { time: 0, open: rising ? low : high, high, low, close: rising ? high : low, volume };
}

const totals = (rows: { up: number; down: number }[]) => rows.map((row) => +(row.up + row.down).toFixed(9));

describe("computeVolumeProfile", () => {
  it("spreads a bar's volume evenly over the rows it spans", () => {
    const profile = computeVolumeProfile([candle(100, 110, 10)], 0, 0, 10, 70);

    expect(profile?.rows).toHaveLength(10);
    expect(totals(profile!.rows)).toEqual(Array(10).fill(1));
    expect(profile?.rows[0]).toMatchObject({ low: 100, high: 101 });
    expect(profile?.rows[9]).toMatchObject({ low: 109, high: 110 });
    expect(profile?.totalVolume).toBeCloseTo(10);
  });

  it("splits volume of rising and falling bars", () => {
    const profile = computeVolumeProfile([candle(100, 110, 10, true), candle(100, 110, 20, false)], 0, 1, 5, 70)!;

    expect(profile.rows.map((row) => row.up)).toEqual([2, 2, 2, 2, 2]);
    expect(profile.rows.map((row) => row.down)).toEqual([4, 4, 4, 4, 4]);
  });

  it("finds the point of control and grows the value area towards heavier rows", () => {
    // One volume unit per row from the wide bar, plus 10 per row at 104-106 from the narrow one.
    const profile = computeVolumeProfile([candle(100, 110, 10), candle(104, 106, 20, false)], 0, 1, 10, 70)!;

    expect(totals(profile.rows)).toEqual([1, 1, 1, 1, 11, 11, 1, 1, 1, 1]);
    expect(profile.poc).toBe(4);
    expect(profile.maxVolume).toBeCloseTo(11);
    expect([profile.valueAreaLow, profile.valueAreaHigh]).toEqual([4, 5]);
  });

  it("covers everything with a 100 % value area", () => {
    const profile = computeVolumeProfile([candle(100, 110, 10), candle(104, 106, 20)], 0, 1, 10, 100)!;

    expect([profile.valueAreaLow, profile.valueAreaHigh]).toEqual([0, 9]);
  });

  it("uses only the bars in the range, clamped to the data", () => {
    const candles = [candle(0, 1000, 1000), candle(100, 110, 10), candle(100, 110, 10)];

    const profile = computeVolumeProfile(candles, 0.6, 99, 10, 70)!;

    expect(profile.rows[0].low).toBe(100);
    expect(profile.totalVolume).toBeCloseTo(20);
  });

  it("puts flat bars into one row", () => {
    const profile = computeVolumeProfile([candle(100, 100, 5), candle(100, 100, 7)], 0, 1, 24, 70)!;

    expect(profile.rows).toHaveLength(1);
    expect(profile.totalVolume).toBe(12);
  });

  it("counts a bar as visible while its centre is at most half a bar outside the range", () => {
    expect(visibleBars(10, 0.4, 8.6)).toEqual([0, 9]);
    expect(visibleBars(10, 0.6, 8.4)).toEqual([1, 8]);
    expect(visibleBars(10, -20, 40)).toEqual([0, 9]);
  });

  it("returns null without bars or volume", () => {
    expect(computeVolumeProfile([], 0, 10, 24, 70)).toBeNull();
    expect(computeVolumeProfile([candle(100, 110, 10)], 3, 5, 24, 70)).toBeNull();
    expect(computeVolumeProfile([candle(100, 110, 0)], 0, 0, 24, 70)).toBeNull();
  });
});
