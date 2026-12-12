"use client";

/**
 * Chart toolbar: symbol, timeframes, chart style, price scale options and connection state.
 * Compact (phones), it is one row of large touch controls: symbol, timeframe, style, indicators,
 * drawing tools and a menu with everything else. Watchlist, trading and alerts appear only when
 * their handlers are given (upright phones have them in the screen's tab bar instead).
 */
import {
  Activity,
  ArrowLeftRight,
  Bell,
  ChartCandlestick,
  ChevronDown,
  Code2,
  Columns2,
  Download,
  Ellipsis,
  Eye,
  EyeOff,
  FlaskConical,
  History,
  LayoutGrid,
  ListOrdered,
  PencilRuler,
  Rows2,
  Search,
  Square,
  Wallet,
} from "lucide-react";
import { useFormatter, useTranslations } from "next-intl";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { CHART_LAYOUTS, type ChartLayout } from "@/features/chart/preferences";
import { findTimeframe, TIMEFRAMES, type Timeframe } from "@/features/chart/timeframes";
import { CHART_TYPES, type ChartType, type ConnectionState, type ScaleMode } from "@/features/chart/types";
import { cn } from "@/lib/utils";

type ChartToolbarProps = {
  symbol: string;
  interval: string;
  /** Recently used custom timeframes. */
  customIntervals: string[];
  chartType: ChartType;
  scaleMode: ScaleMode;
  autoScale: boolean;
  connection: ConnectionState;
  /** Unix time the stock market opens next (connection "closed"). */
  nextOpen?: number | null;
  /** False for symbols without second bars (stocks, commodities): those timeframes are not offered. */
  secondBars?: boolean;
  onOpenSearch: () => void;
  onOpenIndicators: () => void;
  onIntervalChange: (interval: string) => void;
  onOpenCustomInterval: () => void;
  onChartTypeChange: (chartType: ChartType) => void;
  onScaleModeChange: (mode: ScaleMode) => void;
  onAutoScaleChange: (autoScale: boolean) => void;
  /** Opens the alerts panel; without it the toolbar shows no alerts button. */
  onOpenAlerts?: () => void;
  /** Fired alerts not yet looked at. */
  unseenAlerts?: number;
  /** Which side panel is open, for the pressed state of its button. */
  sidePanel?: "watchlist" | "alerts" | "trade" | null;
  onOpenWatchlist?: () => void;
  onOpenTrade?: () => void;
  onOpenExport?: () => void;
  replayActive?: boolean;
  onToggleReplay?: () => void;
  strategyOpen?: boolean;
  onToggleStrategy?: () => void;
  scriptsOpen?: boolean;
  onToggleScripts?: () => void;
  /** The owner's purchases from BTCTracker; without onTogglePurchases the toolbar shows no button. */
  purchasesOpen?: boolean;
  onTogglePurchases?: () => void;
  /** Whether the purchase markers and average line are left off the chart; the button needs the handler. */
  purchasesHidden?: boolean;
  onTogglePurchasesHidden?: () => void;
  /** Number and arrangement of charts; without onLayoutChange the toolbar shows no layout menu. */
  layout?: ChartLayout;
  onLayoutChange?: (layout: ChartLayout) => void;
  /** Phone layout (see the file comment). */
  compact?: boolean;
  /** Whether the drawing tool column is shown (compact only; it is always shown otherwise). */
  drawingToolsOpen?: boolean;
  onToggleDrawingTools?: () => void;
};

