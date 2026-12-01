"use client";

/**
 * Bar replay: the chart shows the bars only up to a point in the past and moves forward bar by
 * bar, by hand or playing at a chosen speed. The point is stored as a bar time, so it stays put
 * when older history is loaded in front.
 */
import { useCallback, useEffect, useMemo, useState } from "react";
import type { Candle } from "./types";

/** Playback speeds in bars per second. */
export const REPLAY_SPEEDS = [1, 2, 5, 10] as const;
export type ReplaySpeed = (typeof REPLAY_SPEEDS)[number];

/** Bars shown before the first one replayed when replay starts without a chosen point. */
export const DEFAULT_REPLAY_BARS_BACK = 100;

export type Replay = {
  active: boolean;
  /** Waiting for a click on the chart that sets the start point. */
  picking: boolean;
  playing: boolean;
  speed: ReplaySpeed;
  /** Bars to show: all while inactive, otherwise those up to the replay point. */
  candles: Candle[];
  /** True when the replay point is the newest bar. */
  atEnd: boolean;
  start: () => void;
  stop: () => void;
  pick: () => void;
  /** Sets the replay point to the bar at or before `time` (from a chart click). */
  pickTime: (time: number) => void;
  togglePlay: () => void;
  stepForward: () => void;
  stepBack: () => void;
  setSpeed: (speed: ReplaySpeed) => void;
};

type State = { active: boolean; picking: boolean; playing: boolean; speed: ReplaySpeed; time: number | null };

/** Index of the last bar at or before `time` (-1 if none). */
function lastIndexAtOrBefore(candles: readonly Candle[], time: number): number {
  let low = 0;
  let high = candles.length - 1;
  let found = -1;
  while (low <= high) {
    const middle = (low + high) >> 1;
    if (candles[middle].time <= time) {
      found = middle;
      low = middle + 1;
    } else {
      high = middle - 1;
    }
  }
  return found;
}

export function useReplay(all: Candle[], resetKey: string): Replay {
  const [state, setState] = useState<State & { key: string }>({ key: resetKey, active: false, picking: false, playing: false, speed: 1, time: null });
  // A new symbol or timeframe ends the replay.
  const current: State = state.key === resetKey ? state : { active: false, picking: false, playing: false, speed: state.speed, time: null };
  const change = useCallback((patch: (previous: State) => Partial<State>) => setState((previous) => {
    const base: State = previous.key === resetKey ? previous : { active: false, picking: false, playing: false, speed: previous.speed, time: null };
    return { ...base, ...patch(base), key: resetKey };
  }), [resetKey]);

  const index = current.active && current.time !== null ? lastIndexAtOrBefore(all, current.time) : all.length - 1;
  const candles = useMemo(() => (current.active ? all.slice(0, index + 1) : all), [all, current.active, index]);
  const atEnd = index >= all.length - 1;

  const stepForward = useCallback(() => {
    change((previous) => {
      const position = previous.time === null ? all.length - 1 : lastIndexAtOrBefore(all, previous.time);
      const next = all[Math.min(all.length - 1, position + 1)];
      return next ? { time: next.time, playing: previous.playing && position + 1 < all.length - 1 } : {};
    });
  }, [all, change]);

  const stepBack = useCallback(() => {
    change((previous) => {
      const position = previous.time === null ? all.length - 1 : lastIndexAtOrBefore(all, previous.time);
      const next = all[Math.max(0, position - 1)];
      return next ? { time: next.time, playing: false } : {};
    });
  }, [all, change]);

  // Playback: one bar per tick at the chosen speed, stopping at the newest bar.
  useEffect(() => {
    if (!current.active || !current.playing) {
      return;
    }
    const timer = setInterval(stepForward, 1000 / current.speed);
    return () => clearInterval(timer);
  }, [current.active, current.playing, current.speed, stepForward]);

  return {
    active: current.active,
    picking: current.picking,
    playing: current.playing,
    speed: current.speed,
    candles,
    atEnd,
    start: () => {
      const start = all[Math.max(0, all.length - 1 - DEFAULT_REPLAY_BARS_BACK)];
      change(() => ({ active: true, picking: true, playing: false, time: start?.time ?? null }));
    },
    stop: () => change(() => ({ active: false, picking: false, playing: false, time: null })),
    pick: () => change(() => ({ picking: true, playing: false })),
    pickTime: (time) => change(() => ({ time, picking: false })),
    togglePlay: () => change((previous) => ({ playing: !previous.playing && !atEnd, picking: false })),
    stepForward,
    stepBack,
    setSpeed: (speed) => change(() => ({ speed })),
  };
}
