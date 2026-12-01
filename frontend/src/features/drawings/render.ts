/**
 * Paints drawings on the chart canvas. All coordinates are CSS pixels of the drawing area.
 */
import { withAlpha } from "@/features/indicators/band-fill";
import { extendLine, fibPrices, measure, pitchforkLines, rewardRisk, type Vec } from "./geometry";
import { LABEL_FONT, LABEL_HEIGHT, LABEL_PADDING, labelWidth, screenPoints, type Projector } from "./projection";
import type { Drawing, LineStyleName } from "./types";

export type RenderTheme = { up: string; down: string; text: string; background: string; accent: string };

/** Texts the canvas shows; translated by the caller. */
export type RenderLabels = {
  target: string;
  stop: string;
  ratio: string;
  bars: (count: number) => string;
  duration: (seconds: number) => string;
  percent: (value: number) => string;
};

export type RenderOptions = { selected: boolean; theme: RenderTheme; labels: RenderLabels };

const DASH: Record<LineStyleName, number[]> = { solid: [], dashed: [6, 4], dotted: [2, 3] };
const FILL_ALPHA = 0.1;
const HANDLE_SIZE = 7;
const ARROW_HEAD = 10;
const CAPTION_OFFSET = 10;

export function drawDrawing(ctx: CanvasRenderingContext2D, drawing: Drawing, projector: Projector, options: RenderOptions): void {
  const points = screenPoints(drawing, projector);
  if (!points) {
    return;
  }
  ctx.save();
  ctx.strokeStyle = drawing.style.color;
  ctx.fillStyle = withAlpha(drawing.style.color, FILL_ALPHA);
  ctx.lineWidth = drawing.style.width;
  ctx.setLineDash(DASH[drawing.style.lineStyle]);
  ctx.font = LABEL_FONT;
  ctx.textBaseline = "middle";
  PAINTERS[drawing.kind](ctx, points, drawing, projector, options);
  if (drawing.kind !== "text" && drawing.text) {
    // Caption of any other drawing: centred above its first two anchors.
    const [a, b = a] = points;
    text(ctx, drawing.text, (a.x + b.x) / 2, Math.min(a.y, b.y) - CAPTION_OFFSET, "center", drawing.style.color);
  }
  ctx.restore();
  if (options.selected) {
    drawHandles(ctx, points, options.theme);
  }
}

type Painter = (ctx: CanvasRenderingContext2D, points: Vec[], drawing: Drawing, projector: Projector, options: RenderOptions) => void;

