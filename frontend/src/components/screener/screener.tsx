"use client";

/**
 * Screener page: every trading symbol with its 24h statistics, filtered by quote asset, volume,
 * change and name, sorted by any column and paged. A row opens its symbol in the chart (in the
 * active pane) or adds it to a watchlist. The list refreshes every 30 seconds while visible.
 */
import { ArrowDown, ArrowUp, ChevronLeft, ChevronRight, LineChart, MoreHorizontal, RefreshCw } from "lucide-react";
import { useRouter } from "next/navigation";
import { useLocale, useTranslations } from "next-intl";
import { useMemo, useState } from "react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { formatPercent, formatVolume, priceFormatter } from "@/features/chart/format";
import { panePatch, useChartPreferences } from "@/features/chart/preferences";
import {
  CHANGE_PRESETS,
  normalizeSearch,
  SCREENER_PAGE_SIZE,
  SCREENER_SORTS,
  useScreener,
  useScreenerFilters,
  VOLUME_PRESETS,
  type ChangePreset,
  type ScreenerRow,
  type ScreenerSort,
  type VolumePreset,
} from "@/features/screener/use-screener";
import { MAX_WATCHLIST_SYMBOLS, useWatchlists, type WatchlistsApi } from "@/features/watchlists/use-watchlists";
import { ROUTES } from "@/lib/constants";
import { useErrorMessage } from "@/lib/use-error-message";
import { cn } from "@/lib/utils";

const SELECT_CLASS = "h-9 min-w-0 border border-input bg-field px-2 text-sm pointer-coarse:h-11";

/** Columns in display order; the optional ones are hidden on phones. */
const COLUMNS: { sort: ScreenerSort; align: "left" | "right"; wide?: boolean }[] = [
  { sort: "symbol", align: "left" },
  { sort: "lastPrice", align: "right" },
  { sort: "changePercent", align: "right" },
  { sort: "quoteVolume", align: "right" },
  { sort: "rangePercent", align: "right", wide: true },
  { sort: "rangePosition", align: "left", wide: true },
  { sort: "trades", align: "right", wide: true },
];