export function ChartToolbar(props: ChartToolbarProps) {
  const t = useTranslations("chart");
  if (props.compact) {
    return <CompactToolbar {...props} />;
  }
  const active = findTimeframe(props.interval);
  const secondaryActive = active && !active.primary ? active : undefined;
  const offered = offeredFor(props.secondBars);

  return (
    // Phones scroll the row sideways; from tablet width it wraps, so no control ends up off screen.
    <div role="toolbar" aria-label={t("toolbar")} className="flex items-center gap-1 overflow-x-auto border-b px-2 py-1.5 [scrollbar-width:none] md:flex-wrap md:overflow-x-visible">
      <Button variant="ghost" onClick={props.onOpenSearch} className="shrink-0 gap-2 font-mono font-semibold" aria-label={t("changeSymbol", { symbol: props.symbol })}>
        <Search aria-hidden="true" className="size-4 text-muted-foreground" />
        {props.symbol}
      </Button>
      <Separator />
      <div role="group" aria-label={t("timeframes")} className="flex shrink-0 items-center">
        {TIMEFRAMES.filter((timeframe) => timeframe.primary && offered(timeframe)).map((timeframe) => (
          <ToolbarToggle
            key={timeframe.value}
            pressed={props.interval === timeframe.value}
            onClick={() => props.onIntervalChange(timeframe.value)}
            label={t("timeframe", { label: timeframe.label })}
          >
            {timeframe.label}
          </ToolbarToggle>
        ))}
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="sm" className={cn("font-mono", secondaryActive && "text-primary")} aria-label={t("moreTimeframes")}>
              {secondaryActive?.label ?? ""}
              <ChevronDown aria-hidden="true" className="size-4" />
            </Button>
          </DropdownMenuTrigger>
          <TimeframeMenuContent {...props} includePrimary={false} />
        </DropdownMenu>
      </div>
      <Separator />
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="sm" className="shrink-0">
            {t(`chartTypes.${props.chartType}`)}
            <ChevronDown aria-hidden="true" className="size-4" />
          </Button>
        </DropdownMenuTrigger>
        <ChartTypeMenuContent chartType={props.chartType} onChartTypeChange={props.onChartTypeChange} />
      </DropdownMenu>
      <Separator />
      <Button variant="ghost" size="sm" className="shrink-0" onClick={props.onOpenIndicators} aria-label={t("indicators")} title={t("indicators")}>
        <Activity aria-hidden="true" className="size-4" />
        <span className="hidden xl:inline">{t("indicators")}</span>
      </Button>
      {props.onLayoutChange && props.layout ? (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="sm" className="shrink-0" aria-label={t("layout")} title={t("layout")}>
              <LayoutIcon layout={props.layout} />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            <LayoutMenuItems layout={props.layout} onLayoutChange={props.onLayoutChange} />
          </DropdownMenuContent>
        </DropdownMenu>
      ) : null}
      {props.onToggleScripts ? (
        <Button
          variant="ghost"
          size="sm"
          className={cn("shrink-0", props.scriptsOpen && "text-primary")}
          aria-pressed={props.scriptsOpen ?? false}
          onClick={props.onToggleScripts}
          aria-label={t("scripts")}
          title={t("scripts")}
        >
          <Code2 aria-hidden="true" className="size-4" />
          <span className="hidden 2xl:inline">{t("scriptsShort")}</span>
        </Button>
      ) : null}
      {props.onTogglePurchases ? (
        <Button
          variant="ghost"
          size="sm"
          className={cn("shrink-0", props.purchasesOpen && "text-primary")}
          aria-pressed={props.purchasesOpen ?? false}
          onClick={props.onTogglePurchases}
          aria-label={t("purchases")}
          title={t("purchases")}
        >
          <Wallet aria-hidden="true" className="size-4" />
          <span className="hidden 2xl:inline">{t("purchasesShort")}</span>
        </Button>
      ) : null}
      {props.onTogglePurchasesHidden ? (
        <Button
          variant="ghost"
          size="sm"
          className={cn("shrink-0", props.purchasesHidden && "text-muted-foreground")}
          aria-pressed={!props.purchasesHidden}
          onClick={props.onTogglePurchasesHidden}
          aria-label={t("purchasesOnChart")}
          title={t(props.purchasesHidden ? "showPurchasesOnChart" : "hidePurchasesOnChart")}
        >
          {props.purchasesHidden ? <EyeOff aria-hidden="true" className="size-4" /> : <Eye aria-hidden="true" className="size-4" />}
        </Button>
      ) : null}
      {props.onToggleStrategy ? (
        <Button
          variant="ghost"
          size="sm"
          className={cn("shrink-0", props.strategyOpen && "text-primary")}
          aria-pressed={props.strategyOpen ?? false}
          onClick={props.onToggleStrategy}
          aria-label={t("strategy")}
          title={t("strategy")}
        >
          <FlaskConical aria-hidden="true" className="size-4" />
          <span className="hidden 2xl:inline">{t("strategyShort")}</span>
        </Button>
      ) : null}
      {props.onToggleReplay ? (
        <Button
          variant="ghost"
          size="sm"
          className={cn("shrink-0", props.replayActive && "text-primary")}
          aria-pressed={props.replayActive ?? false}
          onClick={props.onToggleReplay}
          aria-label={t("replay")}
          title={t("replay")}
        >
          <History aria-hidden="true" className="size-4" />
          <span className="hidden 2xl:inline">{t("replayShort")}</span>
        </Button>
      ) : null}
      {props.onOpenExport ? (
        <Button variant="ghost" size="sm" className="shrink-0" onClick={props.onOpenExport} aria-label={t("export")} title={t("export")}>
          <Download aria-hidden="true" className="size-4" />
        </Button>
      ) : null}
      <Separator />
      <div role="group" aria-label={t("priceScale")} className="flex shrink-0 items-center">
        <ToolbarToggle pressed={props.autoScale} onClick={() => props.onAutoScaleChange(!props.autoScale)} label={t("autoScale")}>
          A
        </ToolbarToggle>
        <ToolbarToggle
          pressed={props.scaleMode === "log"}
          onClick={() => props.onScaleModeChange(props.scaleMode === "log" ? "normal" : "log")}
          label={t("logScale")}
        >
          L
        </ToolbarToggle>
        <ToolbarToggle
          pressed={props.scaleMode === "percent"}
          onClick={() => props.onScaleModeChange(props.scaleMode === "percent" ? "normal" : "percent")}
          label={t("percentScale")}
        >
          %
        </ToolbarToggle>
      </div>
      {props.onOpenWatchlist ? (
        <>
          <Separator />
          <Button
            variant="ghost"
            size="sm"
            className={cn("shrink-0", props.sidePanel === "watchlist" && "text-primary")}
            aria-pressed={props.sidePanel === "watchlist"}
            onClick={props.onOpenWatchlist}
            aria-label={t("watchlist")}
            title={t("watchlist")}
          >
            <ListOrdered aria-hidden="true" className="size-4" />
            <span className="hidden xl:inline">{t("watchlist")}</span>
          </Button>
        </>
      ) : null}
      {props.onOpenTrade ? (
        <>
          <Separator />
          <Button
            variant="ghost"
            size="sm"
            className={cn("shrink-0", props.sidePanel === "trade" && "text-primary")}
            aria-pressed={props.sidePanel === "trade"}
            onClick={props.onOpenTrade}
            aria-label={t("trade")}
            title={t("trade")}
          >
            <ArrowLeftRight aria-hidden="true" className="size-4" />
            <span className="hidden xl:inline">{t("trade")}</span>
          </Button>
        </>
      ) : null}
      {props.onOpenAlerts ? (
        <>
          <Separator />
          <Button
            variant="ghost"
            size="sm"
            className={cn("relative shrink-0", props.sidePanel === "alerts" && "text-primary")}
            aria-pressed={props.sidePanel === "alerts"}
            onClick={props.onOpenAlerts}
            aria-label={t("alerts", { count: props.unseenAlerts ?? 0 })}
            title={t("alertsShort")}
          >
            <Bell aria-hidden="true" className="size-4" />
            <span className="hidden xl:inline">{t("alertsShort")}</span>
            {props.unseenAlerts ? (
              <span aria-hidden="true" className="absolute top-0.5 right-0.5 min-w-4 bg-primary px-1 font-mono text-[0.625rem] leading-4 text-primary-foreground">
                {props.unseenAlerts}
              </span>
            ) : null}
          </Button>
        </>
      ) : null}
      <div className="ml-auto shrink-0 pl-2">
        <ConnectionBadge state={props.connection} nextOpen={props.nextOpen} />
      </div>
    </div>
  );
}

