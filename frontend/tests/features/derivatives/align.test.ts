import { describe, expect, it } from "vitest";
import type { Candle } from "@/features/chart/types";
import {
  basisPerBar,
  coinbasePremiumPerBar,
  fundingPerBar,
  fundingPeriods,
  mergeByTime,
  missingVenues,
  openInterestLimit,
  openInterestPerBar,
  openInterestPeriod,
  openInterestWeightedPrices,
  premiumPerBar,
  smoothed,
  venuesPerBar,
} from "@/features/derivatives/align";

const HOUR = 3600;
/** A full eight hours (UTC), where settlements happen. */
const T0 = 1_800_014_400;

const bar = (time: number): Candle => ({ time, open: 100, high: 101, low: 99, close: 100, volume: 1 });
const bars = (start: number, seconds: number, count: number): Candle[] => Array.from({ length: count }, (_, i) => bar(start + i * seconds));

describe("fundingPeriods", () => {
  it("gives each settled rate the time since the settlement before it, in percent per eight hours", () => {
    const periods = fundingPeriods(
      [
        { time: T0, rate: 0.0001 },
        { time: T0 + 8 * HOUR, rate: 0.0002 },
      ],
      null,
    );

    expect(periods).toEqual([
      { start: T0 - 8 * HOUR, end: T0, percent: expect.closeTo(0.01, 12) },
      { start: T0, end: T0 + 8 * HOUR, percent: expect.closeTo(0.02, 12) },
    ]);
  });

  it("scales rates of shorter funding intervals up to eight hours", () => {
    const periods = fundingPeriods(
      [
        { time: T0, rate: 0.0001 },
        { time: T0 + 4 * HOUR, rate: 0.0001 },
        { time: T0 + 5 * HOUR, rate: 0.00005 },
      ],
      null,
    );

    // 0.01 % every four hours is 0.02 % in eight, 0.005 % every hour is 0.04 %.
    expect(periods.map((period) => period.percent)).toEqual([0.02, 0.02, 0.04].map((value) => expect.closeTo(value, 12)));
  });

  it("adds the estimate for the stretch since the last settlement", () => {
    const periods = fundingPeriods([{ time: T0, rate: 0.0001 }], { time: T0 + 8 * HOUR, rate: -0.00003 });

    expect(periods.at(-1)).toEqual({ start: T0, end: T0 + 8 * HOUR, percent: expect.closeTo(-0.003, 12) });
  });
});

describe("fundingPerBar", () => {
  const points = [
    { time: T0, rate: 0.0001 },
    { time: T0 + 8 * HOUR, rate: 0.0003 },
  ];

  it("gives bars inside one stretch its rate and leaves bars outside every stretch empty", () => {
    const values = fundingPerBar(points, null, bars(T0 - 9 * HOUR, HOUR, 18), HOUR);

    expect(values[0]).toBeNaN();
    expect(values.slice(1, 9).every((value) => Math.abs(value - 0.01) < 1e-12)).toBe(true);
    expect(values.slice(9, 17).every((value) => Math.abs(value - 0.03) < 1e-12)).toBe(true);
    expect(values[17]).toBeNaN();
  });

  it("shows the estimate on the bars after the last settlement", () => {
    const values = fundingPerBar(points, { time: T0 + 16 * HOUR, rate: 0.0002 }, bars(T0 + 8 * HOUR, HOUR, 2), HOUR);

    expect(values).toEqual([expect.closeTo(0.02, 12), expect.closeTo(0.02, 12)]);
  });

  it("averages the stretches a long bar spans", () => {
    const values = fundingPerBar(points, null, [bar(T0 - 8 * HOUR)], 16 * HOUR);

    expect(values[0]).toBeCloseTo(0.02, 12);
  });
});

describe("premiumPerBar", () => {
  it("takes the close of the premium bar of the same time in percent", () => {
    const premium = [{ time: 60, open: 0, high: 0.002, low: -0.001, close: 0.0015 }];

    const values = premiumPerBar(premium, [bar(0), bar(60)]);

    expect(values[0]).toBeNaN();
    expect(values[1]).toBeCloseTo(0.15, 12);
  });

  it("shows the value of the bar before on a new bar whose own has not arrived yet", () => {
    const premium = [{ time: 60, open: 0, high: 0, low: 0, close: 0.0015 }];

    const values = premiumPerBar(premium, [bar(0), bar(60), bar(120)]);

    expect(values[2]).toBeCloseTo(0.15, 12);
    // Only the newest bar: older gaps stay gaps.
    expect(premiumPerBar(premium, [bar(0), bar(60), bar(120), bar(180)]).slice(2)).toEqual([NaN, NaN]);
  });
});