export function Screener() {
  const t = useTranslations("screener");
  const locale = useLocale();
  const router = useRouter();
  const errorMessage = useErrorMessage();
  const [filters, setFilters] = useScreenerFilters();
  const [page, setPage] = useState(0);
  const { result, error, loading, refresh } = useScreener(filters, page);
  const [, updatePreferences] = useChartPreferences();
  const watchlists = useWatchlists();
  const [watchlistError, setWatchlistError] = useState<unknown>(null);

  const change = (patch: Parameters<typeof setFilters>[0]) => {
    setFilters(patch);
    setPage(0);
  };
  const sortBy = (sort: ScreenerSort) => {
    // A new column starts with the order that makes sense for it; the same column flips.
    change(sort === filters.sort ? { descending: !filters.descending } : { sort, descending: sort !== "symbol" });
  };
  const openInChart = (symbol: string) => {
    updatePreferences((current) => panePatch(current, current.activePane, { symbol }));
    router.push(ROUTES.home);
  };

  const quotes = useMemo(() => {
    const offered = result?.quotes ?? [];
    return filters.quote && !offered.includes(filters.quote) ? [filters.quote, ...offered] : offered;
  }, [result?.quotes, filters.quote]);
  const total = result?.total ?? 0;
  const pages = Math.max(1, Math.ceil(total / SCREENER_PAGE_SIZE));
  const updatedAt = result ? new Intl.DateTimeFormat(locale, { timeStyle: "medium" }).format(new Date(result.updatedAt)) : null;

  return (
    <div className="mx-auto w-full max-w-7xl px-4 py-6">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <p className="eyebrow">{t("eyebrow")}</p>
          <h1 className="mt-2 text-3xl font-semibold tracking-tight">{t("title")}</h1>
        </div>
        <div className="flex items-center gap-3 text-xs text-muted-foreground">
          {updatedAt ? (
            <span className="font-mono" aria-live="polite">
              {result?.stale ? <span className="mr-2 text-destructive">{t("stale")}</span> : null}
              {t("updatedAt", { time: updatedAt })}
            </span>
          ) : null}
          <Button size="sm" variant="outline" onClick={refresh} aria-label={t("refresh")} title={t("refresh")}>
            <RefreshCw aria-hidden="true" className={cn("size-4", loading && "animate-spin")} />
          </Button>
        </div>
      </div>

      <form role="search" aria-label={t("filters")} onSubmit={(event) => event.preventDefault()} className="mt-6 grid grid-cols-2 gap-2 sm:flex sm:flex-wrap sm:items-end">
        <label className="col-span-2 grid gap-1 sm:w-48">
          <span className="eyebrow">{t("search")}</span>
          <input
            type="search"
            value={filters.search}
            onChange={(event) => change({ search: normalizeSearch(event.target.value) })}
            placeholder={t("searchPlaceholder")}
            autoCapitalize="characters"
            autoComplete="off"
            spellCheck={false}
            className={cn(SELECT_CLASS, "font-mono uppercase")}
          />
        </label>
        <label className="grid min-w-0 gap-1">
          <span className="eyebrow">{t("quote")}</span>
          <select value={filters.quote} onChange={(event) => change({ quote: event.target.value })} className={SELECT_CLASS}>
            <option value="">{t("allQuotes")}</option>
            {quotes.map((quote) => (
              <option key={quote} value={quote}>
                {quote}
              </option>
            ))}
          </select>
        </label>
        <label className="grid min-w-0 gap-1">
          <span className="eyebrow">{t("minVolume")}</span>
          <select value={filters.minVolume} onChange={(event) => change({ minVolume: Number(event.target.value) as VolumePreset })} className={SELECT_CLASS}>
            {VOLUME_PRESETS.map((volume) => (
              <option key={volume} value={volume}>
                {volume === 0 ? t("anyVolume") : t("volumeAtLeast", { volume: formatVolume(volume, locale) })}
              </option>
            ))}
          </select>
        </label>
        <label className="grid min-w-0 gap-1">
          <span className="eyebrow">{t("change")}</span>
          <select value={filters.change} onChange={(event) => change({ change: event.target.value as ChangePreset })} className={SELECT_CLASS}>
            {CHANGE_PRESETS.map((preset) => (
              <option key={preset} value={preset}>
                {t(`changePresets.${preset}`)}
              </option>
            ))}
          </select>
        </label>
        {/* Phones have no room for every column header, so sorting gets its own controls. */}
        <label className="grid min-w-0 gap-1 md:hidden">
          <span className="eyebrow">{t("sortBy")}</span>
          <div className="flex min-w-0 gap-1">
            <select value={filters.sort} onChange={(event) => change({ sort: event.target.value as ScreenerSort })} className={cn(SELECT_CLASS, "flex-1")}>
              {SCREENER_SORTS.map((sort) => (
                <option key={sort} value={sort}>
                  {t(`columns.${sort}`)}
                </option>
              ))}
            </select>
            <Button
              type="button"
              variant="outline"
              size="icon"
              className="size-9 shrink-0"
              onClick={() => change({ descending: !filters.descending })}
              aria-label={filters.descending ? t("descending") : t("ascending")}
              title={filters.descending ? t("descending") : t("ascending")}
            >
              {filters.descending ? <ArrowDown aria-hidden="true" className="size-4" /> : <ArrowUp aria-hidden="true" className="size-4" />}
            </Button>
          </div>
        </label>
      </form>

      {error ? (
        <p role="alert" className="mt-4 border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive">
          {errorMessage(error)}
        </p>
      ) : null}
      {watchlistError ? (
        <p role="alert" className="mt-4 text-sm text-destructive">
          {errorMessage(watchlistError)}
        </p>
      ) : null}

      {/* relative: hidden labels in the table scroll with it instead of widening the page on phones. */}
      <div className="relative mt-4 overflow-x-auto border">
        <table aria-label={t("results")} aria-busy={loading} className={cn("w-full text-sm", loading && result && "opacity-60")}>
          <thead className="eyebrow bg-card text-muted-foreground">
            <tr>
              {COLUMNS.map((column) => {
                const active = filters.sort === column.sort;
                return (
                  <th
                    key={column.sort}
                    scope="col"
                    aria-sort={active ? (filters.descending ? "descending" : "ascending") : "none"}
                    className={cn("px-3 py-2 font-normal", column.align === "right" && "text-right", column.wide && "hidden md:table-cell")}
                  >
                    <button type="button" onClick={() => sortBy(column.sort)} className={cn("inline-flex items-center gap-0.5 hover:text-foreground", active && "text-foreground")}>
                      {t(`columns.${column.sort}`)}
                      {active ? filters.descending ? <ArrowDown aria-hidden="true" className="size-3" /> : <ArrowUp aria-hidden="true" className="size-3" /> : null}
                    </button>
                  </th>
                );
              })}
              <th scope="col" className="w-10">
                <span className="sr-only">{t("actions")}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {result?.items.map((row) => (
              <Row key={row.symbol} row={row} locale={locale} onOpen={openInChart} watchlists={watchlists} onWatchlistError={setWatchlistError} />
            ))}
          </tbody>
        </table>
        {result && result.items.length === 0 ? <p className="p-6 text-center text-sm text-muted-foreground">{t("noResults")}</p> : null}
        {!result && !error ? <p className="p-6 text-center text-sm text-muted-foreground">{t("loading")}</p> : null}
      </div>

      {result && total > 0 ? (
        <nav aria-label={t("pagination")} className="mt-3 flex items-center justify-between gap-2 text-sm text-muted-foreground">
          <span className="font-mono">
            {t("range", { from: page * SCREENER_PAGE_SIZE + 1, to: Math.min((page + 1) * SCREENER_PAGE_SIZE, total), total })}
          </span>
          <div className="flex gap-1">
            <Button size="sm" variant="outline" disabled={page === 0} onClick={() => setPage(page - 1)} aria-label={t("previous")}>
              <ChevronLeft aria-hidden="true" className="size-4" />
            </Button>
            <Button size="sm" variant="outline" disabled={page + 1 >= pages} onClick={() => setPage(page + 1)} aria-label={t("next")}>
              <ChevronRight aria-hidden="true" className="size-4" />
            </Button>
          </div>
        </nav>
      ) : null}
    </div>
  );
}

