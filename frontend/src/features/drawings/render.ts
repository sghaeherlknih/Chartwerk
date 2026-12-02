/**
 * Paints drawings on the chart canvas. All coordinates are CSS pixels of the drawing area.
 */
import { withAlpha } from "@/features/indicators/band-fill";
import {
  extendLine,
  fibExtensionPrices,
  fibFanTargets,
  fibPrices,
  fibTimeZoneXs,
  GANN_BOX_LEVELS,
  gannFanTargets,
  legRatio,
  measure,
  pitchforkLines,
  rewardRisk,
  screenAngle,
  type Vec,
} from "./geometry";
import { shownFibLevels } from "./fib-levels";
import { LABEL_FONT, LABEL_HEIGHT, LABEL_PADDING, labelWidth, screenPoints, type Projector } from "./projection";
import { calloutBox, handlePoints, highlighterWidth, MIN_EXTENSION_SPAN, priceLabelBox, PROFILE_WIDTH_SHARE, profileShape, regressionShape, vwapPath } from "./shapes";
import { PLACEMENT, TEXT_KINDS, type Drawing, type LineStyleName } from "./types";

export type RenderTheme = { up: string; down: string; text: string; background: string; accent: string };

/** Texts the canvas shows; translated by the caller. */
export type RenderLabels = {
  target: string;
  stop: string;
  ratio: string;
  leftShoulder: string;
  head: string;
  rightShoulder: string;
  bars: (count: number) => string;
  duration: (seconds: number) => string;
  percent: (value: number) => string;
  angle: (degrees: number) => string;
};

export type RenderOptions = { selected: boolean; theme: RenderTheme; labels: RenderLabels };

const DASH: Record<LineStyleName, number[]> = { solid: [], dashed: [6, 4], dotted: [2, 3] };
const FILL_ALPHA = 0.1;
const HIGHLIGHT_ALPHA = 0.35;
const HANDLE_SIZE = 7;
const ARROW_HEAD = 10;
const CAPTION_OFFSET = 10;
/** Distance of a pattern point's name from the point. */
const POINT_LABEL_OFFSET = 12;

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
  if (!TEXT_KINDS.includes(drawing.kind) && drawing.text) {
    // Caption of any other drawing: centred above its first two anchors.
    const [a, b = a] = points;
    text(ctx, drawing.text, (a.x + b.x) / 2, Math.min(a.y, b.y) - CAPTION_OFFSET, "center", drawing.style.color);
  }
  ctx.restore();
  if (options.selected) {
    if (PLACEMENT[drawing.kind] === "freehand") {
      // A stroke has no draggable anchors; a frame shows the selection instead.
      drawSelectionFrame(ctx, points, options.theme);
    } else {
      drawHandles(ctx, handlePoints(drawing, points, projector), options.theme);
    }
  }
}

type Painter = (ctx: CanvasRenderingContext2D, points: Vec[], drawing: Drawing, projector: Projector, options: RenderOptions) => void;

