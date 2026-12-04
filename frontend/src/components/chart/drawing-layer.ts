/**
 * Draws chart drawings on the price pane and handles pointer input for them: placing new drawings
 * with the active tool (click, click-and-drag or freehand, also by touch), selecting, moving whole
 * drawings and dragging single anchors. While the user works on a drawing, chart panning and
 * zooming are paused so the gesture does not scroll the chart.
 */
import type {
  IChartApi,
  IPrimitivePaneRenderer,
  IPrimitivePaneView,
  ISeriesApi,
  ISeriesPrimitive,
  SeriesAttachedParameter,
  SeriesType,
  Time,
} from "lightweight-charts";
import { barAxis } from "@/components/chart/bar-axis";
import type { Candle } from "@/features/chart/types";
import type { Vec } from "@/features/drawings/geometry";
import { hitTestAll, MOUSE_TOLERANCE, TOUCH_TOLERANCE, type Hit } from "@/features/drawings/hit-test";
import { appendBrushPoint, createDrawing, moveDrawing, setAnchor } from "@/features/drawings/model";
import type { Projector } from "@/features/drawings/projection";
import { drawDrawing, type RenderLabels, type RenderTheme } from "@/features/drawings/render";
import { logicalToTime, timeToLogical } from "@/features/drawings/time-axis";
import { PLACEMENT, type Drawing, type DrawingKind, type DrawingPoint } from "@/features/drawings/types";

export type DrawingCallbacks = {
  /** A new drawing is complete. */
  onCreate: (drawing: Drawing) => void;
  /** An existing drawing was moved or reshaped. */
  onChange: (drawing: Drawing) => void;
  onSelect: (id: string | null) => void;
};

export type DrawingLayerState = {
  symbol: string;
  drawings: Drawing[];
  selectedId: string | null;
  hidden: boolean;
  tool: DrawingKind | null;
  magnet: boolean;
  candles: Candle[];
  barSeconds: number;
  formatPrice: (price: number) => string;
  labels: RenderLabels;
};

type Interaction =
  | { mode: "idle" }
  | { mode: "creating"; draft: Drawing; anchor: number; down: Vec; dragged: boolean }
  | { mode: "brushing"; draft: Drawing; last: Vec }
  | { mode: "dragging"; original: Drawing; current: Drawing; hit: Hit; start: DrawingPoint; down: Vec; moved: boolean };

/** Pointer travel (px) that turns a press into a drag. */
const DRAG_THRESHOLD = 4;
/** Minimum spacing (px) between freehand points. */
const BRUSH_SPACING = 3;

export class DrawingLayer {
  private series: ISeriesApi<SeriesType> | null = null;
  private requestUpdate: (() => void) | null = null;
  private state: DrawingLayerState | null = null;
  private interaction: Interaction = { mode: "idle" };
  private readonly primitive: ISeriesPrimitive<Time>;

  constructor(
    private readonly chart: IChartApi,
    private readonly container: HTMLElement,
    private readonly callbacks: DrawingCallbacks,
    private readonly theme: RenderTheme,
  ) {
    const renderer: IPrimitivePaneRenderer = {
      draw: (target) => target.useMediaCoordinateSpace(({ context }) => this.paint(context)),
    };
    const view: IPrimitivePaneView = { zOrder: () => "top", renderer: () => renderer };
    this.primitive = {
      attached: (parameters: SeriesAttachedParameter<Time>) => {
        this.requestUpdate = parameters.requestUpdate;
      },
      detached: () => {
        this.requestUpdate = null;
      },
      paneViews: () => [view],
    };
    container.addEventListener("pointerdown", this.onPointerDown, { capture: true });
    container.addEventListener("pointermove", this.onPointerMove, { capture: true });
    container.addEventListener("pointerup", this.onPointerUp, { capture: true });
    container.addEventListener("pointercancel", this.onPointerCancel, { capture: true });
  }

  /** (Re)attaches the drawings to the price series, e.g. after the chart style changed. */
  attachTo(series: ISeriesApi<SeriesType>): void {
    if (this.series === series) {
      return;
    }
    this.detach();
    this.series = series;
    series.attachPrimitive(this.primitive);
  }

  /** Takes the drawings off the price series; call before that series is removed. */
  detach(): void {
    this.cancel();
    this.series?.detachPrimitive(this.primitive);
    this.series = null;
  }

  update(state: DrawingLayerState): void {
    if (this.state && (state.symbol !== this.state.symbol || state.tool !== this.state.tool)) {
      this.cancel();
    }
    this.state = state;
    this.container.style.cursor = state.tool ? "crosshair" : "";
    this.requestUpdate?.();
  }

  /** Abandons a drawing in progress. */
  cancel(): void {
    if (this.interaction.mode !== "idle") {
      this.interaction = { mode: "idle" };
      this.setChartInteractive(true);
      this.requestUpdate?.();
    }
  }

