"use client";

/**
 * Controls of the bar replay below the chart: choose the start point, step back and forward,
 * play or pause at a speed, and leave the replay.
 */
import { Crosshair, Pause, Play, SkipBack, SkipForward, X } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import type { ReactNode } from "react";
import { formatCrosshairTime } from "@/features/chart/format";
import { REPLAY_SPEEDS, type Replay, type ReplaySpeed } from "@/features/chart/use-replay";
import { cn } from "@/lib/utils";

export function ReplayBar({ replay, showSeconds }: { replay: Replay; showSeconds: boolean }) {
  const t = useTranslations("replay");
  const locale = useLocale();
  const last = replay.candles.at(-1);
  return (
    <div role="toolbar" aria-label={t("toolbar")} className="flex items-center gap-1 overflow-x-auto border-t bg-card px-2 py-1.5 [scrollbar-width:none]">
      <span className="eyebrow shrink-0 px-1 text-primary">{t("label")}</span>
      <ReplayButton label={t("pick")} pressed={replay.picking} onClick={replay.pick}>
        <Crosshair />
      </ReplayButton>
      <ReplayButton label={t("stepBack")} onClick={replay.stepBack} disabled={replay.candles.length <= 1}>
        <SkipBack />
      </ReplayButton>
      <ReplayButton label={replay.playing ? t("pause") : t("play")} onClick={replay.togglePlay} disabled={replay.atEnd && !replay.playing}>
        {replay.playing ? <Pause /> : <Play />}
      </ReplayButton>
      <ReplayButton label={t("stepForward")} onClick={replay.stepForward} disabled={replay.atEnd}>
        <SkipForward />
      </ReplayButton>
      <select
        aria-label={t("speed")}
        value={replay.speed}
        onChange={(event) => replay.setSpeed(Number(event.target.value) as ReplaySpeed)}
        className="h-8 shrink-0 border border-input bg-field px-1 font-mono text-xs"
      >
        {REPLAY_SPEEDS.map((speed) => (
          <option key={speed} value={speed}>
            {t("speedOption", { speed })}
          </option>
        ))}
      </select>
      <span role="status" className="min-w-0 flex-1 truncate px-2 font-mono text-xs text-muted-foreground">
        {replay.picking ? t("pickHint") : last ? (replay.atEnd ? t("atEnd") : formatCrosshairTime(last.time, showSeconds, locale)) : ""}
      </span>
      <ReplayButton label={t("exit")} onClick={replay.stop}>
        <X />
      </ReplayButton>
    </div>
  );
}

function ReplayButton({ label, pressed, disabled, onClick, children }: { label: string; pressed?: boolean; disabled?: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      aria-pressed={pressed}
      disabled={disabled}
      onClick={onClick}
      className={cn("grid size-8 shrink-0 place-items-center text-muted-foreground pointer-coarse:size-11 hover:bg-accent hover:text-foreground disabled:opacity-30 [&_svg]:size-4", pressed && "text-primary")}
    >
      {children}
    </button>
  );
}