describe("open interest on the bars", () => {
  it("reads the longest period that is not longer than a bar", () => {
    expect(openInterestPeriod(60)).toEqual({ period: "5m", seconds: 300 });
    expect(openInterestPeriod(900)).toEqual({ period: "15m", seconds: 900 });
    expect(openInterestPeriod(2700)).toEqual({ period: "30m", seconds: 1800 });
    expect(openInterestPeriod(7 * 86_400)).toEqual({ period: "1d", seconds: 86_400 });
  });

  it("asks for as many readings as the bars span, at most 1000", () => {
    expect(openInterestLimit(bars(0, 60, 100), 60, 300)).toBe(21);
    expect(openInterestLimit(bars(0, HOUR, 2000), HOUR, HOUR)).toBe(1000);
    expect(openInterestLimit([], 60, 300)).toBe(1);
  });

  it("takes the last reading before each bar ends and none that is too old", () => {
    const points = [
      { time: 0, openInterest: 10, value: 1000 },
      { time: 300, openInterest: 12, value: 1200 },
    ];

    const values = openInterestPerBar(points, bars(0, 60, 12), 60, 300);

    // Readings every five minutes: bars 0-4 see the first, 5-9 the second; from bar 11 on the
    // second is older than one period before the bar.
    expect(values.slice(0, 5)).toEqual([10, 10, 10, 10, 10]);
    expect(values.slice(5, 11)).toEqual([12, 12, 12, 12, 12, 12]);
    expect(values[11]).toBeNaN();
  });
});

describe("basis and Coinbase premium on the bars", () => {
  it("shows the annualised basis of the last reading before each bar ends, in percent", () => {
    const points = [
      { time: 0, rate: 0.001, annualized: 0.05 },
      { time: 3600, rate: 0.002, annualized: -0.02 },
    ];

    const values = basisPerBar(points, bars(0, 1800, 6), 1800, 3600);

    // Hourly readings on half-hour bars: the last one still stands for the bars of the next hour,
    // after that it is too old.
    expect(values.slice(0, 5)).toEqual([5, 5, -2, -2, -2]);
    expect(values[5]).toBeNaN();
  });

  it("compares Coinbase's close with Binance's on the bars that have both", () => {
    const points = [
      { time: 60, coinbase: 100.5, binance: 100 },
      { time: 120, coinbase: 199, binance: 200 },
    ];

    const values = coinbasePremiumPerBar(points, bars(0, 60, 3));

    expect(values[0]).toBeNaN();
    expect(values[1]).toBeCloseTo(0.5, 12);
    expect(values[2]).toBeCloseTo(-0.5, 12);
  });
});

describe("venuesPerBar", () => {
  const recorded = (time: number, openInterest: number) => ({ time, openInterest, venues: { binance: openInterest }, funding: null });

  it("gives each bar the last recorded bar up to its time and none that is older than 65 minutes", () => {
    const rows = venuesPerBar([recorded(300, 10), recorded(600, 11)], bars(0, 300, 16));

    expect(rows[0]).toBeNull();
    expect(rows[1]?.openInterest).toBe(10);
    expect(rows[2]?.openInterest).toBe(11);
    // 600 + 3900 = 4500 is bar 15: the last one the reading of 600 stands for.
    expect(rows[15]?.openInterest).toBe(11);
    expect(venuesPerBar([recorded(600, 11)], bars(0, 300, 17))[16]).toBeNull();
  });

  it("fills the minutes between two five-minute readings", () => {
    const rows = venuesPerBar([recorded(300, 10), recorded(600, 11)], bars(240, 60, 7));

    expect(rows.map((row) => row?.openInterest ?? null)).toEqual([null, 10, 10, 10, 10, 10, 11]);
  });
});

describe("missingVenues", () => {
  const row = (time: number, ...venues: string[]) => ({ time, openInterest: 0, venues: Object.fromEntries(venues.map((venue) => [venue, 1])), funding: null });

  it("lists the venues of earlier bars that the newest bar lacks, in the indicator's order", () => {
    expect(missingVenues([row(1, "binance", "okx", "deribit"), row(2, "binance", "bybit"), null])).toEqual(["okx", "deribit"]);
  });

  it("lists none while the newest bar has every venue seen, or there is no bar", () => {
    expect(missingVenues([row(1, "binance"), row(2, "binance", "bybit")]), "a venue that joined later").toEqual([]);
    expect(missingVenues([null, null])).toEqual([]);
  });
});

describe("smoothed", () => {
  it("averages each value with those of the bars before it and skips bars without one", () => {
    expect(smoothed([1, 3, NaN, 5, 7], 2)).toEqual([1, 2, NaN, 5, 6]);
    expect(smoothed([1, 3, NaN, 5, 7], 3), "the gap counts as a bar of the window").toEqual([1, 2, NaN, 4, 6]);
    expect(smoothed([2, 4], 1)).toEqual([2, 4]);
  });
});

describe("openInterestWeightedPrices", () => {
  it("has no price while no bar of the window changed the open interest", () => {
    const rows = [0, 1, 2].map((i) => ({ time: T0 + i * HOUR, openInterest: 100, venues: { binance: 100 }, funding: null }));

    expect(openInterestWeightedPrices(rows, bars(T0, HOUR, 3), 5).every(Number.isNaN)).toBe(true);
  });
});

describe("mergeByTime", () => {
  it("replaces entries from the first fresh one on", () => {
    const older = [{ time: 1, v: "a" }, { time: 2, v: "b" }, { time: 3, v: "c" }];

    expect(mergeByTime(older, [{ time: 3, v: "C" }, { time: 4, v: "d" }])).toEqual([{ time: 1, v: "a" }, { time: 2, v: "b" }, { time: 3, v: "C" }, { time: 4, v: "d" }]);
    expect(mergeByTime(older, [])).toEqual(older);
  });
});
