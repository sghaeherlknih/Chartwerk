"use client";

/**
 * Overlay in the chart's top-left corner: symbol, last price with 24h change, and the OHLCV
 * values of the bar under the crosshair (or the latest bar).
 */
import { useLocale, useTranslations } from "next-intl";
import type { ReactNode } from "react";
import { percentChange } from "@/features/chart/candles";
import { formatPercent, formatVolume, priceFormatter } from "@/features/chart/format";
import { isStock, type Candle, type SymbolInfo, type Ticker } from "@/features/chart/types";
import { useSymbolName } from "@/features/chart/use-symbol-name";
import { cn } from "@/lib/utils";

type ChartLegendProps = {
  symbolInfo: SymbolInfo | null;
  intervalLabel: string;
  candle: Candle | null;
  ticker: Ticker | null;
  /** Rows below the bar values, e.g. the indicator legend. */
  children?: ReactNode;
};

export function ChartLegend({ symbolInfo, intervalLabel, candle, ticker, children }: ChartLegendProps) {
  const t = useTranslations("chart");
  const locale = useLocale();
  const nameOf = useSymbolName();
  if (!symbolInfo) {
    return null;
  }
  const formatPrice = priceFormatter(locale, symbolInfo.pricePrecision);
  const barChange = candle ? percentChange(candle.open, candle.close) : 0;
  const rising = (value: number) => (value >= 0 ? "text-market-up" : "text-market-down");
  const name = nameOf(symbolInfo);

  return (
    // Above the chart's pane separators (z-index 50 inside the chart region): their invisible drag
    // handles would otherwise swallow taps on legend buttons that lie on a separator. Never taller
    // than the chart, so a long indicator list scrolls instead of running off the screen.
    <div className="pointer-events-none absolute top-2 left-3 z-[60] flex max-h-[calc(100%-3rem)] flex-col gap-1 font-mono text-xs">
      <div className="flex flex-wrap items-baseline gap-x-3">
        <span className="text-sm font-semibold text-foreground">
          {isStock(symbolInfo) ? symbolInfo.symbol : `${symbolInfo.base}/${symbolInfo.quote}`}
        </span>
        {name ? <span className="text-muted-foreground">{name}</span> : null}
        <span className="text-muted-foreground">{intervalLabel}</span>
        {ticker ? (
          <>
            <span className="text-sm text-foreground tabular-nums">{formatPrice(ticker.lastPrice)}</span>
            <span className={cn("tabular-nums", rising(ticker.changePercent))}>
              {formatPercent(ticker.changePercent, locale)} {isStock(symbolInfo) ? t("changeDay") : t("change24h")}
            </span>
          </>
        ) : null}
      </div>
      {candle ? (
        <dl className="flex flex-wrap gap-x-3 tabular-nums">
          <LegendValue label={t("open")} value={formatPrice(candle.open)} />
          <LegendValue label={t("high")} value={formatPrice(candle.high)} />
          <LegendValue label={t("low")} value={formatPrice(candle.low)} />
          <LegendValue label={t("close")} value={formatPrice(candle.close)} className={rising(barChange)} />
          <LegendValue label={t("volume")} value={formatVolume(candle.volume, locale)} />
        </dl>
      ) : null}
      {children}
    </div>
  );
}

function LegendValue({ label, value, className }: { label: string; value: string; className?: string }) {
  return (
    <div className="flex gap-1">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className={cn("text-foreground", className)}>{value}</dd>
    </div>
  );
}