type RowProps = {
  row: ScreenerRow;
  locale: string;
  onOpen: (symbol: string) => void;
  watchlists: WatchlistsApi;
  onWatchlistError: (error: unknown) => void;
};

function Row({ row, locale, onOpen, watchlists, onWatchlistError }: RowProps) {
  const t = useTranslations("screener");
  const price = priceFormatter(locale, Math.min(row.pricePrecision, 8));
  const pair = `${row.base}/${row.quote}`;
  const run = (request: Promise<unknown>) => {
    request.then(
      () => onWatchlistError(null),
      (error: unknown) => onWatchlistError(error),
    );
  };
  return (
    <tr className="border-t hover:bg-accent/40">
      <td className="px-3 py-2">
        <button type="button" onClick={() => onOpen(row.symbol)} aria-label={t("openInChart", { pair })} className="font-mono font-semibold hover:text-primary">
          {row.base}
          <span className="font-normal text-muted-foreground">/{row.quote}</span>
        </button>
      </td>
      <td className="px-3 py-2 text-right font-mono tabular-nums">{price(row.lastPrice)}</td>
      <td className={cn("px-3 py-2 text-right font-mono tabular-nums", row.changePercent >= 0 ? "text-market-up" : "text-market-down")}>{formatPercent(row.changePercent, locale)}</td>
      <td className="px-3 py-2 text-right font-mono tabular-nums">{formatVolume(row.quoteVolume, locale)}</td>
      <td className="hidden px-3 py-2 text-right font-mono tabular-nums md:table-cell">{formatPercent(row.rangePercent, locale).replace(/^\+/, "")}</td>
      <td className="hidden px-3 py-2 md:table-cell">
        <RangeBar position={row.rangePosition} label={t("rangePositionLabel", { position: Math.round(row.rangePosition) })} />
      </td>
      <td className="hidden px-3 py-2 text-right font-mono tabular-nums md:table-cell">{formatVolume(row.trades, locale)}</td>
      <td className="pr-2">
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon" className="size-8" aria-label={t("rowActions", { pair })}>
              <MoreHorizontal aria-hidden="true" className="size-4" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-56">
            <DropdownMenuItem onSelect={() => onOpen(row.symbol)}>
              <LineChart aria-hidden="true" />
              {t("openChart")}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuLabel className="eyebrow text-muted-foreground">{t("watchlists")}</DropdownMenuLabel>
            {watchlists.lists.map((list) => {
              const listed = list.symbols.includes(row.symbol);
              return (
                <DropdownMenuCheckboxItem
                  key={list.id}
                  checked={listed}
                  disabled={!listed && list.symbols.length >= MAX_WATCHLIST_SYMBOLS}
                  onSelect={(event) => event.preventDefault()}
                  onCheckedChange={() => run(watchlists.setSymbols(list.id, listed ? list.symbols.filter((symbol) => symbol !== row.symbol) : [...list.symbols, row.symbol]))}
                >
                  {list.name}
                </DropdownMenuCheckboxItem>
              );
            })}
            {watchlists.loaded && watchlists.lists.length === 0 ? (
              <DropdownMenuItem onSelect={() => run(watchlists.create(t("newWatchlistName"), [row.symbol]))}>{t("newWatchlist")}</DropdownMenuItem>
            ) : null}
          </DropdownMenuContent>
        </DropdownMenu>
      </td>
    </tr>
  );
}

/** Where the last price sits between the 24h low (left) and high (right). */
function RangeBar({ position, label }: { position: number; label: string }) {
  return (
    <div role="img" aria-label={label} title={label} className="relative h-1.5 w-24 bg-muted">
      <div className="absolute inset-y-0 left-0 bg-primary/30" style={{ width: `${position}%` }} />
      <div className="absolute -top-0.5 h-2.5 w-0.5 bg-primary" style={{ left: `calc(${position}% - 1px)` }} />
    </div>
  );
}