  destroy(): void {
    this.detach();
    this.container.style.cursor = "";
    this.container.removeEventListener("pointerdown", this.onPointerDown, { capture: true });
    this.container.removeEventListener("pointermove", this.onPointerMove, { capture: true });
    this.container.removeEventListener("pointerup", this.onPointerUp, { capture: true });
    this.container.removeEventListener("pointercancel", this.onPointerCancel, { capture: true });
  }

  /** The projector for the current chart state, or null before data arrived. */
  projector(): Projector | null {
    const series = this.series;
    const state = this.state;
    if (!series || !state || state.candles.length === 0) {
      return null;
    }
    const times = state.candles.map((candle) => candle.time);
    const timeScale = this.chart.timeScale();
    // Anchors may lie between two bars (drawn on a shorter timeframe, or placed there).
    const axis = barAxis(timeScale);
    return {
      toScreen: (point) => {
        const y = series.priceToCoordinate(point.price);
        return axis === null || y === null ? null : { x: axis.toX(timeToLogical(times, point.time)), y };
      },
      width: timeScale.width(),
      height: this.chart.panes()[0]?.getHeight() ?? this.container.clientHeight,
      formatPrice: state.formatPrice,
      barSeconds: state.barSeconds,
      candles: state.candles,
    };
  }

  private paint(context: CanvasRenderingContext2D): void {
    const projector = this.projector();
    const state = this.state;
    if (!projector || !state || state.hidden) {
      return;
    }
    const interaction = this.interaction;
    const replacedId = interaction.mode === "dragging" ? interaction.current.id : null;
    for (const drawing of state.drawings) {
      if (!drawing.visible) {
        continue;
      }
      const shown = drawing.id === replacedId && interaction.mode === "dragging" ? interaction.current : drawing;
      drawDrawing(context, shown, projector, { selected: drawing.id === state.selectedId, theme: this.theme, labels: state.labels });
    }
    if (interaction.mode === "creating" || interaction.mode === "brushing") {
      drawDrawing(context, interaction.draft, projector, { selected: true, theme: this.theme, labels: state.labels });
    }
  }

  private readonly onPointerDown = (event: PointerEvent) => {
    const state = this.state;
    const projector = this.projector();
    if (!state || !projector || (event.pointerType === "mouse" && event.button !== 0)) {
      return;
    }
    const screen = this.localPoint(event);
    if (screen.x > projector.width || screen.y > projector.height) {
      return; // price axis, time axis or an indicator pane: leave it to the chart
    }
    if (this.interaction.mode === "creating") {
      this.take(event);
      this.advanceCreation(screen);
      return;
    }
    if (state.tool) {
      this.take(event);
      this.startCreation(state, state.tool, screen);
      return;
    }
    if (state.hidden) {
      return;
    }
    const tolerance = event.pointerType === "touch" ? TOUCH_TOLERANCE : MOUSE_TOLERANCE;
    const found = hitTestAll(state.drawings, projector, screen, tolerance);
    if (!found) {
      if (state.selectedId) {
        this.callbacks.onSelect(null);
      }
      return;
    }
    this.callbacks.onSelect(found.drawing.id);
    const start = found.drawing.locked ? null : this.toChartPoint(screen, false);
    if (!start) {
      return; // a locked drawing is only selected; the chart keeps the gesture
    }
    this.take(event);
    this.interaction = { mode: "dragging", original: found.drawing, current: found.drawing, hit: found.hit, start, down: screen, moved: false };
  };

  private readonly onPointerMove = (event: PointerEvent) => {
    const interaction = this.interaction;
    const screen = this.localPoint(event);
    if (interaction.mode === "idle") {
      this.updateHoverCursor(screen);
      return;
    }
    event.preventDefault();
    event.stopPropagation();
    const point = this.toChartPoint(screen, interaction.mode !== "brushing");
    if (!point) {
      return;
    }
    if (interaction.mode === "creating") {
      interaction.dragged ||= Math.hypot(screen.x - interaction.down.x, screen.y - interaction.down.y) > DRAG_THRESHOLD;
      interaction.draft = this.followPointer(interaction.draft, interaction.anchor, point);
    } else if (interaction.mode === "brushing") {
      if (Math.hypot(screen.x - interaction.last.x, screen.y - interaction.last.y) >= BRUSH_SPACING) {
        interaction.draft = appendBrushPoint(interaction.draft, point);
        interaction.last = screen;
      }
    } else {
      interaction.moved ||= Math.hypot(screen.x - interaction.down.x, screen.y - interaction.down.y) > DRAG_THRESHOLD;
      interaction.current =
        interaction.hit.type === "handle"
          ? setAnchor(interaction.original, interaction.hit.index, point)
          : moveDrawing(interaction.original, point.time - interaction.start.time, point.price - interaction.start.price);
    }
    this.requestUpdate?.();
  };

