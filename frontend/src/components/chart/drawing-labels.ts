"use client";

/**
 * Translated texts the drawing canvas shows (position labels, measurements).
 */
import { useLocale, useTranslations } from "next-intl";
import { useMemo } from "react";
import { formatDuration, formatPercent } from "@/features/chart/format";
import type { RenderLabels } from "@/features/drawings/render";

export function useDrawingLabels(): RenderLabels {
  const t = useTranslations("drawings.canvas");
  const locale = useLocale();
  return useMemo(() => {
    const units = { days: t("days"), hours: t("hours"), minutes: t("minutes"), seconds: t("seconds") };
    return {
      target: t("target"),
      stop: t("stop"),
      ratio: t("ratio"),
      bars: (count: number) => t("bars", { count }),
      duration: (seconds: number) => formatDuration(seconds, units),
      percent: (value: number) => formatPercent(value, locale),
    };
  }, [t, locale]);
}
