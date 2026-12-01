"use client";

/**
 * The chart screen: toolbar, live price chart with legend and indicators, symbol search,
 * indicator dialogs and the states for loading, errors and the connection.
 */
import { useTranslations } from "next-intl";
import { useCallback, useState } from "react";
import { Button } from "@/components/ui/button";
import { findCandleIndex } from "@/features/chart/candles";
import { useChartPreferences, type ChartPreferences, type PreferencesPatch } from "@/features/chart/preferences";
import { findTimeframe } from "@/features/chart/timeframes";
import { useMarketData } from "@/features/chart/use-market-data";
import { createIndicatorConfig, MAX_INDICATORS } from "@/features/indicators/registry";
import type { IndicatorConfig, IndicatorDefinition } from "@/features/indicators/types";
import { useRenderedIndicators } from "@/features/indicators/use-indicators";
import { useErrorMessage } from "@/lib/use-error-message";
import { ChartLegend } from "./chart-legend";
import { ChartToolbar } from "./chart-toolbar";
import { IndicatorLegend } from "./indicator-legend";
import { IndicatorPicker } from "./indicator-picker";
import { IndicatorSettings } from "./indicator-settings";
import { PriceChart } from "./price-chart";
import { SymbolSearch } from "./symbol-search";

export function ChartWorkspace() {
  const [preferences, updatePreferences] = useChartPreferences();
  const [reloadCount, setReloadCount] = useState(0);
  return <ChartScreen key={reloadCount} preferences={preferences} update={updatePreferences} onRetry={() => setReloadCount((n) => n + 1)} />;
}

type ChartScreenProps = {
  preferences: ChartPreferences;
  update: (patch: PreferencesPatch) => void;
  onRetry: () => void;
};

function ChartScreen({ preferences, update, onRetry }: ChartScreenProps) {
  const t = useTranslations("chart");
  const errorMessage = useErrorMessage();
  const [searchOpen, setSearchOpen] = useState(false);
  const [pickerOpen, setPickerOpen] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [hoverTime, setHoverTime] = useState<number | null>(null);
  const data = useMarketData(preferences.symbol, preferences.interval);
  const indicators = useRenderedIndicators(data.candles, preferences.indicators);
  const timeframe = findTimeframe(preferences.interval);
  const hoverIndex = hoverTime === null ? -1 : findCandleIndex(data.candles, hoverTime);
  const legendIndex = hoverIndex === -1 ? data.candles.length - 1 : hoverIndex;
  const legendCandle = data.candles[legendIndex] ?? null;
  const pricePrecision = data.symbolInfo?.pricePrecision ?? 2;
  const { loadOlder } = data;
  const onReachHistoryEdge = useCallback(() => loadOlder(), [loadOlder]);

  // Every change starts from the latest stored list, so quick successive clicks are all kept.
  const changeIndicators = (change: (current: IndicatorConfig[]) => IndicatorConfig[]) =>
    update((current) => ({ indicators: change(current.indicators) }));
  const addIndicator = (definition: IndicatorDefinition) =>
    changeIndicators((current) =>
      current.length < MAX_INDICATORS ? [...current, createIndicatorConfig(definition, crypto.randomUUID())] : current,
    );
  const editing = preferences.indicators.find((config) => config.id === editingId) ?? null;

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
        onOpenIndicators={() => setPickerOpen(true)}
        onIntervalChange={(interval) => update({ interval })}
        onChartTypeChange={(chartType) => update({ chartType })}
        onScaleModeChange={(scaleMode) => update({ scaleMode })}
        onAutoScaleChange={(autoScale) => update({ autoScale })}
      />
      <section aria-label={t("chartRegion", { symbol: preferences.symbol })} className="relative min-h-0 flex-1">
        <ChartLegend symbolInfo={data.symbolInfo} intervalLabel={timeframe?.label ?? preferences.interval} candle={legendCandle} ticker={data.ticker}>
          <IndicatorLegend
            indicators={indicators}
            index={legendIndex}
            pricePrecision={pricePrecision}
            onToggle={(id) => changeIndicators((current) => current.map((c) => (c.id === id ? { ...c, visible: !c.visible } : c)))}
            onSettings={setEditingId}
            onRemove={(id) => changeIndicators((current) => current.filter((c) => c.id !== id))}
          />
        </ChartLegend>
        <PriceChart
          candles={data.candles}
          indicators={indicators}
          chartType={preferences.chartType}
          scaleMode={preferences.scaleMode}
          autoScale={preferences.autoScale}
          pricePrecision={pricePrecision}
          showSeconds={preferences.interval === "1s"}
          onHover={setHoverTime}
          onReachHistoryEdge={onReachHistoryEdge}
        />
        <a
          href="https://www.tradingview.com/"
          target="_blank"
          rel="noopener noreferrer"
          className="absolute bottom-8 left-2 z-10 font-mono text-[0.625rem] text-muted-foreground/70 hover:text-foreground"
        >
          {t("attribution")}
        </a>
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
      <IndicatorPicker open={pickerOpen} onOpenChange={setPickerOpen} activeCount={preferences.indicators.length} onAdd={addIndicator} />
      <IndicatorSettings
        config={editing}
        onClose={() => setEditingId(null)}
        onSave={(config) => {
          changeIndicators((current) => current.map((c) => (c.id === config.id ? config : c)));
          setEditingId(null);
        }}
      />
    </div>
  );
}
