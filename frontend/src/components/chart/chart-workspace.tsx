"use client";

/**
 * The chart screen: one to four chart panes (each with toolbar, drawing tools, live price chart
 * with legend, indicators and drawings, dialogs and the states for loading, errors and the
 * connection), plus the side panels (watchlist, alerts) shared by all panes. Toolbar actions,
 * keyboard shortcuts and side panels act on the active pane. On phones only that pane is shown,
 * with a compact toolbar and the drawing tools on demand; upright phones get a tab bar for the
 * side panels.
 */
import { ArrowLeftRight, Bell, ChartCandlestick, ListOrdered, type LucideIcon } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { AlertDialog, type AlertDefaults } from "@/components/alerts/alert-dialog";
import { AlertsPanel } from "@/components/alerts/alerts-panel";
import { TradingPanel } from "@/components/paper/trading-panel";
import { ScriptPanel, checkScript } from "@/components/script/script-panel";
import { StrategyPanel } from "@/components/strategy/strategy-panel";
import { WatchlistPanel } from "@/components/watchlist/watchlist-panel";
import { Button } from "@/components/ui/button";
import { SCRIPT_STRATEGY_PREFIX, useStrategyTester } from "@/features/backtest/use-strategy-tester";
import { findCandleIndex } from "@/features/chart/candles";
import {
  LAYOUT_PANES,
  MAX_PANES,
  paneView,
  panePatch,
  rememberInterval,
  useChartPreferences,
  type ChartLayout,
  type ChartPreferences,
  type PreferencesPatch,
} from "@/features/chart/preferences";
import { formatCrosshairTime, priceFormatter } from "@/features/chart/format";
import { findTimeframe } from "@/features/chart/timeframes";
import { assetClassOf, hasSecondBars, isStock, type AssetClass } from "@/features/chart/types";
import { useMarketData } from "@/features/chart/use-market-data";
import { useReplay } from "@/features/chart/use-replay";
import { combineUndo, type CombinedUndo } from "@/features/chart/undo";
import { useIndicatorHistory } from "@/features/chart/use-indicator-history";
import { useOptionalAlerts } from "@/features/alerts/alerts-provider";
import type { Alert } from "@/features/alerts/types";
import { useOptionalPaper } from "@/features/paper/paper-provider";
import type { ScriptError } from "@/features/script/language";
import { MAX_APPLIED_SCRIPTS, scriptIndicators, SCRIPT_INDICATOR_PREFIX, type AppliedScript } from "@/features/script/script-indicators";
import { useOptionalScripts } from "@/features/script/scripts-provider";
import { PRICE_LEVEL_KINDS } from "@/features/drawings/types";
import { portfolioCurrency, purchaseMarkers, summarize, utcToday } from "@/features/portfolio/portfolio";
import { usePortfolio } from "@/features/portfolio/use-portfolio";
import { PurchasesPanel } from "@/components/portfolio/purchases-panel";
import { useDrawingSession, type DrawingSession } from "@/features/drawings/use-drawing-session";
import { createIndicatorConfig, MAX_INDICATORS } from "@/features/indicators/registry";
import type { IndicatorConfig, IndicatorDefinition } from "@/features/indicators/types";
import { useRenderedIndicators } from "@/features/indicators/use-indicators";
import { useDerivatives } from "@/features/derivatives/use-derivatives";
import { useLiquidationMarkers } from "@/features/liquidity/use-liquidation-markers";
import { useLiquidityHeatmaps } from "@/features/liquidity/use-liquidity";
import { ApiError } from "@/lib/api";
import { useErrorMessage } from "@/lib/use-error-message";
import { cn } from "@/lib/utils";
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
import { PriceChart, type ChartMarker, type PriceLevel } from "./price-chart";
import { SymbolSearch } from "./symbol-search";

type SidePanel = "watchlist" | "alerts" | "trade";

