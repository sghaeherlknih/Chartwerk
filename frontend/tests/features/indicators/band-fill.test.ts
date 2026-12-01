import { describe, expect, it, vi } from "vitest";
import { BandFill, withAlpha } from "@/features/indicators/band-fill";

describe("withAlpha", () => {
  it("turns a hex colour into rgba", () => {
    expect(withAlpha("#26a69a", 0.5)).toBe("rgba(38, 166, 154, 0.5)");
  });
});

/** Attaches the primitive to a fake chart where x = time and y = price, then paints it. */
function paint(points: { time: number; upper: number; lower: number }[], visible: { from: number; to: number }) {
  const fill = new BandFill("#26a69a", "#ef5350");
  const context = { fillStyle: "", beginPath: vi.fn(), moveTo: vi.fn(), lineTo: vi.fn(), closePath: vi.fn(), fill: vi.fn() };
  const requestUpdate = vi.fn();
  fill.attached({
    chart: { timeScale: () => ({ getVisibleRange: () => visible, timeToCoordinate: (time: number) => time }) },
    series: { priceToCoordinate: (price: number) => price },
    requestUpdate,
  } as never);
  fill.setPoints(points);
  const renderer = fill.paneViews()[0].renderer()!;
  renderer.drawBackground?.({ useMediaCoordinateSpace: (draw: (scope: { context: typeof context }) => void) => draw({ context }) } as never);
  return { context, requestUpdate };
}

describe("BandFill", () => {
  it("fills one shape per pair of neighbouring points and asks for a redraw on new data", () => {
    const { context, requestUpdate } = paint(
      [
        { time: 1, upper: 10, lower: 5 },
        { time: 2, upper: 11, lower: 6 },
        { time: 3, upper: 12, lower: 7 },
      ],
      { from: 1, to: 3 },
    );

    expect(context.fill).toHaveBeenCalledTimes(2);
    expect(requestUpdate).toHaveBeenCalled();
  });

  it("uses the second colour where the bands cross", () => {
    const { context } = paint(
      [
        { time: 1, upper: 10, lower: 5 },
        { time: 2, upper: 4, lower: 6 },
      ],
      { from: 1, to: 2 },
    );

    expect(context.fillStyle).toBe("rgba(239, 83, 80, 0.12)");
  });

  it("paints only the visible bars plus one neighbour on each side", () => {
    const points = Array.from({ length: 100 }, (_, i) => ({ time: i, upper: 10, lower: 5 }));

    const { context } = paint(points, { from: 40, to: 50 });

    expect(context.fill).toHaveBeenCalledTimes(12);
  });
});
