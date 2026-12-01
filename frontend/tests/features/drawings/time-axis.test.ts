import { describe, expect, it } from "vitest";
import { logicalToTime, timeToLogical } from "@/features/drawings/time-axis";

// Bars every 60 s, with a gap (e.g. a pause in trading) between 120 and 300.
const TIMES = [0, 60, 120, 300, 360];

describe("timeToLogical", () => {
  it("maps bar times to their index", () => {
    expect(TIMES.map((time) => timeToLogical(TIMES, time))).toEqual([0, 1, 2, 3, 4]);
  });

  it("interpolates between bars, also across gaps", () => {
    expect(timeToLogical(TIMES, 30)).toBe(0.5);
    expect(timeToLogical(TIMES, 210)).toBe(2.5);
  });

  it("continues the outer spacing before the first and after the last bar", () => {
    expect(timeToLogical(TIMES, -120)).toBe(-2);
    expect(timeToLogical(TIMES, 480)).toBe(6);
  });

  it("copes with no or a single bar", () => {
    expect(timeToLogical([], 100)).toBe(0);
    expect(timeToLogical([60], 100)).toBe(0);
  });
});

describe("logicalToTime", () => {
  it("is the inverse of timeToLogical", () => {
    for (const time of [-120, 0, 30, 120, 210, 360, 480]) {
      expect(logicalToTime(TIMES, timeToLogical(TIMES, time))).toBeCloseTo(time);
    }
  });

  it("copes with no or a single bar", () => {
    expect(logicalToTime([], 3)).toBe(0);
    expect(logicalToTime([60], 3)).toBe(60);
  });
});