/** Touch-sized square button of the compact toolbar. */
const COMPACT_ICON = "size-11 shrink-0 [&_svg:not([class*='size-'])]:size-5";

function CompactToolbar(props: ChartToolbarProps) {
  const t = useTranslations("chart");
  const active = findTimeframe(props.interval);
  const label = active?.label ?? props.interval;
  return (
    <div role="toolbar" aria-label={t("toolbar")} className="flex items-center gap-0.5 border-b px-1">
      <Button variant="ghost" onClick={props.onOpenSearch} className="h-11 min-w-0 shrink gap-1.5 px-2 font-mono font-semibold" aria-label={t("changeSymbol", { symbol: props.symbol })}>
        <Search aria-hidden="true" className="size-4 text-muted-foreground" />
        <span className="truncate">{props.symbol}</span>
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" className="h-11 shrink-0 gap-1 px-2 font-mono" aria-label={t("currentTimeframe", { label })}>
            {label}
            <ChevronDown aria-hidden="true" className="size-4 text-muted-foreground" />
          </Button>
        </DropdownMenuTrigger>
        <TimeframeMenuContent {...props} includePrimary />
      </DropdownMenu>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon" className={COMPACT_ICON} aria-label={t("currentChartType", { type: t(`chartTypes.${props.chartType}`) })}>
            <ChartCandlestick aria-hidden="true" />
          </Button>
        </DropdownMenuTrigger>
        <ChartTypeMenuContent chartType={props.chartType} onChartTypeChange={props.onChartTypeChange} />
      </DropdownMenu>
      <Button variant="ghost" size="icon" className={COMPACT_ICON} onClick={props.onOpenIndicators} aria-label={t("indicators")}>
        <Activity aria-hidden="true" />
      </Button>
      {props.onToggleDrawingTools ? (
        <Button
          variant="ghost"
          size="icon"
          className={cn(COMPACT_ICON, props.drawingToolsOpen && "bg-accent text-primary")}
          aria-pressed={props.drawingToolsOpen ?? false}
          onClick={props.onToggleDrawingTools}
          aria-label={t("drawingTools")}
        >
          <PencilRuler aria-hidden="true" />
        </Button>
      ) : null}
      {props.onOpenWatchlist ? (
        <Button
          variant="ghost"
          size="icon"
          className={cn(COMPACT_ICON, props.sidePanel === "watchlist" && "text-primary")}
          aria-pressed={props.sidePanel === "watchlist"}
          onClick={props.onOpenWatchlist}
          aria-label={t("watchlist")}
        >
          <ListOrdered aria-hidden="true" />
        </Button>
      ) : null}
      {props.onOpenTrade ? (
        <Button
          variant="ghost"
          size="icon"
          className={cn(COMPACT_ICON, props.sidePanel === "trade" && "text-primary")}
          aria-pressed={props.sidePanel === "trade"}
          onClick={props.onOpenTrade}
          aria-label={t("trade")}
        >
          <ArrowLeftRight aria-hidden="true" />
        </Button>
      ) : null}
      {props.onOpenAlerts ? (
        <Button
          variant="ghost"
          size="icon"
          className={cn(COMPACT_ICON, "relative", props.sidePanel === "alerts" && "text-primary")}
          aria-pressed={props.sidePanel === "alerts"}
          onClick={props.onOpenAlerts}
          aria-label={t("alerts", { count: props.unseenAlerts ?? 0 })}
        >
          <Bell aria-hidden="true" />
          {props.unseenAlerts ? (
            <span aria-hidden="true" className="absolute top-1 right-1 min-w-4 bg-primary px-1 font-mono text-[0.625rem] leading-4 text-primary-foreground">
              {props.unseenAlerts}
            </span>
          ) : null}
        </Button>
      ) : null}
      <div className="ml-auto shrink-0 px-1.5">
        <ConnectionBadge state={props.connection} nextOpen={props.nextOpen} compact />
      </div>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon" className={COMPACT_ICON} aria-label={t("moreTools")}>
            <Ellipsis aria-hidden="true" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-64">
          <ConnectionDetails state={props.connection} nextOpen={props.nextOpen} />
          <DropdownMenuSeparator />
          <DropdownMenuLabel className="eyebrow">{t("priceScale")}</DropdownMenuLabel>
          <DropdownMenuCheckboxItem checked={props.autoScale} onCheckedChange={props.onAutoScaleChange}>
            {t("autoScale")}
          </DropdownMenuCheckboxItem>
          <DropdownMenuCheckboxItem checked={props.scaleMode === "log"} onCheckedChange={(checked) => props.onScaleModeChange(checked ? "log" : "normal")}>
            {t("logScale")}
          </DropdownMenuCheckboxItem>
          <DropdownMenuCheckboxItem checked={props.scaleMode === "percent"} onCheckedChange={(checked) => props.onScaleModeChange(checked ? "percent" : "normal")}>
            {t("percentScale")}
          </DropdownMenuCheckboxItem>
          {props.onLayoutChange && props.layout ? (
            <>
              <DropdownMenuSeparator />
              <LayoutMenuItems layout={props.layout} onLayoutChange={props.onLayoutChange} />
            </>
          ) : null}
          <DropdownMenuSeparator />
          {props.onToggleScripts ? (
            <DropdownMenuCheckboxItem checked={props.scriptsOpen ?? false} onCheckedChange={props.onToggleScripts}>
              <Code2 aria-hidden="true" />
              {t("scripts")}
            </DropdownMenuCheckboxItem>
          ) : null}
          {props.onTogglePurchases ? (
            <DropdownMenuCheckboxItem checked={props.purchasesOpen ?? false} onCheckedChange={props.onTogglePurchases}>
              <Wallet aria-hidden="true" />
              {t("purchases")}
            </DropdownMenuCheckboxItem>
          ) : null}
          {props.onTogglePurchasesHidden ? (
            <DropdownMenuCheckboxItem checked={!props.purchasesHidden} onCheckedChange={props.onTogglePurchasesHidden}>
              <Eye aria-hidden="true" />
              {t("purchasesOnChart")}
            </DropdownMenuCheckboxItem>
          ) : null}
          {props.onToggleStrategy ? (
            <DropdownMenuCheckboxItem checked={props.strategyOpen ?? false} onCheckedChange={props.onToggleStrategy}>
              <FlaskConical aria-hidden="true" />
              {t("strategy")}
            </DropdownMenuCheckboxItem>
          ) : null}
          {props.onToggleReplay ? (
            <DropdownMenuCheckboxItem checked={props.replayActive ?? false} onCheckedChange={props.onToggleReplay}>
              <History aria-hidden="true" />
              {t("replay")}
            </DropdownMenuCheckboxItem>
          ) : null}
          {props.onOpenExport ? (
            <DropdownMenuItem onSelect={props.onOpenExport} className="pl-8">
              <Download aria-hidden="true" />
              {t("export")}
            </DropdownMenuItem>
          ) : null}
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}

/** Whether a timeframe is offered: second timeframes only where there are second bars. */
function offeredFor(secondBars: boolean | undefined) {
  return (timeframe: Timeframe) => secondBars !== false || !timeframe.value.endsWith("s");
}

type TimeframeMenuProps = Pick<ChartToolbarProps, "interval" | "customIntervals" | "secondBars" | "onIntervalChange" | "onOpenCustomInterval"> & {
  /** Also list the timeframes the full toolbar shows as buttons. */
  includePrimary: boolean;
};

function TimeframeMenuContent({ interval, customIntervals, secondBars, onIntervalChange, onOpenCustomInterval, includePrimary }: TimeframeMenuProps) {
  const t = useTranslations("chart");
  const offered = offeredFor(secondBars);
  const groups = MENU_GROUPS.map((group) => ({
    key: group.key,
    items: TIMEFRAMES.filter((timeframe) => (includePrimary || !timeframe.primary) && offered(timeframe) && group.units.includes(timeframe.value.slice(-1))),
  })).filter((group) => group.items.length > 0);
  const custom = customIntervals.map(findTimeframe).filter((timeframe): timeframe is Timeframe => timeframe !== undefined && offered(timeframe));
  return (
    <DropdownMenuContent className="max-h-[70vh] overflow-y-auto">
      <DropdownMenuRadioGroup value={interval} onValueChange={onIntervalChange}>
        {groups.map((group) => (
          <TimeframeGroup key={group.key} label={t(`timeframeGroups.${group.key}`)} items={group.items} />
        ))}
        {custom.length > 0 ? <TimeframeGroup label={t("timeframeGroups.custom")} items={custom} /> : null}
      </DropdownMenuRadioGroup>
      <DropdownMenuSeparator />
      <DropdownMenuItem onSelect={onOpenCustomInterval}>{t("customTimeframe")}</DropdownMenuItem>
    </DropdownMenuContent>
  );
}

function ChartTypeMenuContent({ chartType, onChartTypeChange }: { chartType: ChartType; onChartTypeChange: (chartType: ChartType) => void }) {
  const t = useTranslations("chart");
  return (
    <DropdownMenuContent>
      <DropdownMenuLabel className="eyebrow">{t("chartType")}</DropdownMenuLabel>
      <DropdownMenuRadioGroup value={chartType} onValueChange={(value) => onChartTypeChange(value as ChartType)}>
        {CHART_TYPES.map((type) => (
          <DropdownMenuRadioItem key={type} value={type}>
            {t(`chartTypes.${type}`)}
          </DropdownMenuRadioItem>
        ))}
      </DropdownMenuRadioGroup>
    </DropdownMenuContent>
  );
}

function LayoutMenuItems({ layout, onLayoutChange }: { layout: ChartLayout; onLayoutChange: (layout: ChartLayout) => void }) {
  const t = useTranslations("chart");
  return (
    <>
      <DropdownMenuLabel className="eyebrow">{t("layout")}</DropdownMenuLabel>
      <DropdownMenuRadioGroup value={layout} onValueChange={(value) => onLayoutChange(value as ChartLayout)}>
        {CHART_LAYOUTS.map((option) => (
          <DropdownMenuRadioItem key={option} value={option} className="gap-2">
            <LayoutIcon layout={option} />
            {t(`layouts.${option}`)}
          </DropdownMenuRadioItem>
        ))}
      </DropdownMenuRadioGroup>
    </>
  );
}

/** Menu section with the connection state spelled out (the compact toolbar shows only its dot). */
function ConnectionDetails({ state, nextOpen }: { state: ConnectionState; nextOpen?: number | null }) {
  const t = useTranslations("chart");
  const opens = useOpensText(state, nextOpen);
  const hint = state === "limited" ? t("connection.limitedHint") : opens;
  return (
    <DropdownMenuLabel className="grid gap-1 font-normal">
      <span className="eyebrow">{t("connectionTitle")}</span>
      <span className="flex items-center gap-2 font-mono text-xs uppercase tracking-widest">
        <span aria-hidden="true" className={cn("size-2 shrink-0", CONNECTION_STYLE[state])} />
        {t(`connection.${state}`)}
      </span>
      {hint ? <span className="text-xs text-muted-foreground">{hint}</span> : null}
    </DropdownMenuLabel>
  );
}

/** When the stock market opens next, as text (connection "closed" only). */
function useOpensText(state: ConnectionState, nextOpen?: number | null): string | null {
  const t = useTranslations("chart");
  const format = useFormatter();
  return state === "closed" && nextOpen
    ? t("connection.opens", { time: format.dateTime(new Date(nextOpen * 1000), { weekday: "short", hour: "2-digit", minute: "2-digit" }) })
    : null;
}

/** Menu sections of the preset timeframes, by the unit letter of their code. */
const MENU_GROUPS: readonly { key: "seconds" | "minutes" | "hours" | "days"; units: readonly string[] }[] = [
  { key: "seconds", units: ["s"] },
  { key: "minutes", units: ["m"] },
  { key: "hours", units: ["h"] },
  { key: "days", units: ["d", "w", "M"] },
];

function TimeframeGroup({ label, items }: { label: string; items: Timeframe[] }) {
  if (items.length === 0) {
    return null;
  }
  return (
    <>
      <DropdownMenuLabel className="eyebrow">{label}</DropdownMenuLabel>
      {items.map((timeframe) => (
        <DropdownMenuRadioItem key={timeframe.value} value={timeframe.value} className="font-mono">
          {timeframe.label}
        </DropdownMenuRadioItem>
      ))}
    </>
  );
}

const LAYOUT_ICONS = { "1": Square, "2h": Columns2, "2v": Rows2, "4": LayoutGrid } as const;

function LayoutIcon({ layout }: { layout: ChartLayout }) {
  const Icon = LAYOUT_ICONS[layout];
  return <Icon aria-hidden="true" className="size-4" />;
}

function ToolbarToggle({ pressed, onClick, label, children }: { pressed: boolean; onClick: () => void; label: string; children: string }) {
  return (
    <Button
      variant="ghost"
      size="sm"
      aria-pressed={pressed}
      aria-label={label}
      title={label}
      onClick={onClick}
      className={cn("min-w-9 px-2 font-mono", pressed ? "text-primary" : "text-muted-foreground")}
    >
      {children}
    </Button>
  );
}

function Separator() {
  return <span aria-hidden="true" className="mx-1 h-5 w-px shrink-0 bg-border" />;
}

const CONNECTION_STYLE: Record<ConnectionState, string> = {
  live: "bg-market-up",
  limited: "bg-primary",
  connecting: "bg-muted-foreground",
  reconnecting: "bg-primary animate-pulse",
  offline: "bg-market-down",
  closed: "border border-muted-foreground",
};

/** Connection state; compact, only its dot is visible (the text stays for screen readers). */
export function ConnectionBadge({ state, nextOpen, compact = false }: { state: ConnectionState; nextOpen?: number | null; compact?: boolean }) {
  const t = useTranslations("chart");
  const opens = useOpensText(state, nextOpen);
  const hint = state === "limited" ? t("connection.limitedHint") : opens;
  return (
    <span role="status" title={hint ?? (compact ? t(`connection.${state}`) : undefined)} className="flex items-center gap-2 font-mono text-xs text-muted-foreground uppercase tracking-widest">
      <span aria-hidden="true" className={cn(compact ? "size-2.5" : "size-2", CONNECTION_STYLE[state])} />
      <span className={cn(compact && "sr-only")}>{t(`connection.${state}`)}</span>
      {opens && !compact ? <span className="hidden normal-case tracking-normal lg:inline">· {opens}</span> : null}
    </span>
  );
}
