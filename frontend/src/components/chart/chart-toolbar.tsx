"use client";

/**
 * Chart toolbar: symbol, timeframes, chart style, price scale options and connection state.
 * On narrow screens it scrolls horizontally instead of wrapping.
 */
import { Activity, ArrowLeftRight, Bell, ChevronDown, Code2, Columns2, Download, FlaskConical, History, LayoutGrid, ListOrdered, Rows2, Search, Square } from "lucide-react";
import { useFormatter, useTranslations } from "next-intl";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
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
  /** Stocks have no second bars, so those timeframes are not offered. */
  stock?: boolean;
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
  /** Number and arrangement of charts; without onLayoutChange the toolbar shows no layout menu. */
  layout?: ChartLayout;
  onLayoutChange?: (layout: ChartLayout) => void;
};

export function ChartToolbar(props: ChartToolbarProps) {
  const t = useTranslations("chart");
  const active = findTimeframe(props.interval);
  const secondaryActive = active && !active.primary ? active : undefined;
  const offered = (timeframe: Timeframe) => !props.stock || !timeframe.value.endsWith("s");
  const groups = MENU_GROUPS.map((group) => ({
    key: group.key,
    items: TIMEFRAMES.filter((timeframe) => !timeframe.primary && offered(timeframe) && group.units.includes(timeframe.value.slice(-1))),
  })).filter((group) => group.items.length > 0);
  const custom = props.customIntervals
    .map(findTimeframe)
    .filter((timeframe): timeframe is Timeframe => timeframe !== undefined && offered(timeframe));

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
          <DropdownMenuContent className="max-h-[70vh] overflow-y-auto">
            <DropdownMenuRadioGroup value={props.interval} onValueChange={props.onIntervalChange}>
              {groups.map((group) => (
                <TimeframeGroup key={group.key} label={t(`timeframeGroups.${group.key}`)} items={group.items} />
              ))}
              {custom.length > 0 ? <TimeframeGroup label={t("timeframeGroups.custom")} items={custom} /> : null}
            </DropdownMenuRadioGroup>
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={props.onOpenCustomInterval}>{t("customTimeframe")}</DropdownMenuItem>
          </DropdownMenuContent>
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
        <DropdownMenuContent>
          <DropdownMenuLabel className="eyebrow">{t("chartType")}</DropdownMenuLabel>
          <DropdownMenuRadioGroup value={props.chartType} onValueChange={(value) => props.onChartTypeChange(value as ChartType)}>
            {CHART_TYPES.map((chartType) => (
              <DropdownMenuRadioItem key={chartType} value={chartType}>
                {t(`chartTypes.${chartType}`)}
              </DropdownMenuRadioItem>
            ))}
          </DropdownMenuRadioGroup>
        </DropdownMenuContent>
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
            <DropdownMenuLabel className="eyebrow">{t("layout")}</DropdownMenuLabel>
            <DropdownMenuRadioGroup value={props.layout} onValueChange={(value) => props.onLayoutChange?.(value as ChartLayout)}>
              {CHART_LAYOUTS.map((layout) => (
                <DropdownMenuRadioItem key={layout} value={layout} className="gap-2">
                  <LayoutIcon layout={layout} />
                  {t(`layouts.${layout}`)}
                </DropdownMenuRadioItem>
              ))}
            </DropdownMenuRadioGroup>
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

export function ConnectionBadge({ state, nextOpen }: { state: ConnectionState; nextOpen?: number | null }) {
  const t = useTranslations("chart");
  const format = useFormatter();
  const opens =
    state === "closed" && nextOpen
      ? t("connection.opens", { time: format.dateTime(new Date(nextOpen * 1000), { weekday: "short", hour: "2-digit", minute: "2-digit" }) })
      : null;
  const hint = state === "limited" ? t("connection.limitedHint") : opens;
  return (
    <span role="status" title={hint ?? undefined} className="flex items-center gap-2 font-mono text-xs text-muted-foreground uppercase tracking-widest">
      <span aria-hidden="true" className={cn("size-2", CONNECTION_STYLE[state])} />
      {t(`connection.${state}`)}
      {opens ? <span className="hidden normal-case tracking-normal lg:inline">· {opens}</span> : null}
    </span>
  );
}