const PAINTERS: Record<Drawing["kind"], Painter> = {
  trendLine: (ctx, [a, b]) => line(ctx, a, b),
  ray: (ctx, [a, b], _d, pr) => line(ctx, ...extendLine(a, b, pr.width, pr.height, false, true)),
  extendedLine: (ctx, [a, b], _d, pr) => line(ctx, ...extendLine(a, b, pr.width, pr.height, true, true)),
  arrow: (ctx, [a, b]) => {
    line(ctx, a, b);
    const angle = Math.atan2(b.y - a.y, b.x - a.x);
    ctx.setLineDash([]);
    for (const side of [-1, 1]) {
      line(ctx, b, { x: b.x - ARROW_HEAD * Math.cos(angle + side * 0.45), y: b.y - ARROW_HEAD * Math.sin(angle + side * 0.45) });
    }
  },
  horizontalLine: (ctx, [a], d, pr, o) => {
    line(ctx, { x: 0, y: a.y }, { x: pr.width, y: a.y });
    label(ctx, pr.formatPrice(d.points[0].price), pr.width - 4, a.y, "right", d.style.color, o.theme);
  },
  horizontalRay: (ctx, [a], d, pr, o) => {
    line(ctx, a, { x: pr.width, y: a.y });
    label(ctx, pr.formatPrice(d.points[0].price), a.x + 4, a.y - LABEL_HEIGHT, "left", d.style.color, o.theme);
  },
  verticalLine: (ctx, [a], _d, pr) => line(ctx, { x: a.x, y: 0 }, { x: a.x, y: pr.height }),
  parallelChannel: (ctx, [a, b, c]) => {
    const offset = c.y - (a.y + (b.x === a.x ? 0 : ((b.y - a.y) / (b.x - a.x)) * (c.x - a.x)));
    const a2 = { x: a.x, y: a.y + offset };
    const b2 = { x: b.x, y: b.y + offset };
    polygon(ctx, [a, b, b2, a2]);
    line(ctx, a, b);
    line(ctx, a2, b2);
    ctx.setLineDash([4, 4]);
    line(ctx, { x: a.x, y: a.y + offset / 2 }, { x: b.x, y: b.y + offset / 2 });
  },
  pitchfork: (ctx, [handle, upper, lower], _d, pr) => {
    const lines = pitchforkLines(handle, upper, lower);
    line(ctx, ...extendLine(...lines.median, pr.width, pr.height, false, true));
    line(ctx, ...extendLine(...lines.upper, pr.width, pr.height, false, true));
    line(ctx, ...extendLine(...lines.lower, pr.width, pr.height, false, true));
    ctx.setLineDash([3, 3]);
    line(ctx, upper, lower);
  },
  fibRetracement: (ctx, [a, b], d, pr) => {
    const left = Math.min(a.x, b.x);
    const right = Math.max(a.x, b.x);
    const levels = fibPrices(d.points[0].price, d.points[1].price);
    // The first anchor is on screen (screenPoints succeeded), so its time always projects.
    const y = (price: number) => pr.toScreen({ time: d.points[0].time, price })?.y ?? a.y;
    levels.forEach(({ level, price }, i) => {
      const levelY = y(price);
      if (i > 0) {
        ctx.fillStyle = withAlpha(d.style.color, i % 2 === 0 ? 0.06 : 0.12);
        ctx.fillRect(left, Math.min(levelY, y(levels[i - 1].price)), right - left, Math.abs(levelY - y(levels[i - 1].price)));
      }
      line(ctx, { x: left, y: levelY }, { x: right, y: levelY });
      text(ctx, `${level} (${pr.formatPrice(price)})`, left + 4, levelY - 7, "left", d.style.color);
    });
    ctx.setLineDash([3, 3]);
    line(ctx, a, b);
  },
  rectangle: (ctx, [a, b]) => {
    ctx.fillRect(Math.min(a.x, b.x), Math.min(a.y, b.y), Math.abs(b.x - a.x), Math.abs(b.y - a.y));
    ctx.strokeRect(Math.min(a.x, b.x), Math.min(a.y, b.y), Math.abs(b.x - a.x), Math.abs(b.y - a.y));
  },
  ellipse: (ctx, [a, b]) => {
    ctx.beginPath();
    ctx.ellipse((a.x + b.x) / 2, (a.y + b.y) / 2, Math.abs(b.x - a.x) / 2, Math.abs(b.y - a.y) / 2, 0, 0, Math.PI * 2);
    ctx.fill();
    ctx.stroke();
  },
  brush: (ctx, points) => {
    ctx.lineJoin = "round";
    ctx.lineCap = "round";
    ctx.beginPath();
    points.forEach((p, i) => (i === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
    ctx.stroke();
  },
  text: (ctx, [a], d, _pr, o) => label(ctx, d.text || "…", a.x, a.y, "left", d.style.color, o.theme),
  measure: (ctx, [a, b], d, pr, o) => {
    const result = measure(d.points[0], d.points[1], pr.barSeconds);
    const color = result.priceChange >= 0 ? o.theme.up : o.theme.down;
    ctx.fillStyle = withAlpha(color, 0.15);
    ctx.strokeStyle = color;
    ctx.fillRect(Math.min(a.x, b.x), Math.min(a.y, b.y), Math.abs(b.x - a.x), Math.abs(b.y - a.y));
    line(ctx, { x: (a.x + b.x) / 2, y: a.y }, { x: (a.x + b.x) / 2, y: b.y });
    const sign = result.priceChange > 0 ? "+" : "";
    const change = `${sign}${pr.formatPrice(result.priceChange)} (${o.labels.percent(result.percent)})`;
    const span = `${o.labels.bars(result.bars)} · ${o.labels.duration(result.seconds)}`;
    const x = (a.x + b.x) / 2;
    const y = Math.max(a.y, b.y) + LABEL_HEIGHT;
    const caption = `${change} · ${span}`;
    if (labelWidth(caption) <= pr.width - 4) {
      label(ctx, caption, x, y, "center", color, o.theme, pr.width);
    } else {
      // Narrow chart (phone): price change and time span on two lines.
      label(ctx, change, x, y, "center", color, o.theme, pr.width);
      label(ctx, span, x, y + LABEL_HEIGHT + 2, "center", color, o.theme, pr.width);
    }
  },
  longPosition: (ctx, points, d, pr, o) => position(ctx, points, d, pr, o),
  shortPosition: (ctx, points, d, pr, o) => position(ctx, points, d, pr, o),
};

function position(ctx: CanvasRenderingContext2D, [entry, target, stop]: Vec[], d: Drawing, pr: Projector, o: RenderOptions): void {
  const left = Math.min(entry.x, target.x);
  const width = Math.abs(target.x - entry.x);
  ctx.setLineDash([]);
  ctx.fillStyle = withAlpha(o.theme.up, 0.18);
  ctx.fillRect(left, Math.min(entry.y, target.y), width, Math.abs(target.y - entry.y));
  ctx.fillStyle = withAlpha(o.theme.down, 0.18);
  ctx.fillRect(left, Math.min(entry.y, stop.y), width, Math.abs(stop.y - entry.y));
  ctx.strokeStyle = d.style.color;
  line(ctx, { x: left, y: entry.y }, { x: left + width, y: entry.y });
  const [entryPrice, targetPrice, stopPrice] = d.points.map((p) => p.price);
  const change = (price: number) => o.labels.percent(entryPrice === 0 ? 0 : ((price - entryPrice) / entryPrice) * 100);
  const right = left + width;
  label(ctx, `${o.labels.target} ${pr.formatPrice(targetPrice)} (${change(targetPrice)})`, right + 4, target.y, "left", o.theme.up, o.theme, pr.width);
  label(ctx, `${o.labels.stop} ${pr.formatPrice(stopPrice)} (${change(stopPrice)})`, right + 4, stop.y, "left", o.theme.down, o.theme, pr.width);
  label(ctx, `${o.labels.ratio} ${rewardRisk(entryPrice, targetPrice, stopPrice).toFixed(2)}`, right + 4, entry.y, "left", d.style.color, o.theme, pr.width);
}

function line(ctx: CanvasRenderingContext2D, a: Vec, b: Vec): void {
  ctx.beginPath();
  ctx.moveTo(a.x, a.y);
  ctx.lineTo(b.x, b.y);
  ctx.stroke();
}

function polygon(ctx: CanvasRenderingContext2D, points: Vec[]): void {
  ctx.beginPath();
  points.forEach((p, i) => (i === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
  ctx.closePath();
  ctx.fill();
}

function text(ctx: CanvasRenderingContext2D, value: string, x: number, y: number, align: CanvasTextAlign, color: string): void {
  ctx.save();
  ctx.setLineDash([]);
  ctx.fillStyle = color;
  ctx.textAlign = align;
  ctx.fillText(value, x, y);
  ctx.restore();
}

/**
 * Text on a small background box, aligned left/center/right at x. With `areaWidth`, the box is
 * kept inside the drawing area instead of running under the price axis.
 */
function label(
  ctx: CanvasRenderingContext2D,
  value: string,
  x: number,
  y: number,
  align: "left" | "center" | "right",
  color: string,
  theme: RenderTheme,
  areaWidth?: number,
): void {
  const width = labelWidth(value);
  const preferred = align === "left" ? x : align === "center" ? x - width / 2 : x - width;
  const left = areaWidth === undefined ? preferred : Math.max(2, Math.min(preferred, areaWidth - width - 2));
  ctx.save();
  ctx.setLineDash([]);
  ctx.fillStyle = withAlpha(theme.background.startsWith("#") ? theme.background : "#07090d", 0.85);
  ctx.fillRect(left, y - LABEL_HEIGHT / 2, width, LABEL_HEIGHT);
  ctx.strokeStyle = color;
  ctx.lineWidth = 1;
  ctx.strokeRect(left, y - LABEL_HEIGHT / 2, width, LABEL_HEIGHT);
  ctx.fillStyle = color;
  ctx.textAlign = "left";
  ctx.fillText(value, left + LABEL_PADDING, y);
  ctx.restore();
}

function drawHandles(ctx: CanvasRenderingContext2D, points: Vec[], theme: RenderTheme): void {
  ctx.save();
  ctx.setLineDash([]);
  ctx.lineWidth = 1.5;
  for (const point of points) {
    ctx.fillStyle = theme.background;
    ctx.strokeStyle = theme.accent;
    ctx.fillRect(point.x - HANDLE_SIZE / 2, point.y - HANDLE_SIZE / 2, HANDLE_SIZE, HANDLE_SIZE);
    ctx.strokeRect(point.x - HANDLE_SIZE / 2, point.y - HANDLE_SIZE / 2, HANDLE_SIZE, HANDLE_SIZE);
  }
  ctx.restore();
}
