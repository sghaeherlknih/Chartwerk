import type { IChartApi, IPriceScaleApi, IRange } from "lightweight-charts";
import { describe, expect, it, vi } from "vitest";
import {
  attachAxisWheel,
  fromLog,
  LOG_FORMULAS,
  scaleRange,
  toLog,
  wheelPixels,
  zoomFactor,
  transformPriceScale,
  zoomPriceScale,
  type LogFormula,
} from "@/components/chart/axis-wheel";

vi.mock("lightweight-charts", () => ({ PriceScaleMode: { Normal: 0, Logarithmic: 1, Percentage: 2 } }));

/**
 * A price scale that behaves like lightweight-charts 5.3: in log mode the range is stored in internal
 * log units with `formula`, read back as prices, but set as given (internal units).
 */
function fakeScale(mode: number, prices: IRange<number>, formula: LogFormula = LOG_FORMULAS[0]) {
  let internal = mode === 1 ? { from: toLog(prices.from, formula), to: toLog(prices.to, formula) } : { ...prices };
  const scale = {
    autoScale: true,
    options: () => ({ mode, autoScale: scale.autoScale }),
    getVisibleRange: () => (mode === 1 ? { from: fromLog(internal.from, formula), to: fromLog(internal.to, formula) } : { ...internal }),
    setVisibleRange: vi.fn((range: IRange<number>) => {
      scale.autoScale = false;
      internal = { ...range };
    }),
    setAutoScale: vi.fn((on: boolean) => (scale.autoScale = on)),
  };
  return scale;
}

const asApi = (scale: ReturnType<typeof fakeScale>) => scale as unknown as IPriceScaleApi;

describe("axis wheel helpers", () => {
  it("scales a range around its middle", () => {
    expect(scaleRange({ from: 90, to: 110 }, 0.5)).toEqual({ from: 95, to: 105 });
    expect(scaleRange({ from: 90, to: 110 }, 2)).toEqual({ from: 80, to: 120 });
  });

  it("does not collapse a range to nothing", () => {
    const range = scaleRange({ from: 99, to: 101 }, 1e-30);
    expect(range.to).toBeGreaterThan(range.from);
  });

  it("converts wheel units to capped pixels", () => {
    expect(wheelPixels({ deltaY: 100, deltaMode: 0 }, 400)).toBe(100);
    expect(wheelPixels({ deltaY: 3, deltaMode: 1 }, 400)).toBe(48);
    expect(wheelPixels({ deltaY: -1, deltaMode: 2 }, 400)).toBe(-300);
    expect(wheelPixels({ deltaY: 5000, deltaMode: 0 }, 400)).toBe(300);
  });

  it("zooms out on wheel down and in on wheel up", () => {
    expect(zoomFactor(100)).toBeGreaterThan(1);
    expect(zoomFactor(-100)).toBeLessThan(1);
    expect(zoomFactor(100) * zoomFactor(-100)).toBeCloseTo(1);
  });

  it("round-trips the log formulas", () => {
    for (const formula of LOG_FORMULAS) {
      expect(fromLog(toLog(0.1234, formula), formula)).toBeCloseTo(0.1234, 10);
      expect(fromLog(toLog(65000, formula), formula)).toBeCloseTo(65000, 6);
    }
  });
});

describe("zoomPriceScale", () => {
  it("stretches a normal scale around its middle and ends auto scaling", () => {
    const scale = fakeScale(0, { from: 60000, to: 70000 });

    expect(zoomPriceScale(asApi(scale), 0.5)).toBe(true);

    expect(scale.getVisibleRange()).toEqual({ from: 62500, to: 67500 });
    expect(scale.autoScale).toBe(false);
  });

  it("works on the percentage values of a percent scale", () => {
    const scale = fakeScale(2, { from: -4, to: 6 });

    zoomPriceScale(asApi(scale), 2);

    expect(scale.getVisibleRange()).toEqual({ from: -9, to: 11 });
  });

  it("finds the log formula of an expensive and of a cheap symbol", () => {
    const expensive = fakeScale(1, { from: 60000, to: 70000 });
    zoomPriceScale(asApi(expensive), 0.5);
    const range = expensive.getVisibleRange();
    // Log zoom keeps the geometric middle and narrows the range.
    expect(Math.sqrt(range.from * range.to)).toBeCloseTo(Math.sqrt(60000 * 70000), 0);
    expect(range.to - range.from).toBeLessThan(5100);
    expect(range.to - range.from).toBeGreaterThan(4900);

    const cheapFormula = LOG_FORMULAS[2];
    const cheap = fakeScale(1, { from: 0.149, to: 0.161 }, cheapFormula);
    zoomPriceScale(asApi(cheap), 0.5);
    const cheapRange = cheap.getVisibleRange();
    expect(cheapRange.from).toBeGreaterThan(0.149);
    expect(cheapRange.to).toBeLessThan(0.161);
    expect(cheapRange.to - cheapRange.from).toBeCloseTo(0.006, 4);
  });

  it("leaves an empty scale alone", () => {
    const scale = { options: () => ({ mode: 0 }), getVisibleRange: () => null, setVisibleRange: vi.fn() };

    expect(zoomPriceScale(scale as unknown as IPriceScaleApi, 0.5)).toBe(false);
    expect(scale.setVisibleRange).not.toHaveBeenCalled();
  });
});