/** Controls that exist once for the whole screen; the active pane shows them in its toolbar. */
type SharedControls = {
  sidePanel: SidePanel | null;
  onToggleSidePanel: (panel: SidePanel) => void;
  alertsAvailable: boolean;
  tradingAvailable: boolean;
  unseenAlerts?: number;
  layout: ChartLayout;
  onLayoutChange: (layout: ChartLayout) => void;
  /** The side panels open from the tab bar, so the toolbar leaves them out. */
  panelsInTabBar: boolean;
};

const GRID: Record<ChartLayout, string> = {
  "1": "grid-cols-1 grid-rows-1",
  "2h": "grid-cols-2 grid-rows-1",
  "2v": "grid-cols-1 grid-rows-2",
  "4": "grid-cols-2 grid-rows-2",
};

/** Upright phones: one chart, compact toolbar, tab bar for the side panels. */
const NARROW_QUERY = "(max-width: 767px)";
/** Phones held sideways (the "short" variant in globals.css): one chart, compact toolbar. */
const SHORT_QUERY = "(max-height: 500px) and (pointer: coarse)";

/** Colours of paper trading lines (the design's market colours and a neutral blue). */
const POSITION_COLOR = "#38bdf8";
const UP_COLOR = "#26a69a";
const DOWN_COLOR = "#ef5350";
/** Markers and average line of the owner's purchases. */
const PURCHASE_COLOR = "#f7931a";

/** Whether the media query matches (false while rendering on the server). */
function useMediaQuery(media: string): boolean {
  return useSyncExternalStore(
    (listener) => {
      const query = typeof window.matchMedia === "function" ? window.matchMedia(media) : null;
      query?.addEventListener("change", listener);
      return () => query?.removeEventListener("change", listener);
    },
    () => (typeof window.matchMedia === "function" ? window.matchMedia(media).matches : false),
    () => false,
  );
}