  private readonly onPointerUp = (event: PointerEvent) => {
    const interaction = this.interaction;
    if (interaction.mode === "idle") {
      return;
    }
    event.preventDefault();
    event.stopPropagation();
    if (interaction.mode === "brushing") {
      this.finish(interaction.draft.points.length >= 2 ? interaction.draft : null);
    } else if (interaction.mode === "dragging") {
      if (interaction.moved) {
        this.callbacks.onChange(interaction.current);
      }
      this.interaction = { mode: "idle" };
      this.setChartInteractive(true);
      this.requestUpdate?.();
    } else if (interaction.dragged) {
      if (PLACEMENT[interaction.draft.kind] === "pair") {
        // Click-and-drag placed both anchors in one gesture.
        this.finish(interaction.draft);
      } else {
        // Multi-point tools: releasing a drag fixes the anchor there, the next one follows the pointer.
        this.advanceCreation(this.localPoint(event));
      }
    }
  };

  private readonly onPointerCancel = () => this.cancel();

  private startCreation(state: DrawingLayerState, tool: DrawingKind, screen: Vec): void {
    const point = this.toChartPoint(screen, true);
    if (!point) {
      return;
    }
    const draft = createDrawing(tool, crypto.randomUUID(), state.symbol, point, state.barSeconds);
    const placement = PLACEMENT[tool];
    if (placement === "single") {
      this.finish(draft);
    } else if (placement === "freehand") {
      this.interaction = { mode: "brushing", draft, last: screen };
    } else {
      this.interaction = { mode: "creating", draft, anchor: 1, down: screen, dragged: false };
    }
  }

  /** Fixes the anchor that followed the pointer and moves on to the next one (click-by-click placement). */
  private advanceCreation(screen: Vec): void {
    const interaction = this.interaction;
    if (interaction.mode !== "creating") {
      return;
    }
    const point = this.toChartPoint(screen, true);
    if (point) {
      interaction.draft = this.followPointer(interaction.draft, interaction.anchor, point);
    }
    if (interaction.anchor + 1 >= interaction.draft.points.length) {
      this.finish(interaction.draft);
      return;
    }
    interaction.anchor += 1;
    interaction.down = screen;
    interaction.dragged = false;
  }

  /** Moves the current anchor - and all not yet placed ones - to the pointer. */
  private followPointer(draft: Drawing, anchor: number, point: DrawingPoint): Drawing {
    return { ...draft, points: draft.points.map((p, i) => (i >= anchor ? point : p)) };
  }

  private finish(drawing: Drawing | null): void {
    this.interaction = { mode: "idle" };
    this.setChartInteractive(true);
    if (drawing) {
      this.callbacks.onCreate(drawing);
    }
    this.requestUpdate?.();
  }

  /** Claims the gesture for drawing: the chart must not pan or zoom meanwhile. */
  private take(event: PointerEvent): void {
    event.preventDefault();
    event.stopPropagation();
    this.setChartInteractive(false);
    try {
      this.container.setPointerCapture(event.pointerId);
    } catch (error) {
      console.warn("Pointer capture unavailable", error);
    }
  }

  private setChartInteractive(interactive: boolean): void {
    this.chart.applyOptions({ handleScroll: interactive, handleScale: interactive });
  }

  private localPoint(event: PointerEvent): Vec {
    const rect = this.container.getBoundingClientRect();
    return { x: event.clientX - rect.left, y: event.clientY - rect.top };
  }

  /** Chart coordinates of a screen point; with the magnet on, snaps to the nearest bar's OHLC. */
  private toChartPoint(screen: Vec, allowMagnet: boolean): DrawingPoint | null {
    const series = this.series;
    const state = this.state;
    if (!series || !state || state.candles.length === 0) {
      return null;
    }
    const axis = barAxis(this.chart.timeScale());
    const price = series.coordinateToPrice(screen.y);
    if (axis === null || price === null) {
      return null;
    }
    // The position under the pointer with its fraction, so the anchor sits where it was put.
    const logical = axis.toLogical(screen.x);
    const times = state.candles.map((candle) => candle.time);
    if (allowMagnet && state.magnet) {
      const index = Math.max(0, Math.min(state.candles.length - 1, Math.round(logical)));
      const candle = state.candles[index];
      const nearest = [candle.open, candle.high, candle.low, candle.close].reduce((best, value) =>
        Math.abs(value - price) < Math.abs(best - price) ? value : best,
      );
      return { time: candle.time, price: nearest };
    }
    return { time: logicalToTime(times, logical), price };
  }

  private updateHoverCursor(screen: Vec): void {
    const state = this.state;
    const projector = this.projector();
    if (!state || !projector || state.tool || state.hidden) {
      return;
    }
    const over = hitTestAll(state.drawings, projector, screen, MOUSE_TOLERANCE);
    this.container.style.cursor = over ? (over.hit.type === "handle" ? "grab" : "pointer") : "";
  }
}
