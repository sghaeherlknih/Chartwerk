"use client";

/**
 * One legend row per indicator: its label, the values at the hovered (or latest) bar in the line
 * colours, and buttons to hide, configure or remove it.
 */
import { ChevronDown, Eye, EyeOff, Settings2, X } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useEffect, useRef, useState } from "react";
import { formatVolume, priceFormatter } from "@/features/chart/format";
import { indicatorLabel } from "@/features/indicators/registry";
import type { RenderedIndicator, ValueFormat } from "@/features/indicators/types";
import { cn } from "@/lib/utils";

type IndicatorLegendProps = {
  indicators: RenderedIndicator[];
  index: number;
  pricePrecision: number;
  onToggle: (id: string) => void;
  onSettings: (id: string) => void;
  onRemove: (id: string) => void;
};

export function IndicatorLegend({ indicators, index, pricePrecision, onToggle, onSettings, onRemove }: IndicatorLegendProps) {
  const t = useTranslations("indicators");
  const locale = useLocale();
  // On phones the list starts collapsed so it does not cover the chart.
  const [expanded, setExpanded] = useState(startExpanded);
  // A list taller than the chart scrolls and then takes touches; a list that fits lets them through
  // to the chart, so dragging across a row pans the chart like anywhere else.
  const listRef = useRef<HTMLUListElement>(null);
  const [overflowing, setOverflowing] = useState(false);
  const listed = expanded && indicators.length > 0;
  useEffect(() => {
    const list = listRef.current;
    if (!listed || !list || typeof ResizeObserver === "undefined") {
      return;
    }
    // Fires once at the start and whenever the list's box changes (it stops growing at the chart's height).
    const observer = new ResizeObserver(() => setOverflowing(list.scrollHeight > list.clientHeight + 1));
    observer.observe(list);
    return () => observer.disconnect();
  }, [listed]);
  if (indicators.length === 0) {
    return null;
  }
  // Small shares such as a funding rate of 0.0100 % need four decimals, a volatility of 45.20 % two.
  const smallPercent = new Intl.NumberFormat(locale, { minimumFractionDigits: 4, maximumFractionDigits: 4 });
  const percent = new Intl.NumberFormat(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  const formatters: Record<ValueFormat, (value: number) => string> = {
    price: priceFormatter(locale, pricePrecision),
    number: priceFormatter(locale, 2),
    volume: (value) => formatVolume(value, locale),
    percent: (value) => `${(Math.abs(value) < 1 ? smallPercent : percent).format(value)} %`,
  };

  return (
    <div className="flex min-h-0 flex-col items-start gap-0.5">
      <button
        type="button"
        aria-expanded={expanded}
        aria-controls="indicator-legend"
        onClick={() => setExpanded((open) => !open)}
        className="pointer-events-auto flex items-center gap-1 text-muted-foreground pointer-coarse:min-h-11 pointer-coarse:pr-3 hover:text-foreground"
      >
        <ChevronDown aria-hidden="true" className={cn("size-3.5 transition-transform", !expanded && "-rotate-90")} />
        {t("legendToggle", { count: indicators.length })}
      </button>
      {expanded ? (
        <ul
          ref={listRef}
          id="indicator-legend"
          aria-label={t("legend")}
          className={cn("grid min-h-0 gap-0.5 overflow-y-auto overscroll-contain", overflowing && "pointer-events-auto touch-pan-y")}
        >
          {indicators.map(({ config, definition, output, label: customLabel, error, note }) => {
            const name = customLabel ?? t(`types.${config.type}.short`);
            const label = customLabel ?? indicatorLabel(config, name);
            return (
              // On a phone the remark gets a line of its own below, instead of a narrow column.
              <li key={config.id} className={cn("flex flex-wrap items-center gap-x-2 gap-y-0.5", !config.visible && "opacity-50")}>
                <span className="text-foreground">{label}</span>
                {error ? (
                  <span role="alert" className="max-w-72 min-w-0 leading-tight text-destructive max-sm:order-last max-sm:basis-full">
                    {error}
                  </span>
                ) : null}
                {note ? <span className="max-w-72 min-w-0 leading-tight text-muted-foreground max-sm:order-last max-sm:basis-full">{note}</span> : null}
                {definition.plots.map((plot) => {
                  const value = output.plots[plot.key]?.[index];
                  if (value === undefined || !Number.isFinite(value)) {
                    return null;
                  }
                  return (
                    <span key={plot.key} style={{ color: config.plots[plot.key]?.color }} className="tabular-nums">
                      {formatters[definition.format](value)}
                    </span>
                  );
                })}
                <span className="flex items-center">
                  <LegendButton label={config.visible ? t("hide", { name }) : t("show", { name })} onClick={() => onToggle(config.id)}>
                    {config.visible ? <Eye aria-hidden="true" /> : <EyeOff aria-hidden="true" />}
                  </LegendButton>
                  <LegendButton label={t("settings", { name })} onClick={() => onSettings(config.id)}>
                    <Settings2 aria-hidden="true" />
                  </LegendButton>
                  <LegendButton label={t("remove", { name })} onClick={() => onRemove(config.id)}>
                    <X aria-hidden="true" />
                  </LegendButton>
                </span>
              </li>
            );
          })}
        </ul>
      ) : null}
    </div>
  );
}

const DESKTOP_QUERY = "(min-width: 640px)";

function startExpanded(): boolean {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") {
    return true;
  }
  return window.matchMedia(DESKTOP_QUERY).matches;
}

function LegendButton({ label, onClick, children }: { label: string; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      onClick={onClick}
      className="pointer-events-auto grid size-6 place-items-center text-muted-foreground pointer-coarse:size-11 hover:bg-accent hover:text-foreground focus-visible:text-foreground [&_svg]:size-3.5"
    >
      {children}
    </button>
  );
}