export function ChartWorkspace() {
  const t = useTranslations("chart");
  const [preferences, update] = useChartPreferences();
  const [reloads, setReloads] = useState<number[]>(() => Array.from({ length: MAX_PANES }, () => 0));
  const alerts = useOptionalAlerts();
  const paper = useOptionalPaper();
  const narrow = useMediaQuery(NARROW_QUERY);
  const short = useMediaQuery(SHORT_QUERY);
  const compact = narrow || short;
  const [sidePanel, setSidePanel] = useState<SidePanel | null>(null);
  const [alertDialog, setAlertDialog] = useState<{ alert?: Alert; defaults?: AlertDefaults } | null>(null);
  const paneInfo = useRef<(AlertDefaults | undefined)[]>([]);
  // The active pane's asset class, as state: the trading panel shows a hint instead of a ticket for commodities.
  const [activeClass, setActiveClass] = useState<AssetClass | null>(null);
  const count = LAYOUT_PANES[preferences.layout];
  const active = Math.min(preferences.activePane, count - 1);
  const activeView = paneView(preferences, active);

  // One stable update function per pane; a function patch sees that pane's latest settings.
  const updaters = useMemo(
    () =>
      Array.from(
        { length: MAX_PANES },
        (_, index) => (patch: PreferencesPatch) =>
          update((current) => panePatch(current, index, typeof patch === "function" ? patch(paneView(current, index)) : patch)),
      ),
    [update],
  );
  const activate = (index: number) => {
    if (index !== active) update({ activePane: index });
  };
  const shared: SharedControls = {
    sidePanel,
    onToggleSidePanel: (panel) => setSidePanel((open) => (open === panel ? null : panel)),
    alertsAvailable: alerts !== null,
    tradingAvailable: paper !== null,
    unseenAlerts: alerts?.unseen,
    layout: preferences.layout,
    onLayoutChange: (layout) => update({ layout, activePane: Math.min(active, LAYOUT_PANES[layout] - 1) }),
    panelsInTabBar: narrow,
  };
  const visible = compact ? [active] : Array.from({ length: count }, (_, index) => index);
  const multi = count > 1;

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="relative flex min-h-0 flex-1">
        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
          {compact && multi ? (
            <div role="tablist" aria-label={t("panes")} className="flex border-b text-xs">
              {Array.from({ length: count }, (_, index) => (
                <button
                  key={index}
                  type="button"
                  role="tab"
                  aria-selected={index === active}
                  onClick={() => activate(index)}
                  className={cn("h-10 min-w-0 flex-1 truncate px-2 font-mono text-muted-foreground", index === active && "border-b-2 border-primary text-foreground")}
                >
                  {index + 1} · {paneView(preferences, index).symbol}
                </button>
              ))}
            </div>
          ) : null}
          <div className={cn("grid min-h-0 flex-1 gap-px bg-border", GRID[compact ? "1" : preferences.layout])}>
            {visible.map((index) => (
              <div
                key={index}
                data-pane={index}
                className={cn("relative flex min-h-0 min-w-0 flex-col bg-background", multi && !compact && index === active && "outline outline-1 -outline-offset-1 outline-primary/60")}
                onPointerDownCapture={() => activate(index)}
                onFocusCapture={() => activate(index)}
              >
                <ChartScreen
                  key={`${index}-${reloads[index]}`}
                  preferences={paneView(preferences, index)}
                  update={updaters[index]}
                  active={index === active}
                  compact={compact}
                  shared={index === active ? shared : undefined}
                  onRetry={() => setReloads((current) => current.map((value, i) => (i === index ? value + 1 : value)))}
                  onNewAlert={(defaults) => setAlertDialog({ defaults })}
                  onInfo={(info) => {
                    paneInfo.current[index] = info;
                  }}
                  onAssetClass={index === active ? setActiveClass : undefined}
                />
              </div>
            ))}
          </div>
        </div>
        {alerts && sidePanel === "alerts" ? (
          <AlertsPanel
            onClose={() => setSidePanel(null)}
            onCreate={() => setAlertDialog({ defaults: paneInfo.current[active] ?? { symbol: activeView.symbol, price: 0 } })}
            onEdit={(alert) => setAlertDialog({ alert })}
          />
        ) : null}
        {paper && sidePanel === "trade" ? <TradingPanel symbol={activeView.symbol} assetClass={activeClass} onClose={() => setSidePanel(null)} /> : null}
        {sidePanel === "watchlist" ? (
          <WatchlistPanel
            activeSymbol={activeView.symbol}
            onSelectSymbol={(symbol) => {
              updaters[active]({ symbol });
              // On phones the panel covers the chart; close it to show the chosen symbol.
              if (narrow) setSidePanel(null);
            }}
            onClose={() => setSidePanel(null)}
          />
        ) : null}
      </div>
      {narrow ? (
        <MobileTabBar
          sidePanel={sidePanel}
          onSelect={setSidePanel}
          alertsAvailable={alerts !== null}
          tradingAvailable={paper !== null}
          unseenAlerts={alerts?.unseen}
        />
      ) : null}
      {alerts ? (
        <AlertDialog
          open={alertDialog !== null}
          onOpenChange={(open) => (open ? undefined : setAlertDialog(null))}
          alert={alertDialog?.alert}
          defaults={alertDialog?.defaults}
        />
      ) : null}
    </div>
  );
}

type MobileTabBarProps = {
  sidePanel: SidePanel | null;
  onSelect: (panel: SidePanel | null) => void;
  alertsAvailable: boolean;
  tradingAvailable: boolean;
  unseenAlerts?: number;
};

