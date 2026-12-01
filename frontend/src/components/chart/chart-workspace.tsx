"use client";

/**
 * The chart screen: toolbar, drawing tools, live price chart with legend, indicators and drawings,
 * symbol search, dialogs and the states for loading, errors and the connection.
 */
import { useTranslations } from "next-intl";
import { useCallback, useEffect, useMemo, useState } from "react";
import { AlertDialog, type AlertDefaults } from "@/components/alerts/alert-dialog";
import { AlertsPanel } from "@/components/alerts/alerts-panel";
import { WatchlistPanel } from "@/components/watchlist/watchlist-panel";
import { Button } from "@/components/ui/button";
import { findCandleIndex } from "@/features/chart/candles";
import { rememberInterval, useChartPreferences, type ChartPreferences, type PreferencesPatch } from "@/features/chart/preferences";
import { findTimeframe } from "@/features/chart/timeframes";
import { useMarketData } from "@/features/chart/use-market-data";
import { useReplay } from "@/features/chart/use-replay";
import { useOptionalAlerts } from "@/features/alerts/alerts-provider";
import type { Alert } from "@/features/alerts/types";
import { useDrawingSession, type DrawingSession } from "@/features/drawings/use-drawing-session";
import { createIndicatorConfig, MAX_INDICATORS } from "@/features/indicators/registry";
import type { IndicatorConfig, IndicatorDefinition } from "@/features/indicators/types";
import { useRenderedIndicators } from "@/features/indicators/use-indicators";
import { useErrorMessage } from "@/lib/use-error-message";
import { ChartLegend } from "./chart-legend";
import { ChartToolbar } from "./chart-toolbar";
import { CustomTimeframeDialog } from "./custom-timeframe-dialog";
import { ExportDialog } from "./export-dialog";
import { ReplayBar } from "./replay-bar";
import { ClearDrawingsDialog, DrawingTextDialog } from "./drawing-dialogs";
import { useDrawingLabels } from "./drawing-labels";
import { DrawingProperties } from "./drawing-properties";
import { DrawingToolbar } from "./drawing-toolbar";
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
  const [clearOpen, setClearOpen] = useState(false);
  const [customOpen, setCustomOpen] = useState(false);
  const [exportOpen, setExportOpen] = useState(false);
  const data = useMarketData(preferences.symbol, preferences.interval);
  // During a replay everything below works on the bars up to the replay point.
  const replay = useReplay(data.candles, `${preferences.symbol}|${preferences.interval}`);
  const candles = replay.candles;
  const indicators = useRenderedIndicators(candles, preferences.indicators);
  const timeframe = findTimeframe(preferences.interval);
  const barSeconds = timeframe?.seconds ?? 60;
  const drawing = useDrawingSession(preferences.symbol, barSeconds);
  const drawingLabels = useDrawingLabels();
  useDrawingShortcuts(drawing);
  const alerts = useOptionalAlerts();
  const [sidePanel, setSidePanel] = useState<"watchlist" | "alerts" | null>(null);
  const togglePanel = (panel: "watchlist" | "alerts") => setSidePanel((open) => (open === panel ? null : panel));
  const [alertDialog, setAlertDialog] = useState<{ alert?: Alert; defaults?: AlertDefaults } | null>(null);
  const lastPrice = candles.at(-1)?.close;
  const alertLevels = useMemo(
    () => (alerts?.alerts ?? []).filter((alert) => alert.symbol === preferences.symbol && alert.status === "active").map((alert) => ({ id: alert.id, price: alert.price })),
    [alerts?.alerts, preferences.symbol],
  );
  const hoverIndex = hoverTime === null ? -1 : findCandleIndex(candles, hoverTime);
  const legendIndex = hoverIndex === -1 ? candles.length - 1 : hoverIndex;
  const legendCandle = candles[legendIndex] ?? null;
  const pricePrecision = data.symbolInfo?.pricePrecision ?? 2;
  const { loadOlder } = data;
  const openNewAlert = useCallback(
    (price?: number) => {
      const level = price ?? lastPrice;
      setAlertDialog({ defaults: { symbol: preferences.symbol, price: level ?? 0, precision: data.symbolInfo?.pricePrecision ?? 2 } });
    },
    [lastPrice, preferences.symbol, data.symbolInfo?.pricePrecision],
  );
  useAlertShortcut(alerts !== null, openNewAlert);
  const onReachHistoryEdge = useCallback(() => loadOlder(), [loadOlder]);

  // Every change starts from the latest stored list, so quick successive clicks are all kept.
  const changeIndicators = (change: (current: IndicatorConfig[]) => IndicatorConfig[]) =>
    update((current) => ({ indicators: change(current.indicators) }));
  const addIndicator = (definition: IndicatorDefinition) =>
    changeIndicators((current) =>
      current.length < MAX_INDICATORS ? [...current, createIndicatorConfig(definition, crypto.randomUUID())] : current,
    );
  const editing = preferences.indicators.find((config) => config.id === editingId) ?? null;
  const changeInterval = (interval: string) => update((current) => ({ interval, customIntervals: rememberInterval(current.customIntervals, interval) }));

  return (
    <div className="flex h-full min-h-0 flex-col">
      <ChartToolbar
        symbol={preferences.symbol}
        interval={preferences.interval}
        customIntervals={preferences.customIntervals}
        chartType={preferences.chartType}
        scaleMode={preferences.scaleMode}
        autoScale={preferences.autoScale}
        connection={data.connection}
        onOpenSearch={() => setSearchOpen(true)}
        onOpenIndicators={() => setPickerOpen(true)}
        onIntervalChange={changeInterval}
        onOpenCustomInterval={() => setCustomOpen(true)}
        onChartTypeChange={(chartType) => update({ chartType })}
        onScaleModeChange={(scaleMode) => update({ scaleMode })}
        onAutoScaleChange={(autoScale) => update({ autoScale })}
        onOpenAlerts={alerts ? () => togglePanel("alerts") : undefined}
        unseenAlerts={alerts?.unseen}
        sidePanel={sidePanel}
        onOpenWatchlist={() => togglePanel("watchlist")}
        onOpenExport={() => setExportOpen(true)}
        replayActive={replay.active}
        onToggleReplay={replay.active ? replay.stop : replay.start}
      />
      <div className="relative flex min-h-0 flex-1">
        <DrawingToolbar
          tool={drawing.tool}
          magnet={drawing.magnet}
          hidden={drawing.hidden}
          canUndo={drawing.canUndo}
          canRedo={drawing.canRedo}
          hasDrawings={drawing.drawings.length > 0}
          onToolChange={drawing.setTool}
          onMagnetChange={drawing.setMagnet}
          onHiddenChange={drawing.setHidden}
          onUndo={drawing.undo}
          onRedo={drawing.redo}
          onClearAll={() => setClearOpen(true)}
        />
        <section aria-label={t("chartRegion", { symbol: preferences.symbol })} className="relative min-h-0 min-w-0 flex-1">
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
            candles={candles}
            drawings={{
              symbol: preferences.symbol,
              items: drawing.drawings,
              selectedId: drawing.selectedId,
              hidden: drawing.hidden,
              tool: drawing.tool,
              magnet: drawing.magnet,
              barSeconds,
              labels: drawingLabels,
              onCreate: drawing.create,
              onChange: drawing.save,
              onSelect: drawing.select,
            }}
            indicators={indicators}
            chartType={preferences.chartType}
            scaleMode={preferences.scaleMode}
            autoScale={preferences.autoScale}
            pricePrecision={pricePrecision}
            showSeconds={barSeconds < 60}
            onHover={setHoverTime}
            onReachHistoryEdge={onReachHistoryEdge}
            alertLevels={alertLevels}
            onChartClick={replay.picking ? (time) => time !== null && replay.pickTime(time) : undefined}
            alertLabel={t("alertLine")}
          />
          <a
            href="https://www.tradingview.com/"
            target="_blank"
            rel="noopener noreferrer"
            className="absolute bottom-8 left-2 z-10 font-mono text-[0.625rem] text-muted-foreground/70 hover:text-foreground"
          >
            {t("attribution")}
          </a>
          {drawing.selected && !drawing.hidden ? (
            <DrawingProperties
              drawing={drawing.selected}
              onChange={drawing.save}
              onEditText={() => drawing.selected && drawing.editText(drawing.selected)}
              onDuplicate={() => drawing.selected && drawing.duplicate(drawing.selected)}
              onDelete={drawing.deleteSelected}
              onCreateAlert={
                alerts && (drawing.selected.kind === "horizontalLine" || drawing.selected.kind === "horizontalRay")
                  ? () => drawing.selected && openNewAlert(drawing.selected.points[0].price)
                  : undefined
              }
            />
          ) : null}
          {drawing.error && !data.error ? (
            <p role="alert" className="absolute top-2 right-16 z-30 max-w-xs border border-destructive/50 bg-card/95 px-3 py-2 text-xs">
              {errorMessage(drawing.error)}
            </p>
          ) : null}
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
        {alerts && sidePanel === "alerts" ? (
          <AlertsPanel onClose={() => setSidePanel(null)} onCreate={() => openNewAlert()} onEdit={(alert) => setAlertDialog({ alert })} />
        ) : null}
        {sidePanel === "watchlist" ? (
          <WatchlistPanel
            activeSymbol={preferences.symbol}
            onSelectSymbol={(symbol) => {
              update({ symbol });
              // On phones the panel covers the chart; close it to show the chosen symbol.
              if (window.matchMedia?.("(max-width: 767px)").matches) setSidePanel(null);
            }}
            onClose={() => setSidePanel(null)}
          />
        ) : null}
      </div>
      {replay.active ? <ReplayBar replay={replay} showSeconds={barSeconds < 60} /> : null}
      <SymbolSearch open={searchOpen} onOpenChange={setSearchOpen} onSelect={(symbol) => update({ symbol: symbol.symbol })} />
      <IndicatorPicker open={pickerOpen} onOpenChange={setPickerOpen} activeCount={preferences.indicators.length} onAdd={addIndicator} />
      {alerts ? (
        <AlertDialog
          open={alertDialog !== null}
          onOpenChange={(open) => (open ? undefined : setAlertDialog(null))}
          alert={alertDialog?.alert}
          defaults={alertDialog?.defaults}
        />
      ) : null}
      <ExportDialog
        open={exportOpen}
        onOpenChange={setExportOpen}
        symbol={preferences.symbol}
        interval={preferences.interval}
        candles={candles}
        indicators={indicators}
      />
      <CustomTimeframeDialog
        open={customOpen}
        onOpenChange={setCustomOpen}
        onSubmit={(interval) => {
          changeInterval(interval);
          setCustomOpen(false);
        }}
      />
      <DrawingTextDialog drawing={drawing.textDraft} onClose={drawing.closeText} onSave={drawing.saveText} />
      <ClearDrawingsDialog
        open={clearOpen}
        symbol={preferences.symbol}
        count={drawing.drawings.length}
        onClose={() => setClearOpen(false)}
        onConfirm={() => {
          drawing.clearAll();
          setClearOpen(false);
        }}
      />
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

/**
 * Keyboard shortcuts of the drawing tools: Escape stops drawing and clears the selection,
 * Delete/Backspace removes the selected drawing, Ctrl+Z undoes, Ctrl+Y or Ctrl+Shift+Z redoes.
 * Ignored while the user types in a field or a dialog or menu is open.
 */
function useDrawingShortcuts({ dismiss, deleteSelected, undo, redo }: DrawingSession) {
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      const target = event.target;
      if (
        event.defaultPrevented ||
        (target instanceof HTMLElement && (target.isContentEditable || target.closest("input, textarea, select, [role='dialog'], [role='menu']")))
      ) {
        return;
      }
      const command = event.ctrlKey || event.metaKey;
      const key = event.key.toLowerCase();
      if (event.key === "Escape") {
        dismiss();
      } else if (event.key === "Delete" || event.key === "Backspace") {
        deleteSelected();
      } else if (command && key === "z" && !event.shiftKey) {
        undo();
      } else if (command && (key === "y" || (key === "z" && event.shiftKey))) {
        redo();
      } else {
        return;
      }
      event.preventDefault();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [dismiss, deleteSelected, undo, redo]);
}

/** Alt+A opens a new alert at the last price (outside fields and dialogs). */
function useAlertShortcut(enabled: boolean, open: () => void) {
  useEffect(() => {
    if (!enabled) {
      return;
    }
    const onKeyDown = (event: KeyboardEvent) => {
      const target = event.target;
      if (event.defaultPrevented || !event.altKey || event.key.toLowerCase() !== "a") {
        return;
      }
      if (target instanceof HTMLElement && (target.isContentEditable || target.closest("input, textarea, select, [role='dialog']"))) {
        return;
      }
      event.preventDefault();
      open();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [enabled, open]);
}
