/**
 * Dragging the chart up or down moves the prices, as in TradingView. lightweight-charts shifts the
 * price scale during a drag only when its auto scaling is already off, so with auto scaling on a
 * drag moved the chart sideways only. Here a drag on the main pane that leaves its starting height
 * by a few pixels switches auto scaling off and moves the visible price range with the pointer;
 * the library keeps moving the time scale. With auto scaling already off, the library does both.
 */
import type { IChartApi, IRange } from "lightweight-charts";
import { transformPriceScale } from "./axis-wheel";

/** Vertical travel that turns a drag into a price move; below it a sideways drag keeps auto scaling. */
export const VERTICAL_THRESHOLD_PX = 6;

/** Moves a range by `delta` in its own units. */
export function shiftRange(range: IRange<number>, delta: number): IRange<number> {
  return { from: range.from + delta, to: range.to + delta };
}

type ScrollOptions = boolean | { pressedMouseMove: boolean; vertTouchDrag: boolean };

/** Whether the chart may be dragged now; a drawing gesture switches scrolling off while it runs. */
function dragEnabled(chart: IChartApi, touch: boolean): boolean {
  const option = chart.options().handleScroll as ScrollOptions;
  if (typeof option === "boolean") {
    return option;
  }
  return touch ? option.vertTouchDrag : option.pressedMouseMove;
}

type Drag = {
  pointerId: number;
  touch: boolean;
  /** Height in pixels the price range spans (the pane without its top and bottom margins). */
  span: number;
  pressY: number;
  /** Set once the drag moves the prices: where that began and the visible range at that moment. */
  origin: { y: number; range: IRange<number> } | null;
};

/**
 * Lets a drag on the main pane of `chart` move its prices. `onAutoScaleOff` runs when a drag has
 * switched auto scaling off. Returns the function that removes the listeners.
 */
export function attachPriceDrag(chart: IChartApi, container: HTMLElement, onAutoScaleOff: () => void): () => void {
  let drag: Drag | null = null;

  function end() {
    drag = null;
    window.removeEventListener("pointermove", move);
    window.removeEventListener("pointerup", release);
    window.removeEventListener("pointercancel", release);
  }

  function release(event: PointerEvent) {
    if (drag?.pointerId === event.pointerId) {
      end();
    }
  }

  function move(event: PointerEvent) {
    if (!drag || event.pointerId !== drag.pointerId) {
      return;
    }
    const scale = chart.priceScale("right");
    if (!drag.origin) {
      if (Math.abs(event.clientY - drag.pressY) < VERTICAL_THRESHOLD_PX) {
        return;
      }
      // Auto scaling kept fitting the prices while the drag went sideways; continue from that view.
      const range = scale.getVisibleRange();
      if (!range || !dragEnabled(chart, drag.touch)) {
        end();
        return;
      }
      drag.origin = { y: event.clientY, range };
    }
    const { span } = drag;
    const travel = event.clientY - drag.origin.y;
    // Every move is measured from the origin, so nothing drifts. Dragging down shows higher prices,
    // like the library's own price drag.
    const wasAuto = scale.options().autoScale;
    if (transformPriceScale(scale, (range) => shiftRange(range, (travel * (range.to - range.from)) / span), drag.origin.range) && wasAuto) {
      onAutoScaleOff();
    }
  }

  function press(event: PointerEvent) {
    if (drag && event.pointerId !== drag.pointerId) {
      // A second finger: a pinch, not a drag.
      end();
      return;
    }
    end();
    if (!event.isPrimary || event.button !== 0) {
      return;
    }
    const scale = chart.priceScale("right");
    if (!scale.options().autoScale) {
      return;
    }
    const rect = chart.panes()[0]?.getHTMLElement()?.getBoundingClientRect();
    const plotRight = rect ? rect.right - scale.width() : 0;
    if (!rect || event.clientY < rect.top || event.clientY >= rect.bottom || event.clientX < rect.left || event.clientX >= plotRight) {
      return;
    }
    const { top, bottom } = scale.options().scaleMargins;
    const span = rect.height * (1 - top - bottom);
    if (!(span > 0)) {
      return;
    }
    drag = { pointerId: event.pointerId, touch: event.pointerType === "touch", span, pressY: event.clientY, origin: null };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", release);
    window.addEventListener("pointercancel", release);
  }

  container.addEventListener("pointerdown", press, { capture: true });
  return () => {
    container.removeEventListener("pointerdown", press, { capture: true });
    end();
  };
}