/** Bottom bar on phones: the chart and the side panels, each a thumb's reach away. */
function MobileTabBar({ sidePanel, onSelect, alertsAvailable, tradingAvailable, unseenAlerts }: MobileTabBarProps) {
  const t = useTranslations("chart");
  const tabs: { panel: SidePanel | null; label: string; name?: string; icon: LucideIcon; badge?: number }[] = [
    { panel: null, label: t("chartTab"), icon: ChartCandlestick },
    { panel: "watchlist", label: t("watchlist"), icon: ListOrdered },
  ];
  if (tradingAvailable) tabs.push({ panel: "trade", label: t("trade"), icon: ArrowLeftRight });
  if (alertsAvailable) {
    tabs.push({ panel: "alerts", label: t("alertsShort"), name: unseenAlerts ? t("alerts", { count: unseenAlerts }) : undefined, icon: Bell, badge: unseenAlerts });
  }
  return (
    <nav aria-label={t("mobileNav")} className="flex shrink-0 border-t bg-background">
      {tabs.map(({ panel, label, name, icon: Icon, badge }) => {
        const current = sidePanel === panel;
        return (
          <button
            key={panel ?? "chart"}
            type="button"
            aria-pressed={current}
            aria-label={name}
            onClick={() => onSelect(panel)}
            className={cn(
              "relative flex h-14 min-w-0 flex-1 flex-col items-center justify-center gap-1 text-[0.6875rem] font-medium text-muted-foreground transition-colors",
              current && "text-primary",
            )}
          >
            <Icon aria-hidden="true" className="size-5" />
            <span className="max-w-full truncate px-1">{label}</span>
            {badge ? (
              <span aria-hidden="true" className="absolute top-1.5 left-1/2 ml-1.5 min-w-4 bg-primary px-1 font-mono text-[0.625rem] leading-4 text-primary-foreground">
                {badge}
              </span>
            ) : null}
          </button>
        );
      })}
    </nav>
  );
}

type ChartScreenProps = {
  preferences: ChartPreferences;
  update: (patch: PreferencesPatch) => void;
  onRetry: () => void;
  /** The pane the keyboard shortcuts act on. */
  active: boolean;
  /** Phone layout: compact toolbar, drawing tools shown on demand. */
  compact: boolean;
  /** Screen-wide controls, given to the active pane only. */
  shared?: SharedControls;
  /** Opens the alert dialog with defaults from this pane. */
  onNewAlert: (defaults: AlertDefaults) => void;
  /** Reports symbol, last price and precision, used for new alerts from the alerts panel. */
  onInfo: (info: AlertDefaults) => void;
  /** Reports the symbol's asset class (null while it loads); given to the active pane only. */
  onAssetClass?: (assetClass: AssetClass | null) => void;
};

