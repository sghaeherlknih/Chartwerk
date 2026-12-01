"use client";

/**
 * The chart screen: toolbar, live price chart with legend, symbol search and the states for
 * loading, errors and the connection.
 */
import { useTranslations } from "next-intl";
import { useCallback, useState } from "react";
import { Button } from "@/components/ui/button";
import { findCandle } from "@/features/chart/candles";
import { useChartPreferences } from "@/features/chart/preferences";
import { findTimeframe } from "@/features/chart/timeframes";
import { useMarketData } from "@/features/chart/use-market-data";
import { useErrorMessage } from "@/lib/use-error-message";
import { ChartLegend } from "./chart-legend";
import { ChartToolbar } from "./chart-toolbar";
import { PriceChart } from "./price-chart";
import { SymbolSearch } from "./symbol-search";

export function ChartWorkspace() {
  const [preferences, updatePreferences] = useChartPreferences();
  const [reloadCount, setReloadCount] = useState(0);
  return <ChartScreen key={reloadCount} preferences={preferences} update={updatePreferences} onRetry={() => setReloadCount((n) => n + 1)} />;
}

type ChartScreenProps = {
  preferences: ReturnType<typeof useChartPreferences>[0];
  update: ReturnType<typeof useChartPreferences>[1];
  onRetry: () => void;
};

function ChartScreen({ preferences, update, onRetry }: ChartScreenProps) {
  const t = useTranslations("chart");
  const errorMessage = useErrorMessage();
  const [searchOpen, setSearchOpen] = useState(false);
  const [hoverTime, setHoverTime] = useState<number | null>(null);
  const data = useMarketData(preferences.symbol, preferences.interval);
  const timeframe = findTimeframe(preferences.interval);
  const hovered = hoverTime === null ? undefined : findCandle(data.candles, hoverTime);
  const legendCandle = hovered ?? data.candles.at(-1) ?? null;
  const { loadOlder } = data;
  const onReachHistoryEdge = useCallback(() => loadOlder(), [loadOlder]);

  return (
    <div className="flex h-full min-h-0 flex-col">
      <ChartToolbar
        symbol={preferences.symbol}
        interval={preferences.interval}
        chartType={preferences.chartType}
        scaleMode={preferences.scaleMode}
        autoScale={preferences.autoScale}
        connection={data.connection}
        onOpenSearch={() => setSearchOpen(true)}
        onIntervalChange={(interval) => update({ interval })}
        onChartTypeChange={(chartType) => update({ chartType })}
        onScaleModeChange={(scaleMode) => update({ scaleMode })}
        onAutoScaleChange={(autoScale) => update({ autoScale })}
      />
      <section aria-label={t("chartRegion", { symbol: preferences.symbol })} className="relative min-h-0 flex-1">
        <ChartLegend symbolInfo={data.symbolInfo} intervalLabel={timeframe?.label ?? preferences.interval} candle={legendCandle} ticker={data.ticker} />
        <PriceChart
          candles={data.candles}
          chartType={preferences.chartType}
          scaleMode={preferences.scaleMode}
          autoScale={preferences.autoScale}
          pricePrecision={data.symbolInfo?.pricePrecision ?? 2}
          showSeconds={preferences.interval === "1s"}
          onHover={setHoverTime}
          onReachHistoryEdge={onReachHistoryEdge}
        />
        {data.loading ? (
          <p role="status" className="absolute inset-0 z-20 grid place-items-center font-mono text-sm text-muted-foreground">
            {t("loading")}
          </p>
        ) : null}
        {data.error ? (
          <div role="alert" className="absolute inset-0 z-20 grid place-content-center justify-items-center gap-4 bg-background/90 p-6 text-center">
            <p className="max-w-sm">{errorMessage(data.error)}</p>
            <div className="flex gap-2">
              <Button variant="outline" onClick={onRetry}>
                {t("retry")}
              </Button>
              <Button onClick={() => setSearchOpen(true)}>{t("pickOther")}</Button>
            </div>
          </div>
        ) : null}
      </section>
      <SymbolSearch open={searchOpen} onOpenChange={setSearchOpen} onSelect={(symbol) => update({ symbol: symbol.symbol })} />
    </div>
  );
}
