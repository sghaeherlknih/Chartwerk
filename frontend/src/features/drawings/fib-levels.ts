/**
 * The levels of the Fibonacci tools. A drawing without a list of its own shows the defaults; the
 * user can change the values, hide levels, give a level its own colour and add or remove levels.
 * The list is stored with the drawing and checked by the backend.
 */
import { FIB_EXTENSION_LEVELS, FIB_FAN_LEVELS, FIB_LEVELS, FIB_TIME_ZONES } from "./geometry";
import type { Drawing, DrawingKind, FibLevel } from "./types";

export const FIB_LEVEL_KINDS = ["fibRetracement", "fibExtension", "fibFan", "fibTimeZone"] as const satisfies readonly DrawingKind[];
export type FibLevelKind = (typeof FIB_LEVEL_KINDS)[number];

/** Upper bounds of the levels per drawing and of a level's value (both match the backend). */
export const MAX_FIB_LEVELS = 24;
export const MAX_FIB_LEVEL_VALUE = 1000;

const SHOWN: Record<FibLevelKind, readonly number[]> = {
  fibRetracement: FIB_LEVELS,
  fibExtension: FIB_EXTENSION_LEVELS,
  fibFan: FIB_FAN_LEVELS,
  fibTimeZone: FIB_TIME_ZONES,
};

/** Levels in the default list that start hidden, ready to be switched on. */
const HIDDEN: Record<FibLevelKind, readonly number[]> = {
  fibRetracement: [1.272, 1.618, 2.618, 3.618, 4.236],
  fibExtension: [3.618, 4.236],
  fibFan: [],
  fibTimeZone: [],
};

const COLOR_PATTERN = /^#[0-9a-fA-F]{6}$/;

export function hasFibLevels(kind: DrawingKind): kind is FibLevelKind {
  return (FIB_LEVEL_KINDS as readonly DrawingKind[]).includes(kind);
}

export function defaultFibLevels(kind: FibLevelKind): FibLevel[] {
  return [...SHOWN[kind].map((value) => ({ value, visible: true })), ...HIDDEN[kind].map((value) => ({ value, visible: false }))];
}

/** The levels of a drawing: its own list, else the defaults. */
export function fibLevelsOf(drawing: Drawing): FibLevel[] {
  return hasFibLevels(drawing.kind) ? (drawing.levels ?? defaultFibLevels(drawing.kind)) : [];
}

/** The levels a drawing shows, smallest first, each with the colour it is drawn in. */
export function shownFibLevels(drawing: Drawing): { value: number; color: string }[] {
  return fibLevelsOf(drawing)
    .filter((level) => level.visible)
    .map((level) => ({ value: level.value, color: level.color ?? drawing.style.color }))
    .sort((a, b) => a.value - b.value);
}

/** True when the list equals the defaults of the kind, so the drawing need not store it. */
export function isDefaultFibLevels(kind: FibLevelKind, levels: readonly FibLevel[]): boolean {
  const defaults = defaultFibLevels(kind);
  return levels.length === defaults.length && levels.every((level, i) => level.value === defaults[i].value && level.visible === defaults[i].visible && level.color === undefined);
}

/** Levels loaded from the backend if valid; undefined stands for the defaults. */
export function sanitizeFibLevels(kind: DrawingKind, raw: unknown): FibLevel[] | undefined {
  if (!hasFibLevels(kind) || !Array.isArray(raw) || raw.length === 0 || raw.length > MAX_FIB_LEVELS) {
    return undefined;
  }
  const levels: FibLevel[] = [];
  for (const entry of raw) {
    const level = entry as Partial<FibLevel> | null;
    if (typeof level?.value !== "number" || !Number.isFinite(level.value) || Math.abs(level.value) > MAX_FIB_LEVEL_VALUE) {
      return undefined;
    }
    const color = typeof level.color === "string" && COLOR_PATTERN.test(level.color) ? { color: level.color } : {};
    levels.push({ value: level.value, visible: level.visible !== false, ...color });
  }
  return levels;
}