function ChartScreen({ preferences, update, onRetry, active, compact, shared, onNewAlert, onInfo, onAssetClass }: ChartScreenProps) {
  const t = useTranslations("chart");
  const locale = useLocale();
  const errorMessage = useErrorMessage();
  const [searchOpen, setSearchOpen] = useState(false);
  const [pickerOpen, setPickerOpen] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [hoverTime, setHoverTime] = useState<number | null>(null);
  const [clearOpen, setClearOpen] = useState(false);
  const [customOpen, setCustomOpen] = useState(false);
  const [exportOpen, setExportOpen] = useState(false);
  const [bottomPanel, setBottomPanel] = useState<"strategy" | "script" | "purchases" | null>(null);
  const [scriptToOpen, setScriptToOpen] = useState<string | null>(null);
  // Phones show the drawing tools on demand, so the chart gets the full width otherwise.
  const [drawingToolsOpen, setDrawingToolsOpen] = useState(false);
  const strategyOpen = bottomPanel === "strategy";
  const scriptsApi = useOptionalScripts();
  const tscript = useTranslations("script");
  const data = useMarketData(preferences.symbol, preferences.interval);
  const stock = isStock(data.symbolInfo);
  const assetClass = assetClassOf(data.symbolInfo);
  // Only crypto pairs have second bars.
  const secondBars = hasSecondBars(data.symbolInfo);
  const unsupportedInterval = data.error instanceof ApiError && data.error.code === "market.unsupported_interval";
  useEffect(() => {
    // A second timeframe carried over to a stock or commodity falls back to one minute.
    if (unsupportedInterval) update({ interval: "1m" });
  }, [unsupportedInterval, update]);
  // During a replay everything below works on the bars up to the replay point.
  const replay = useReplay(data.candles, `${preferences.symbol}|${preferences.interval}`);
  const candles = replay.candles;
  const builtIn = useRenderedIndicators(candles, preferences.indicators);
  const scriptList = scriptsApi?.scripts;
  const scriptRendered = useMemo(
    () =>
      scriptList
        ? scriptIndicators(preferences.scripts, scriptList, candles, (error: ScriptError) =>
            tscript("errorAt", { line: error.line, column: error.column, message: tscript(`errors.${error.code}`, error.detail) }),
          )
        : [],
    [scriptList, preferences.scripts, candles, tscript],
  );
  const combined = useMemo(() => [...builtIn, ...scriptRendered], [builtIn, scriptRendered]);
  const timeframe = findTimeframe(preferences.interval);
  const barSeconds = timeframe?.seconds ?? 60;
  // The asset class is known once the bars arrived; until then the heatmaps wait.
  const liquidityContext = { symbol: preferences.symbol, interval: preferences.interval, barSeconds, candles, assetClass };
  const withHeatmaps = useLiquidityHeatmaps(combined, liquidityContext);
  const withMarkers = useLiquidationMarkers(withHeatmaps, liquidityContext);
  const indicators = useDerivatives(withMarkers, { ...liquidityContext, base: data.symbolInfo?.base ?? "", quote: data.symbolInfo?.quote ?? "" });
  // Markers that indicators deliver, e.g. the recorded liquidations.
  const indicatorMarkers = useMemo(() => indicators.flatMap((indicator) => (indicator.config.visible ? (indicator.markers ?? []) : [])), [indicators]);
  const tester = useStrategyTester(candles, strategyOpen, scriptList);
  const strategyScripts = useMemo(() => (scriptList ?? []).filter((script) => checkScript(script.source).signals), [scriptList]);
  const ts = useTranslations("strategy");
  // The owner's purchases from BTCTracker, in the BTCEUR and BTCUSD charts only.
  const tpf = useTranslations("portfolio");
  const currency = portfolioCurrency(preferences.symbol);
  const portfolio = usePortfolio(currency !== null);
  const purchasesShown = currency !== null && (portfolio.status === "ready" || portfolio.status === "error");
  const purchasesOpen = purchasesShown && bottomPanel === "purchases";
  const portfolioLots = portfolio.status === "ready" ? portfolio.lots : null;
  // Without a price, so markers and the average line do not change with every tick. Hidden, the
  // chart draws neither; the list below the chart stays available.
  const purchasesHidden = preferences.purchasesHidden;
  const purchases = useMemo(
    () => (portfolioLots && currency && !purchasesHidden ? summarize(portfolioLots, currency, null, utcToday()) : null),
    [portfolioLots, currency, purchasesHidden],
  );
  // The gain or loss uses the latest price, also during a replay.
  const latestPrice = data.candles.at(-1)?.close ?? null;
  const purchasesAtPrice = useMemo(
    () => (purchasesOpen && portfolioLots && currency ? summarize(portfolioLots, currency, latestPrice, utcToday()) : null),
    [purchasesOpen, portfolioLots, currency, latestPrice],
  );
  const markers = useMemo<ChartMarker[] | undefined>(() => {
    const result: ChartMarker[] = (tester.result?.trades ?? []).flatMap((trade): ChartMarker[] => {
      const long = trade.direction === "long";
      return [
        { time: trade.entryTime, position: long ? "belowBar" : "aboveBar", shape: long ? "arrowUp" : "arrowDown", color: long ? UP_COLOR : DOWN_COLOR, text: ts(`directions.${trade.direction}`) },
        { time: trade.exitTime, position: long ? "aboveBar" : "belowBar", shape: "circle", color: trade.pnl >= 0 ? UP_COLOR : DOWN_COLOR },
      ];
    });
    if (purchases) {
      const amount = new Intl.NumberFormat(locale, { maximumFractionDigits: 8 });
      for (const mark of purchaseMarkers(purchases.rows, candles, barSeconds)) {
        const btc = amount.format(mark.btc);
        result.push({ time: mark.time, position: "belowBar", shape: "arrowUp", color: PURCHASE_COLOR, text: mark.count > 1 ? tpf("markerMany", { count: mark.count, btc }) : tpf("marker", { btc }) });
      }
    }
    result.push(...indicatorMarkers);
    return result.length > 0 ? result.sort((a, b) => a.time - b.time) : undefined;
  }, [tester.result, ts, purchases, candles, barSeconds, locale, tpf, indicatorMarkers]);
  const drawing = useDrawingSession(preferences.symbol, barSeconds);
  const drawingLabels = useDrawingLabels();
  // Ctrl+Z and the undo buttons take back the newest change, to a drawing or to the indicators.
  const indicatorHistory = useIndicatorHistory(update);
  const { undoSeq, redoSeq, freshSeq, undo: undoDrawing, redo: redoDrawing } = drawing;
  const chartUndo = useMemo(
    () => combineUndo([{ undoSeq, redoSeq, freshSeq, undo: undoDrawing, redo: redoDrawing }, indicatorHistory]),
    [undoSeq, redoSeq, freshSeq, undoDrawing, redoDrawing, indicatorHistory],
  );
  useChartShortcuts(drawing, chartUndo, active);
  const alerts = useOptionalAlerts();
  const lastPrice = candles.at(-1)?.close;
  const pricePrecision = data.symbolInfo?.pricePrecision ?? 2;
  const paper = useOptionalPaper();
  const tp = useTranslations("paper");
  const levels = useMemo<PriceLevel[]>(() => {
    const symbol = preferences.symbol;
    const result: PriceLevel[] = (alerts?.alerts ?? [])
      .filter((alert) => alert.symbol === symbol && alert.status === "active")
      .map((alert) => ({ id: `alert-${alert.id}`, price: alert.price, title: t("alertLine") }));
    const position = paper?.snapshot?.positions.find((entry) => entry.symbol === symbol);
    if (position) {
      result.push({ id: "position", price: position.avgPrice, title: tp("lines.position", { side: position.quantity > 0 ? tp("long") : tp("short") }), color: POSITION_COLOR, style: "solid" });
      if (position.takeProfit !== null) result.push({ id: "takeProfit", price: position.takeProfit, title: tp("lines.takeProfit"), color: UP_COLOR, style: "dashed" });
      if (position.stopLoss !== null) result.push({ id: "stopLoss", price: position.stopLoss, title: tp("lines.stopLoss"), color: DOWN_COLOR, style: "dashed" });
    }
    for (const order of paper?.snapshot?.orders ?? []) {
      const price = order.limitPrice ?? order.stopPrice;
      if (order.symbol === symbol && price !== null) {
        result.push({ id: `order-${order.id}`, price, title: tp("lines.order", { type: tp(`types.${order.type}`), side: tp(`sides.${order.side}`) }), style: "dotted" });
      }
    }
    if (purchases?.averagePrice) {
      result.push({ id: "purchase-average", price: purchases.averagePrice, title: tpf("averageLine"), color: PURCHASE_COLOR, style: "dashed" });
    }
    return result;
  }, [alerts?.alerts, paper?.snapshot, preferences.symbol, t, tp, purchases, tpf]);
  const hoverIndex = hoverTime === null ? -1 : findCandleIndex(candles, hoverTime);
  const legendIndex = hoverIndex === -1 ? candles.length - 1 : hoverIndex;
  const legendCandle = candles[legendIndex] ?? null;
  const { loadOlder } = data;
  const openNewAlert = useCallback(
    (price?: number) => onNewAlert({ symbol: preferences.symbol, price: price ?? lastPrice ?? 0, precision: pricePrecision, stock }),
    [onNewAlert, lastPrice, preferences.symbol, pricePrecision, stock],
  );
  useAlertShortcut(alerts !== null && active, openNewAlert);
  useEffect(() => {
    onInfo({ symbol: preferences.symbol, price: lastPrice ?? 0, precision: pricePrecision, stock });
  }, [onInfo, preferences.symbol, lastPrice, pricePrecision, stock]);
  useEffect(() => {
    onAssetClass?.(assetClass);
  }, [onAssetClass, assetClass]);
  const onReachHistoryEdge = useCallback(() => loadOlder(), [loadOlder]);

  // Every change starts from the latest stored list, so quick successive clicks are all kept.
  const changeIndicators = (change: (current: IndicatorConfig[]) => IndicatorConfig[]) => indicatorHistory.change("indicators", change);
  const changeScripts = (change: (current: AppliedScript[]) => AppliedScript[]) => indicatorHistory.change("scripts", change);
  const addIndicator = (definition: IndicatorDefinition) =>
    changeIndicators((current) =>
      current.length < MAX_INDICATORS ? [...current, createIndicatorConfig(definition, crypto.randomUUID())] : current,
    );
  const editing = preferences.indicators.find((config) => config.id === editingId) ?? null;
  const changeInterval = (interval: string) => update((current) => ({ interval, customIntervals: rememberInterval(current.customIntervals, interval) }));
  const toggleDrawingTools = () => {
    // Hiding the tools goes back to the cursor, so a touch on the chart pans it again.
    if (drawingToolsOpen) drawing.setTool(null);
    setDrawingToolsOpen(!drawingToolsOpen);
  };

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
        nextOpen={data.nextOpen}
        secondBars={secondBars}
        onOpenSearch={() => setSearchOpen(true)}
        onOpenIndicators={() => setPickerOpen(true)}
        onIntervalChange={changeInterval}
        onOpenCustomInterval={() => setCustomOpen(true)}
        onChartTypeChange={(chartType) => update({ chartType })}
        onScaleModeChange={(scaleMode) => update({ scaleMode })}
        onAutoScaleChange={(autoScale) => update({ autoScale })}
        onOpenAlerts={shared?.alertsAvailable && !shared.panelsInTabBar ? () => shared.onToggleSidePanel("alerts") : undefined}
        unseenAlerts={shared?.unseenAlerts}
        sidePanel={shared?.sidePanel}
        onOpenWatchlist={shared && !shared.panelsInTabBar ? () => shared.onToggleSidePanel("watchlist") : undefined}
        onOpenTrade={shared?.tradingAvailable && !shared.panelsInTabBar ? () => shared.onToggleSidePanel("trade") : undefined}
        layout={shared?.layout}
        onLayoutChange={shared?.onLayoutChange}
        onOpenExport={() => setExportOpen(true)}
        strategyOpen={strategyOpen}
        onToggleStrategy={() => setBottomPanel((open) => (open === "strategy" ? null : "strategy"))}
        scriptsOpen={bottomPanel === "script"}
        onToggleScripts={
          scriptsApi
            ? () => {
                setScriptToOpen(null);
                setBottomPanel((open) => (open === "script" ? null : "script"));
              }
            : undefined
        }
        purchasesOpen={purchasesOpen}
        onTogglePurchases={purchasesShown ? () => setBottomPanel((open) => (open === "purchases" ? null : "purchases")) : undefined}
        purchasesHidden={purchasesHidden}
        onTogglePurchasesHidden={purchasesShown ? () => update((current) => ({ purchasesHidden: !current.purchasesHidden })) : undefined}
        replayActive={replay.active}
        onToggleReplay={replay.active ? replay.stop : replay.start}
        compact={compact}
        drawingToolsOpen={drawingToolsOpen}
        onToggleDrawingTools={toggleDrawingTools}
      />
      <div className="relative flex min-h-0 flex-1">
        {compact && !drawingToolsOpen ? null : (
          <DrawingToolbar
            tool={drawing.tool}
            magnet={drawing.magnet}
            hidden={drawing.hidden}
            canUndo={chartUndo.canUndo}
            canRedo={chartUndo.canRedo}
            hasDrawings={drawing.drawings.length > 0}
            onToolChange={drawing.setTool}
            onMagnetChange={drawing.setMagnet}
            onHiddenChange={drawing.setHidden}
            onUndo={chartUndo.undo}
            onRedo={chartUndo.redo}
            onClearAll={() => setClearOpen(true)}
          />
        )}
        <section aria-label={t("chartRegion", { symbol: preferences.symbol })} className="relative isolate min-h-0 min-w-0 flex-1">
          <ChartLegend symbolInfo={data.symbolInfo} intervalLabel={timeframe?.label ?? preferences.interval} candle={legendCandle} ticker={data.ticker}>
            <IndicatorLegend
              indicators={indicators}
              index={legendIndex}
              pricePrecision={pricePrecision}
              onToggle={(id) =>
                id.startsWith(SCRIPT_INDICATOR_PREFIX)
                  ? changeScripts((current) => current.map((s) => (`${SCRIPT_INDICATOR_PREFIX}${s.id}` === id ? { ...s, visible: !s.visible } : s)))
                  : changeIndicators((current) => current.map((c) => (c.id === id ? { ...c, visible: !c.visible } : c)))
              }
              onSettings={(id) => {
                if (id.startsWith(SCRIPT_INDICATOR_PREFIX)) {
                  setScriptToOpen(id.slice(SCRIPT_INDICATOR_PREFIX.length));
                  setBottomPanel("script");
                } else {
                  setEditingId(id);
                }
              }}
              onRemove={(id) =>
                id.startsWith(SCRIPT_INDICATOR_PREFIX)
                  ? changeScripts((current) => current.filter((s) => `${SCRIPT_INDICATOR_PREFIX}${s.id}` !== id))
                  : changeIndicators((current) => current.filter((c) => c.id !== id))
              }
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
            onAutoScaleChange={(autoScale) => update({ autoScale })}
            pricePrecision={pricePrecision}
            showSeconds={barSeconds < 60}
            onHover={setHoverTime}
            onReachHistoryEdge={onReachHistoryEdge}
            levels={levels}
            markers={markers}
            onChartClick={replay.picking ? (time) => time !== null && replay.pickTime(time) : undefined}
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
                alerts && PRICE_LEVEL_KINDS.includes(drawing.selected.kind)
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
      </div>
      {replay.active ? <ReplayBar replay={replay} showSeconds={barSeconds < 60} /> : null}
      {bottomPanel === "script" && scriptsApi ? (
        <ScriptPanel
          key={scriptToOpen ?? "scripts"}
          applied={preferences.scripts.map((script) => script.id)}
          initialId={scriptToOpen}
          onToggleApplied={(id) =>
            changeScripts((current) =>
              current.some((script) => script.id === id)
                ? current.filter((script) => script.id !== id)
                : current.length < MAX_APPLIED_SCRIPTS
                  ? [...current, { id, visible: true }]
                  : current,
            )
          }
          onTest={(id) => {
            tester.setConfig({ ...tester.config, type: `${SCRIPT_STRATEGY_PREFIX}${id}`, inputs: {} });
            setBottomPanel("strategy");
          }}
          onClose={() => setBottomPanel(null)}
        />
      ) : null}
      {purchasesOpen && currency ? (
        <PurchasesPanel state={portfolio} summary={purchasesAtPrice} currency={currency} onClose={() => setBottomPanel(null)} />
      ) : null}
      {strategyOpen ? (
        <StrategyPanel
          scripts={strategyScripts}
          scriptError={tester.scriptError}
          config={tester.config}
          onConfigChange={tester.setConfig}
          result={tester.result}
          candles={candles}
          formatPrice={priceFormatter(locale, pricePrecision)}
          formatTime={(time) => formatCrosshairTime(time, barSeconds < 60, locale)}
          onClose={() => setBottomPanel(null)}
        />
      ) : null}
      <SymbolSearch open={searchOpen} onOpenChange={setSearchOpen} onSelect={(symbol) => update({ symbol: symbol.symbol })} />
      <IndicatorPicker open={pickerOpen} onOpenChange={setPickerOpen} activeCount={preferences.indicators.length} onAdd={addIndicator} />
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
 * Keyboard shortcuts of the chart: Escape stops drawing and clears the selection, Delete/Backspace
 * removes the selected drawing, Ctrl+Z undoes the newest change to drawings or indicators, Ctrl+Y
 * or Ctrl+Shift+Z redoes. Ignored while the user types in a field or a dialog or menu is open.
 */
function useChartShortcuts({ dismiss, deleteSelected }: DrawingSession, { undo, redo }: CombinedUndo, enabled: boolean) {
  useEffect(() => {
    if (!enabled) {
      return;
    }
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
  }, [dismiss, deleteSelected, undo, redo, enabled]);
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
