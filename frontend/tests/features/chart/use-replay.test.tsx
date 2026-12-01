import { act, renderHook, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { ReplayBar } from "@/components/chart/replay-bar";
import type { Candle } from "@/features/chart/types";
import { DEFAULT_REPLAY_BARS_BACK, useReplay } from "@/features/chart/use-replay";
import { renderWithIntl } from "../../support/render";

const bars = (count: number, first = 0): Candle[] =>
  Array.from({ length: count }, (_, i) => ({ time: (first + i) * 60, open: 1, high: 2, low: 0.5, close: 1.5, volume: 1 }));

describe("useReplay", () => {
  afterEach(() => vi.useRealTimers());

  it("shows everything while inactive and starts a little in the past", () => {
    const all = bars(150);
    const { result } = renderHook(({ candles }) => useReplay(candles, "BTCUSDT|1m"), { initialProps: { candles: all } });
    expect(result.current.candles).toBe(all);

    act(() => result.current.start());

    expect(result.current.active).toBe(true);
    expect(result.current.picking).toBe(true);
    expect(result.current.candles).toHaveLength(150 - DEFAULT_REPLAY_BARS_BACK);
  });

  it("picks the start from a chart click and steps both ways", () => {
    const { result } = renderHook(() => useReplay(bars(10), "k"));
    act(() => result.current.start());

    act(() => result.current.pickTime(4 * 60 + 30)); // between bars: the bar at or before
    expect(result.current.picking).toBe(false);
    expect(result.current.candles.at(-1)?.time).toBe(240);
    act(() => result.current.stepForward());
    expect(result.current.candles).toHaveLength(6);
    act(() => result.current.stepBack());
    act(() => result.current.stepBack());
    expect(result.current.candles).toHaveLength(4);
  });

  it("plays at the chosen speed and stops at the newest bar", () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useReplay(bars(10), "k"));
    act(() => result.current.start());
    act(() => result.current.pickTime(6 * 60));
    act(() => result.current.setSpeed(2));

    act(() => result.current.togglePlay());
    act(() => vi.advanceTimersByTime(1000));
    expect(result.current.candles).toHaveLength(9);
    act(() => vi.advanceTimersByTime(5000));

    expect(result.current.candles).toHaveLength(10);
    expect(result.current.atEnd).toBe(true);
    expect(result.current.playing).toBe(false);
  });

  it("keeps the replay point when older bars are loaded in front", () => {
    const { result, rerender } = renderHook(({ candles }) => useReplay(candles, "k"), { initialProps: { candles: bars(10, 100) } });
    act(() => result.current.start());
    act(() => result.current.pickTime(105 * 60));

    rerender({ candles: bars(20, 90) });

    expect(result.current.candles.at(-1)?.time).toBe(105 * 60);
  });

  it("ends when the symbol or timeframe changes", () => {
    const { result, rerender } = renderHook(({ key }) => useReplay(bars(10), key), { initialProps: { key: "BTCUSDT|1m" } });
    act(() => result.current.start());

    rerender({ key: "ETHUSDT|1m" });

    expect(result.current.active).toBe(false);
    expect(result.current.candles).toHaveLength(10);
  });
});

describe("ReplayBar", () => {
  it("offers the replay controls", async () => {
    const replay = {
      active: true,
      picking: false,
      playing: false,
      speed: 1 as const,
      candles: bars(5),
      atEnd: false,
      start: vi.fn(),
      stop: vi.fn(),
      pick: vi.fn(),
      pickTime: vi.fn(),
      togglePlay: vi.fn(),
      stepForward: vi.fn(),
      stepBack: vi.fn(),
      setSpeed: vi.fn(),
    };
    renderWithIntl(<ReplayBar replay={replay} showSeconds={false} />);
    const user = userEvent.setup();

    await user.click(screen.getByRole("button", { name: de.replay.play }));
    await user.click(screen.getByRole("button", { name: de.replay.stepForward }));
    await user.click(screen.getByRole("button", { name: de.replay.pick }));
    await user.selectOptions(screen.getByRole("combobox", { name: de.replay.speed }), "5 Kerzen/s");
    await user.click(screen.getByRole("button", { name: de.replay.exit }));

    expect(replay.togglePlay).toHaveBeenCalled();
    expect(replay.stepForward).toHaveBeenCalled();
    expect(replay.pick).toHaveBeenCalled();
    expect(replay.setSpeed).toHaveBeenCalledWith(5);
    expect(replay.stop).toHaveBeenCalled();
    expect(screen.getByRole("status")).toHaveTextContent(/\d{2}:\d{2}/);
  });
});