describe("attachAxisWheel", () => {
  // Two panes stacked in an 800 px wide chart; the right price axis is 60 px wide.
  function setup(handleScale: unknown = { mouseWheel: true }) {
    const scales = [fakeScale(0, { from: 100, to: 200 }), fakeScale(0, { from: 0, to: 100 })];
    const rects = [new DOMRect(0, 0, 800, 300), new DOMRect(0, 301, 800, 100)];
    const chart = {
      options: () => ({ handleScale }),
      priceScale: () => ({ width: () => 60 }),
      panes: () =>
        rects.map((rect, index) => ({
          paneIndex: () => index,
          getHTMLElement: () => ({ getBoundingClientRect: () => rect }),
          priceScale: () => scales[index],
        })),
    } as unknown as IChartApi;
    const container = document.createElement("div");
    const library = vi.fn();
    const inner = document.createElement("div");
    inner.addEventListener("wheel", library);
    container.append(inner);
    const onZoom = vi.fn();
    const detach = attachAxisWheel(chart, container, onZoom);
    const wheel = (clientX: number, clientY: number, deltaY = -100) => {
      const event = new WheelEvent("wheel", { clientX, clientY, deltaY, bubbles: true, cancelable: true });
      inner.dispatchEvent(event);
      return event;
    };
    return { scales, library, onZoom, detach, wheel };
  }

  it("zooms the price axis under the pointer and keeps the event from the time scale", () => {
    const { scales, library, onZoom, wheel } = setup();

    const event = wheel(770, 150);

    expect(event.defaultPrevented).toBe(true);
    expect(library).not.toHaveBeenCalled();
    expect(onZoom).toHaveBeenCalledWith(0);
    const range = scales[0].getVisibleRange();
    expect(range.to - range.from).toBeLessThan(100);
    expect(scales[1].setVisibleRange).not.toHaveBeenCalled();
  });

  it("zooms the axis of a lower pane", () => {
    const { scales, onZoom, wheel } = setup();

    wheel(790, 350, 100);

    expect(onZoom).toHaveBeenCalledWith(1);
    expect(scales[1].getVisibleRange().to - scales[1].getVisibleRange().from).toBeGreaterThan(100);
  });

  it("leaves the plot and the time axis to the library", () => {
    const { scales, library, onZoom, wheel } = setup();

    wheel(400, 150);
    wheel(770, 420);

    expect(library).toHaveBeenCalledTimes(2);
    expect(onZoom).not.toHaveBeenCalled();
    expect(scales[0].setVisibleRange).not.toHaveBeenCalled();
  });

  it("swallows the wheel but does not zoom while a drawing gesture disables scaling", () => {
    const { scales, library, wheel } = setup({ mouseWheel: false });

    const event = wheel(770, 150);

    expect(event.defaultPrevented).toBe(true);
    expect(library).not.toHaveBeenCalled();
    expect(scales[0].setVisibleRange).not.toHaveBeenCalled();
  });

  it("stops listening when detached", () => {
    const { library, onZoom, detach, wheel } = setup();

    detach();
    wheel(770, 150);

    expect(library).toHaveBeenCalled();
    expect(onZoom).not.toHaveBeenCalled();
  });
});

describe("transformPriceScale", () => {
  it("works from the range a gesture started with, also on a log scale", () => {
    const scale = fakeScale(1, { from: 60000, to: 70000 });
    const start = scale.getVisibleRange();
    const shiftUp = (range: IRange<number>) => ({ from: range.from + (range.to - range.from) / 2, to: range.to + (range.to - range.from) / 2 });

    expect(transformPriceScale(asApi(scale), shiftUp, start)).toBe(true);
    expect(transformPriceScale(asApi(scale), shiftUp, start)).toBe(true);

    // Applied twice from the same start, not stacked: half the log span up from 60000–70000.
    const range = scale.getVisibleRange();
    expect(range.from).toBeCloseTo(Math.sqrt(60000 * 70000), 0);
    expect(range.to / range.from).toBeCloseTo(70000 / 60000, 6);
    expect(scale.autoScale).toBe(false);
  });
});
