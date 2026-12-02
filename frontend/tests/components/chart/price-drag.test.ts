import type { IChartApi, IRange } from "lightweight-charts";
import { afterEach, describe, expect, it, vi } from "vitest";
import { attachPriceDrag, shiftRange, VERTICAL_THRESHOLD_PX } from "@/components/chart/price-drag";

vi.mock("lightweight-charts", () => ({ PriceScaleMode: { Normal: 0, Logarithmic: 1, Percentage: 2 } }));

// One 800 × 400 px main pane with a 60 px price axis and the library's default margins (20 % top,
// 10 % bottom), so the price range spans 280 px. A lower pane sits below it.
function setup({ autoScale = true, handleScroll = { pressedMouseMove: true, vertTouchDrag: true } as unknown } = {}) {
  let range: IRange<number> = { from: 100, to: 200 };
  const scale = {
    autoScale,
    options: () => ({ mode: 0, autoScale: scale.autoScale, scaleMargins: { top: 0.2, bottom: 0.1 } }),
    width: () => 60,
    getVisibleRange: () => ({ ...range }),
    setVisibleRange: vi.fn((next: IRange<number>) => {
      scale.autoScale = false;
      range = { ...next };
    }),
    setAutoScale: vi.fn(),
  };
  const rects = [new DOMRect(0, 0, 800, 400), new DOMRect(0, 401, 800, 100)];
  const chart = {
    options: () => ({ handleScroll }),
    priceScale: () => scale,
    panes: () => rects.map((rect) => ({ getHTMLElement: () => ({ getBoundingClientRect: () => rect }) })),
  } as unknown as IChartApi;
  const container = document.createElement("div");
  document.body.append(container);
  const onAutoScaleOff = vi.fn();
  const detach = attachPriceDrag(chart, container, onAutoScaleOff);
  const pointer = (type: string, clientX: number, clientY: number, init: PointerEventInit = {}) => {
    const event = new PointerEvent(type, { clientX, clientY, pointerId: 1, isPrimary: true, button: 0, pointerType: "mouse", bubbles: true, ...init });
    (type === "pointerdown" ? container : window).dispatchEvent(event);
  };
  return { scale, range: () => range, onAutoScaleOff, detach, pointer, container };
}

describe("attachPriceDrag", () => {
  let cleanup: (() => void) | undefined;
  afterEach(() => {
    cleanup?.();
    document.body.innerHTML = "";
  });

  it("moves the prices with a vertical drag and switches auto scaling off once", () => {
    const drag = setup();
    cleanup = drag.detach;

    drag.pointer("pointerdown", 400, 200);
    drag.pointer("pointermove", 400, 200 + VERTICAL_THRESHOLD_PX - 1);
    expect(drag.scale.setVisibleRange).not.toHaveBeenCalled();

    // Past the threshold the prices follow from where they are, without a jump.
    drag.pointer("pointermove", 400, 210);
    expect(drag.range()).toEqual({ from: 100, to: 200 });
    expect(drag.scale.autoScale).toBe(false);
    expect(drag.onAutoScaleOff).toHaveBeenCalledTimes(1);

    // 70 px down on a 280 px span of 100 shows prices 25 higher.
    drag.pointer("pointermove", 450, 280);
    expect(drag.range()).toEqual({ from: 125, to: 225 });
    drag.pointer("pointermove", 450, 140);
    expect(drag.range()).toEqual({ from: 75, to: 175 });
    expect(drag.onAutoScaleOff).toHaveBeenCalledTimes(1);

    drag.pointer("pointerup", 450, 140);
    drag.pointer("pointermove", 450, 400);
    expect(drag.range()).toEqual({ from: 75, to: 175 });
  });

  it("keeps auto scaling for a sideways drag", () => {
    const drag = setup();
    cleanup = drag.detach;

    drag.pointer("pointerdown", 400, 200);
    drag.pointer("pointermove", 100, 203);
    drag.pointer("pointerup", 100, 203);

    expect(drag.scale.setVisibleRange).not.toHaveBeenCalled();
    expect(drag.scale.autoScale).toBe(true);
  });

  it("leaves the price axis, lower panes, other buttons and a scale without auto scaling to the library", () => {
    const drag = setup();
    cleanup = drag.detach;
    const tryDrag = (x: number, y: number, init: PointerEventInit = {}) => {
      drag.pointer("pointerdown", x, y, init);
      drag.pointer("pointermove", x, y + 50, init);
      drag.pointer("pointerup", x, y + 50, init);
    };

    tryDrag(770, 200);
    tryDrag(400, 450);
    tryDrag(400, 200, { button: 2 });
    expect(drag.scale.setVisibleRange).not.toHaveBeenCalled();

    const manual = setup({ autoScale: false });
    manual.pointer("pointerdown", 400, 200);
    manual.pointer("pointermove", 400, 260);
    expect(manual.scale.setVisibleRange).not.toHaveBeenCalled();
    manual.detach();
  });

  it("does nothing while a drawing gesture has switched scrolling off", () => {
    const drag = setup({ handleScroll: false });
    cleanup = drag.detach;

    drag.pointer("pointerdown", 400, 200);
    drag.pointer("pointermove", 400, 260);

    expect(drag.scale.setVisibleRange).not.toHaveBeenCalled();
  });

  it("follows a finger, but a second finger (pinch) ends the drag", () => {
    const drag = setup();
    cleanup = drag.detach;
    const touch = { pointerType: "touch" };

    drag.pointer("pointerdown", 400, 200, touch);
    drag.pointer("pointermove", 400, 220, touch);
    expect(drag.onAutoScaleOff).toHaveBeenCalledTimes(1);

    drag.pointer("pointerdown", 500, 200, { ...touch, pointerId: 2, isPrimary: false });
    drag.pointer("pointermove", 400, 300, touch);
    expect(drag.range()).toEqual({ from: 100, to: 200 });
  });

  it("stops listening when detached", () => {
    const drag = setup();

    drag.detach();
    drag.pointer("pointerdown", 400, 200);
    drag.pointer("pointermove", 400, 260);

    expect(drag.scale.setVisibleRange).not.toHaveBeenCalled();
  });

  it("shifts a range in its own units", () => {
    expect(shiftRange({ from: 1, to: 3 }, 0.5)).toEqual({ from: 1.5, to: 3.5 });
  });
});