const PAINTERS: Record<Drawing["kind"], Painter> = {
  trendLine: (ctx, [a, b]) => line(ctx, a, b),
  ray: (ctx, [a, b], _d, pr) => line(ctx, ...extendLine(a, b, pr.width, pr.height, false, true)),
  extendedLine: (ctx, [a, b], _d, pr) => line(ctx, ...extendLine(a, b, pr.width, pr.height, true, true)),
  infoLine: (ctx, [a, b], d, pr, o) => {
    line(ctx, a, b);
    const result = measure(d.points[0], d.points[1], pr.barSeconds);
    const sign = result.priceChange > 0 ? "+" : "";
    const lines = [
      `${sign}${pr.formatPrice(result.priceChange)} (${o.labels.percent(result.percent)})`,
      `${o.labels.bars(result.bars)} · ${o.labels.duration(result.seconds)} · ${o.labels.angle(screenAngle(a, b))}`,
    ];
    // Below the end point when the line falls, above it when it rises.
    const step = LABEL_HEIGHT + 2;
    const firstY = b.y >= a.y ? b.y + step : b.y - 2 * step;
    lines.forEach((value, i) => label(ctx, value, b.x, firstY + i * step, "center", d.style.color, o.theme, pr.width));
  },
  trendAngle: (ctx, [a, b], d, pr, o) => {
    line(ctx, a, b);
    const radius = Math.max(12, Math.min(40, Math.hypot(b.x - a.x, b.y - a.y) / 2));
    const theta = Math.atan2(b.y - a.y, b.x - a.x);
    ctx.setLineDash([3, 3]);
    line(ctx, a, { x: a.x + Math.max(radius + 10, Math.abs(b.x - a.x)), y: a.y });
    ctx.beginPath();
    ctx.arc(a.x, a.y, radius, 0, theta, theta < 0);
    ctx.stroke();
    label(ctx, o.labels.angle(screenAngle(a, b)), a.x + radius + 6, a.y + (theta < 0 ? -1 : 1) * (LABEL_HEIGHT / 2 + 2), "left", d.style.color, o.theme, pr.width);
  },
  arrow: (ctx, [a, b]) => {
    line(ctx, a, b);
    arrowHead(ctx, a, b);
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
  crossLine: (ctx, [a], d, pr, o) => {
    line(ctx, { x: 0, y: a.y }, { x: pr.width, y: a.y });
    line(ctx, { x: a.x, y: 0 }, { x: a.x, y: pr.height });
    label(ctx, pr.formatPrice(d.points[0].price), pr.width - 4, a.y, "right", d.style.color, o.theme);
  },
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
  regressionChannel: (ctx, [a, b], d, pr) => {
    const shape = regressionShape(d, [a, b], pr);
    if (!shape) {
      // Fewer than two bars between the anchors: nothing to fit yet.
      ctx.setLineDash([4, 4]);
      line(ctx, a, b);
      return;
    }
    polygon(ctx, [shape.upper[0], shape.upper[1], shape.lower[1], shape.lower[0]]);
    line(ctx, ...shape.upper);
    line(ctx, ...shape.lower);
    ctx.setLineDash([4, 4]);
    line(ctx, ...shape.center);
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
    const levels = shownFibLevels(d);
    const prices = fibPrices(d.points[0].price, d.points[1].price, levels.map((level) => level.value));
    fibLevels(ctx, prices.map((entry, i) => ({ ...entry, color: levels[i].color })), Math.min(a.x, b.x), Math.max(a.x, b.x), d, pr);
    ctx.setLineDash([3, 3]);
    line(ctx, a, b);
  },
  fibExtension: (ctx, [a, b, c], d, pr) => {
    const span = Math.max(Math.abs(b.x - a.x), MIN_EXTENSION_SPAN);
    const levels = shownFibLevels(d);
    const prices = fibExtensionPrices(d.points[0].price, d.points[1].price, d.points[2].price, levels.map((level) => level.value));
    fibLevels(ctx, prices.map((entry, i) => ({ ...entry, color: levels[i].color })), c.x, c.x + span, d, pr);
    ctx.setLineDash([3, 3]);
    path(ctx, [a, b, c]);
  },
  fibTimeZone: (ctx, [a, b], d, pr) => {
    const levels = shownFibLevels(d);
    fibTimeZoneXs(a.x, b.x, pr.width, levels.map((level) => level.value)).forEach(({ zone, x }, i) => {
      ctx.strokeStyle = levels[i].color;
      line(ctx, { x, y: 0 }, { x, y: pr.height });
      text(ctx, String(zone), x + 3, 10, "left", levels[i].color);
    });
    ctx.strokeStyle = d.style.color;
    ctx.setLineDash([3, 3]);
    line(ctx, a, b);
  },
  fibFan: (ctx, [a, b], d, pr) => {
    const levels = shownFibLevels(d);
    fibFanTargets(a, b, levels.map((level) => level.value)).forEach(({ level, point }, i) => {
      ctx.strokeStyle = levels[i].color;
      line(ctx, ...extendLine(a, point, pr.width, pr.height, false, true));
      text(ctx, String(level), b.x + 4, point.y, "left", levels[i].color);
    });
    ctx.strokeStyle = d.style.color;
    ctx.setLineDash([3, 3]);
    line(ctx, { x: b.x, y: a.y }, b);
  },
  gannFan: (ctx, [a, b], d, pr) => {
    for (const { label: name, point } of gannFanTargets(a, b)) {
      const [, end] = extendLine(a, point, pr.width, pr.height, false, true);
      line(ctx, a, end);
      // The name sits near where the ray leaves the chart, so steep and flat rays both show one.
      const length = Math.hypot(end.x - a.x, end.y - a.y);
      const back = length > 40 ? (length - 24) / length : 1;
      text(ctx, name, a.x + (end.x - a.x) * back, a.y + (end.y - a.y) * back, "center", d.style.color);
    }
  },
  gannBox: (ctx, [a, b], d) => {
    const left = Math.min(a.x, b.x);
    const top = Math.min(a.y, b.y);
    const right = Math.max(a.x, b.x);
    const bottom = Math.max(a.y, b.y);
    ctx.fillRect(left, top, right - left, bottom - top);
    ctx.strokeRect(left, top, right - left, bottom - top);
    ctx.setLineDash([2, 3]);
    for (const level of GANN_BOX_LEVELS.slice(1, -1)) {
      const x = a.x + (b.x - a.x) * level;
      const y = a.y + (b.y - a.y) * level;
      line(ctx, { x, y: top }, { x, y: bottom });
      line(ctx, { x: left, y }, { x: right, y });
      text(ctx, String(level), x, bottom + 8, "center", d.style.color);
      text(ctx, String(level), left - 4, y, "right", d.style.color);
    }
    ctx.setLineDash([]);
    line(ctx, a, b);
    line(ctx, { x: a.x, y: b.y }, { x: b.x, y: a.y });
  },
  xabcd: (ctx, points, d, _pr, o) => {
    const [x, a, b, c, end] = points;
    polygon(ctx, [x, a, b]);
    polygon(ctx, [b, c, end]);
    path(ctx, points);
    const [px, pa, pb, pc, pd] = d.points.map((p) => p.price);
    ctx.setLineDash([4, 4]);
    ratioLine(ctx, x, b, legRatio(px, pa, pb), d, o);
    ratioLine(ctx, a, c, legRatio(pa, pb, pc), d, o);
    ratioLine(ctx, b, end, legRatio(pb, pc, pd), d, o);
    ratioLine(ctx, x, end, legRatio(px, pa, pd), d, o);
    pointNames(ctx, points, ["X", "A", "B", "C", "D"], d.style.color);
  },
  abcd: (ctx, points, d, _pr, o) => {
    const [a, b, c, end] = points;
    path(ctx, points);
    const [pa, pb, pc, pd] = d.points.map((p) => p.price);
    ctx.setLineDash([4, 4]);
    ratioLine(ctx, a, c, legRatio(pa, pb, pc), d, o);
    ratioLine(ctx, b, end, legRatio(pb, pc, pd), d, o);
    pointNames(ctx, points, ["A", "B", "C", "D"], d.style.color);
  },
  headShoulders: (ctx, points, d, _pr, o) => {
    const [start, leftShoulder, neck1, head, neck2, rightShoulder, end] = points;
    polygon(ctx, [start, leftShoulder, neck1]);
    polygon(ctx, [neck1, head, neck2]);
    polygon(ctx, [neck2, rightShoulder, end]);
    path(ctx, points);
    // Neckline through both troughs, across the whole pattern.
    ctx.setLineDash([4, 4]);
    if (neck1.x === neck2.x) {
      line(ctx, neck1, neck2);
    } else {
      const slope = (neck2.y - neck1.y) / (neck2.x - neck1.x);
      const left = Math.min(start.x, neck1.x);
      const right = Math.max(end.x, neck2.x);
      line(ctx, { x: left, y: neck1.y + slope * (left - neck1.x) }, { x: right, y: neck1.y + slope * (right - neck1.x) });
    }
    pointNames(ctx, points, ["", o.labels.leftShoulder, "", o.labels.head, "", o.labels.rightShoulder, ""], d.style.color);
  },
  elliottImpulse: (ctx, points, d) => {
    path(ctx, points);
    pointNames(ctx, points, ["(0)", "(1)", "(2)", "(3)", "(4)", "(5)"], d.style.color);
  },
  elliottCorrection: (ctx, points, d) => {
    path(ctx, points);
    pointNames(ctx, points, ["(0)", "(A)", "(B)", "(C)"], d.style.color);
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
  circle: (ctx, [a, b]) => {
    ctx.beginPath();
    ctx.arc(a.x, a.y, Math.hypot(b.x - a.x, b.y - a.y), 0, Math.PI * 2);
    ctx.fill();
    ctx.stroke();
  },
  triangle: (ctx, points) => {
    polygon(ctx, points);
    ctx.stroke();
  },
  brush: (ctx, points) => {
    ctx.lineJoin = "round";
    ctx.lineCap = "round";
    path(ctx, points);
  },
  highlighter: (ctx, points, d) => {
    ctx.setLineDash([]);
    ctx.lineJoin = "round";
    ctx.lineCap = "round";
    ctx.strokeStyle = withAlpha(d.style.color, HIGHLIGHT_ALPHA);
    ctx.lineWidth = highlighterWidth(d.style.width);
    path(ctx, points);
  },
  text: (ctx, [a], d, _pr, o) => label(ctx, d.text || "…", a.x, a.y, "left", d.style.color, o.theme),
  callout: (ctx, [a, b], d, _pr, o) => {
    ctx.setLineDash([]);
    line(ctx, a, b);
    dot(ctx, a, d.style.color);
    const box = calloutBox(a, b, d.text);
    label(ctx, d.text || "…", box.left, b.y, "left", d.style.color, o.theme);
  },
  priceLabel: (ctx, [a], d, pr, o) => {
    const value = pr.formatPrice(d.points[0].price);
    const box = priceLabelBox(a, value);
    ctx.setLineDash([]);
    ctx.lineWidth = 1;
    line(ctx, a, { x: box.left, y: box.top + box.height / 2 });
    dot(ctx, a, d.style.color);
    label(ctx, value, box.left, box.top + box.height / 2, "left", d.style.color, o.theme);
  },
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
  priceRange: (ctx, [a, b], d, pr, o) => {
    const left = Math.min(a.x, b.x);
    const right = Math.max(a.x, b.x);
    ctx.fillRect(left, Math.min(a.y, b.y), right - left, Math.abs(b.y - a.y));
    line(ctx, { x: left, y: a.y }, { x: right, y: a.y });
    line(ctx, { x: left, y: b.y }, { x: right, y: b.y });
    const middle = (left + right) / 2;
    ctx.setLineDash([]);
    line(ctx, { x: middle, y: a.y }, { x: middle, y: b.y });
    arrowHead(ctx, { x: middle, y: a.y }, { x: middle, y: b.y });
    const result = measure(d.points[0], d.points[1], pr.barSeconds);
    const sign = result.priceChange > 0 ? "+" : "";
    const y = b.y + (b.y >= a.y ? 1 : -1) * LABEL_HEIGHT;
    label(ctx, `${sign}${pr.formatPrice(result.priceChange)} (${o.labels.percent(result.percent)})`, middle, y, "center", d.style.color, o.theme, pr.width);
  },
  dateRange: (ctx, [a, b], d, pr, o) => {
    const top = Math.min(a.y, b.y);
    const bottom = Math.max(a.y, b.y);
    ctx.fillRect(Math.min(a.x, b.x), top, Math.abs(b.x - a.x), bottom - top);
    line(ctx, { x: a.x, y: top }, { x: a.x, y: bottom });
    line(ctx, { x: b.x, y: top }, { x: b.x, y: bottom });
    const middle = (top + bottom) / 2;
    ctx.setLineDash([]);
    line(ctx, { x: a.x, y: middle }, { x: b.x, y: middle });
    arrowHead(ctx, { x: a.x, y: middle }, { x: b.x, y: middle });
    const result = measure(d.points[0], d.points[1], pr.barSeconds);
    label(ctx, `${o.labels.bars(result.bars)} · ${o.labels.duration(result.seconds)}`, (a.x + b.x) / 2, bottom + LABEL_HEIGHT, "center", d.style.color, o.theme, pr.width);
  },
  longPosition: (ctx, points, d, pr, o) => position(ctx, points, d, pr, o),
  shortPosition: (ctx, points, d, pr, o) => position(ctx, points, d, pr, o),
  anchoredVwap: (ctx, _points, d, pr, o) => {
    const vwap = vwapPath(d, pr);
    if (!vwap) {
      return;
    }
    ctx.lineJoin = "round";
    path(ctx, vwap);
    const end = vwap[vwap.length - 1];
    label(ctx, "VWAP", end.x + 4, end.y, "left", d.style.color, o.theme, pr.width);
  },
  volumeProfile: (ctx, points, d, pr, o) => {
    const shape = profileShape(d, points, pr);
    if (!shape) {
      // No volume between the anchors (yet): show the range being chosen.
      ctx.setLineDash([4, 4]);
      line(ctx, points[0], points[1]);
      return;
    }
    const width = shape.right - shape.left;
    ctx.fillStyle = withAlpha(d.style.color, 0.05);
    ctx.fillRect(shape.left, shape.top, width, shape.bottom - shape.top);
    const longest = width * PROFILE_WIDTH_SHARE;
    for (const row of shape.rows) {
      const total = row.up + row.down;
      if (total <= 0) {
        continue;
      }
      const length = (total / shape.maxVolume) * longest;
      const upLength = (length * row.up) / total;
      const height = Math.max(1, row.bottom - row.top - 1);
      const alpha = row.inValueArea ? 0.55 : 0.25;
      ctx.fillStyle = withAlpha(o.theme.up, alpha);
      ctx.fillRect(shape.left, row.top, upLength, height);
      ctx.fillStyle = withAlpha(o.theme.down, alpha);
      ctx.fillRect(shape.left + upLength, row.top, length - upLength, height);
    }
    ctx.lineWidth = 1;
    ctx.setLineDash([3, 3]);
    ctx.strokeRect(shape.left, shape.top, width, shape.bottom - shape.top);
    ctx.lineWidth = d.style.width;
    ctx.setLineDash([]);
    line(ctx, { x: shape.left, y: shape.poc }, { x: shape.right, y: shape.poc });
  },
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
  // Labels centred on the box, target and stop just outside their edges, so the anchor handles
  // (left on the entry, right on target and stop) never cover the text.
  const middle = left + width / 2;
  const outside = (edge: number) => edge + Math.sign(edge - entry.y || -1) * (LABEL_HEIGHT / 2 + 3);
  label(ctx, `${o.labels.target} ${pr.formatPrice(targetPrice)} (${change(targetPrice)})`, middle, outside(target.y), "center", o.theme.up, o.theme, pr.width);
  label(ctx, `${o.labels.stop} ${pr.formatPrice(stopPrice)} (${change(stopPrice)})`, middle, outside(stop.y), "center", o.theme.down, o.theme, pr.width);
  label(ctx, `${o.labels.ratio} ${rewardRisk(entryPrice, targetPrice, stopPrice).toFixed(2)}`, middle, entry.y, "center", d.style.color, o.theme, pr.width);
}

/**
 * Horizontal Fibonacci levels from left to right with alternating fills and "level (price)" labels,
 * each in its own colour (the fill below a level takes that level's colour).
 */
function fibLevels(
  ctx: CanvasRenderingContext2D,
  levels: { level: number; price: number; color: string }[],
  left: number,
  right: number,
  d: Drawing,
  pr: Projector,
): void {
  // The first anchor is on screen (screenPoints succeeded), so its time always projects.
  const time = d.points[0].time;
  const ys = levels.map(({ price }) => pr.toScreen({ time, price })?.y ?? null);
  levels.forEach(({ level, price, color }, i) => {
    const y = ys[i];
    if (y === null) {
      return;
    }
    const previous = i > 0 ? ys[i - 1] : null;
    if (previous !== null) {
      ctx.fillStyle = withAlpha(color, i % 2 === 0 ? 0.06 : 0.12);
      ctx.fillRect(left, Math.min(y, previous), right - left, Math.abs(y - previous));
    }
    ctx.strokeStyle = color;
    line(ctx, { x: left, y }, { x: right, y });
    // Keep the labels readable when the left part of the drawing is scrolled out of view.
    text(ctx, `${level} (${pr.formatPrice(price)})`, Math.max(left, 0) + 4, y - 7, "left", color);
  });
  ctx.strokeStyle = d.style.color;
}

/** A dashed connection between two pattern points with the ratio of the legs at its middle. */
function ratioLine(ctx: CanvasRenderingContext2D, from: Vec, to: Vec, ratio: number | null, d: Drawing, o: RenderOptions): void {
  line(ctx, from, to);
  if (ratio !== null && Number.isFinite(ratio)) {
    label(ctx, ratio.toFixed(3), (from.x + to.x) / 2, (from.y + to.y) / 2, "center", d.style.color, o.theme);
  }
}

/** Names next to pattern points: above a peak, below a trough. Empty names are skipped. */
function pointNames(ctx: CanvasRenderingContext2D, points: Vec[], names: string[], color: string): void {
  points.forEach((point, i) => {
    const name = names[i];
    if (!name) {
      return;
    }
    const neighbours = [points[i - 1], points[i + 1]].filter((neighbour): neighbour is Vec => neighbour !== undefined);
    const peak = neighbours.every((neighbour) => point.y <= neighbour.y);
    text(ctx, name, point.x, point.y + (peak ? -POINT_LABEL_OFFSET : POINT_LABEL_OFFSET), "center", color);
  });
}

function line(ctx: CanvasRenderingContext2D, a: Vec, b: Vec): void {
  ctx.beginPath();
  ctx.moveTo(a.x, a.y);
  ctx.lineTo(b.x, b.y);
  ctx.stroke();
}

/** Strokes the open path through `points`. */
function path(ctx: CanvasRenderingContext2D, points: Vec[]): void {
  ctx.beginPath();
  points.forEach((p, i) => (i === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
  ctx.stroke();
}

/** Fills the closed polygon; the current path stays set, so a following stroke() outlines it. */
function polygon(ctx: CanvasRenderingContext2D, points: Vec[]): void {
  ctx.beginPath();
  points.forEach((p, i) => (i === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
  ctx.closePath();
  ctx.fill();
}

function arrowHead(ctx: CanvasRenderingContext2D, from: Vec, to: Vec): void {
  if (from.x === to.x && from.y === to.y) {
    return;
  }
  const angle = Math.atan2(to.y - from.y, to.x - from.x);
  ctx.save();
  ctx.setLineDash([]);
  for (const side of [-1, 1]) {
    line(ctx, to, { x: to.x - ARROW_HEAD * Math.cos(angle + side * 0.45), y: to.y - ARROW_HEAD * Math.sin(angle + side * 0.45) });
  }
  ctx.restore();
}

function dot(ctx: CanvasRenderingContext2D, at: Vec, color: string): void {
  ctx.save();
  ctx.fillStyle = color;
  ctx.beginPath();
  ctx.arc(at.x, at.y, 2.5, 0, Math.PI * 2);
  ctx.fill();
  ctx.restore();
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

function drawSelectionFrame(ctx: CanvasRenderingContext2D, points: Vec[], theme: RenderTheme): void {
  const xs = points.map((p) => p.x);
  const ys = points.map((p) => p.y);
  const pad = 4;
  ctx.save();
  ctx.setLineDash([3, 3]);
  ctx.lineWidth = 1;
  ctx.strokeStyle = theme.accent;
  ctx.strokeRect(Math.min(...xs) - pad, Math.min(...ys) - pad, Math.max(...xs) - Math.min(...xs) + 2 * pad, Math.max(...ys) - Math.min(...ys) + 2 * pad);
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
