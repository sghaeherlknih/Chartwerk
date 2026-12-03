"use client";

/**
 * Side panel with the user's watchlists: pick a list, see live prices and 24h change, sort, add
 * and remove symbols, and click a row to show that symbol in the chart. On phones it covers the
 * chart.
 */
import { ArrowDown, ArrowUp, FolderPlus, Pencil, Plus, Trash2, X } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useMemo, useState, type FormEvent, type ReactNode } from "react";
import { FormField } from "@/components/form-field";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { formatPercent } from "@/features/chart/format";
import type { Ticker } from "@/features/chart/types";
import { useTickers } from "@/features/watchlists/use-tickers";
import { DEFAULT_WATCHLIST_SYMBOLS, MAX_WATCHLIST_NAME, MAX_WATCHLIST_SYMBOLS, useWatchlists, type Watchlist } from "@/features/watchlists/use-watchlists";
import { useErrorMessage } from "@/lib/use-error-message";
import { cn } from "@/lib/utils";
import { SymbolSearch } from "../chart/symbol-search";

const SELECTED_KEY = "watchlist:selected";

type SortKey = "position" | "symbol" | "price" | "change";
type Sort = { key: SortKey; descending: boolean };

type WatchlistPanelProps = {
  activeSymbol: string;
  onSelectSymbol: (symbol: string) => void;
  onClose: () => void;
};

function readSelected(): string | null {
  try {
    return window.localStorage.getItem(SELECTED_KEY);
  } catch {
    return null;
  }
}

function writeSelected(id: string): void {
  try {
    window.localStorage.setItem(SELECTED_KEY, id);
  } catch (error) {
    console.warn("Selected watchlist could not be remembered", error);
  }
}

/** Price with as many decimals as small prices need, e.g. "60.649,66" or "0,08123". */
export function formatTickerPrice(value: number, locale: string): string {
  const decimals = value >= 100 ? 2 : value >= 1 ? 4 : 8;
  return new Intl.NumberFormat(locale, { minimumFractionDigits: Math.min(2, decimals), maximumFractionDigits: decimals }).format(value);
}

export function WatchlistPanel({ activeSymbol, onSelectSymbol, onClose }: WatchlistPanelProps) {
  const t = useTranslations("watchlist");
  const errorMessage = useErrorMessage();
  const api = useWatchlists();
  const [selectedId, setSelectedId] = useState<string | null>(readSelected);
  const [sort, setSort] = useState<Sort>({ key: "position", descending: false });
  const [searchOpen, setSearchOpen] = useState(false);
  const [nameDialog, setNameDialog] = useState<{ mode: "create" | "rename" } | null>(null);
  const [confirmDelete, setConfirmDelete] = useState(false);

  const list = api.lists.find((entry) => entry.id === selectedId) ?? api.lists[0] ?? null;
  const select = (id: string) => {
    setSelectedId(id);
    writeSelected(id);
  };
  const run = (action: Promise<unknown>) => action.catch((error: unknown) => console.warn("Watchlist change failed", error));

  return (
    <aside aria-label={t("panel")} className="absolute inset-0 z-40 flex flex-col bg-background md:relative md:inset-auto md:w-80 md:shrink-0 md:border-l">
      <div className="flex items-center gap-1 border-b px-2 py-2">
        {list ? (
          <select
            aria-label={t("choose")}
            value={list.id}
            onChange={(event) => select(event.target.value)}
            className="h-8 min-w-0 flex-1 border border-input bg-field px-2 text-sm font-medium pointer-coarse:h-11"
          >
            {api.lists.map((entry) => (
              <option key={entry.id} value={entry.id}>
                {entry.name}
              </option>
            ))}
          </select>
        ) : (
          <h2 className="eyebrow flex-1 px-1">{t("panel")}</h2>
        )}
        <PanelButton label={t("newList")} onClick={() => setNameDialog({ mode: "create" })}>
          <FolderPlus />
        </PanelButton>
        {list ? (
          <>
            <PanelButton label={t("renameList", { name: list.name })} onClick={() => setNameDialog({ mode: "rename" })}>
              <Pencil />
            </PanelButton>
            <PanelButton label={t("deleteList", { name: list.name })} onClick={() => setConfirmDelete(true)}>
              <Trash2 />
            </PanelButton>
          </>
        ) : null}
        <PanelButton label={t("close")} onClick={onClose}>
          <X />
        </PanelButton>
      </div>
      {api.error ? (
        <p role="alert" className="border-b border-destructive/40 px-3 py-2 text-xs text-destructive">
          {errorMessage(api.error)}
        </p>
      ) : null}
      <div className="min-h-0 flex-1 overflow-y-auto">
        {!api.loaded ? null : list ? (
          <SymbolTable
            list={list}
            sort={sort}
            onSort={setSort}
            activeSymbol={activeSymbol}
            onSelectSymbol={onSelectSymbol}
            onRemove={(symbol) => run(api.setSymbols(list.id, list.symbols.filter((entry) => entry !== symbol)))}
          />
        ) : (
          <div className="grid justify-items-start gap-3 p-4 text-sm text-muted-foreground">
            <p>{t("empty")}</p>
            <Button size="sm" onClick={() => run(api.create(t("defaultName"), DEFAULT_WATCHLIST_SYMBOLS).then((created) => select(created.id)))}>
              {t("createDefault")}
            </Button>
          </div>
        )}
      </div>
      {list ? (
        <div className="border-t p-2">
          <Button size="sm" variant="outline" className="w-full" disabled={list.symbols.length >= MAX_WATCHLIST_SYMBOLS} onClick={() => setSearchOpen(true)}>
            <Plus aria-hidden="true" className="size-4" />
            {t("addSymbol")}
          </Button>
        </div>
      ) : null}
      <SymbolSearch
        open={searchOpen}
        onOpenChange={setSearchOpen}
        onSelect={(symbol) => {
          if (list && !list.symbols.includes(symbol.symbol)) {
            run(api.setSymbols(list.id, [...list.symbols, symbol.symbol]));
          }
        }}
      />
      <NameDialog
        open={nameDialog !== null}
        title={nameDialog?.mode === "rename" ? t("renameTitle") : t("newTitle")}
        initial={nameDialog?.mode === "rename" ? (list?.name ?? "") : ""}
        onClose={() => setNameDialog(null)}
        onSave={async (name) => {
          if (nameDialog?.mode === "rename" && list) {
            await api.rename(list.id, name);
          } else {
            const created = await api.create(name);
            select(created.id);
          }
          setNameDialog(null);
        }}
      />
      <Dialog open={confirmDelete} onOpenChange={setConfirmDelete}>
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle>{t("deleteTitle")}</DialogTitle>
            <DialogDescription>{t("deleteDescription", { name: list?.name ?? "" })}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setConfirmDelete(false)}>
              {t("cancel")}
            </Button>
            <Button
              variant="destructive"
              onClick={() => {
                if (list) run(api.remove(list.id));
                setConfirmDelete(false);
              }}
            >
              {t("deleteConfirm")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </aside>
  );
}

type SymbolTableProps = {
  list: Watchlist;
  sort: Sort;
  onSort: (sort: Sort) => void;
  activeSymbol: string;
  onSelectSymbol: (symbol: string) => void;
  onRemove: (symbol: string) => void;
};

function SymbolTable({ list, sort, onSort, activeSymbol, onSelectSymbol, onRemove }: SymbolTableProps) {
  const t = useTranslations("watchlist");
  const locale = useLocale();
  const tickers = useTickers(list.symbols);
  const rows = useMemo(() => sortSymbols(list.symbols, tickers, sort), [list.symbols, tickers, sort]);

  if (list.symbols.length === 0) {
    return <p className="p-4 text-sm text-muted-foreground">{t("emptyList")}</p>;
  }
  const header = (key: SortKey, label: string, align: "left" | "right") => {
    const active = sort.key === key;
    return (
      <th scope="col" aria-sort={active ? (sort.descending ? "descending" : "ascending") : "none"} className={cn("px-2 py-1.5 font-normal", align === "right" && "text-right")}>
        <button
          type="button"
          onClick={() => onSort(active && sort.descending ? { key: "position", descending: false } : { key, descending: active })}
          className={cn("inline-flex items-center gap-0.5 hover:text-foreground", active && "text-foreground")}
        >
          {label}
          {active ? sort.descending ? <ArrowDown aria-hidden="true" className="size-3" /> : <ArrowUp aria-hidden="true" className="size-3" /> : null}
        </button>
      </th>
    );
  };
  return (
    <table className="w-full text-sm">
      <thead className="eyebrow sticky top-0 bg-background text-muted-foreground">
        <tr>
          {header("symbol", t("symbol"), "left")}
          {header("price", t("price"), "right")}
          {header("change", t("change"), "right")}
          <th scope="col" className="w-7 pointer-coarse:w-11">
            <span className="sr-only">{t("actions")}</span>
          </th>
        </tr>
      </thead>
      <tbody>
        {rows.map((symbol) => {
          const ticker = tickers[symbol];
          const change = ticker?.changePercent ?? 0;
          return (
            <tr key={symbol} className={cn("group border-t", symbol === activeSymbol && "bg-accent/60")}>
              <td className="px-2 py-1.5 pointer-coarse:py-0">
                <button type="button" onClick={() => onSelectSymbol(symbol)} aria-current={symbol === activeSymbol ? "true" : undefined} className="font-mono font-semibold hover:text-primary pointer-coarse:min-h-11 pointer-coarse:w-full pointer-coarse:text-left">
                  {symbol}
                </button>
              </td>
              <td className="px-2 py-1.5 text-right font-mono tabular-nums">{ticker ? formatTickerPrice(ticker.lastPrice, locale) : "–"}</td>
              <td className={cn("px-2 py-1.5 text-right font-mono tabular-nums", ticker && (change >= 0 ? "text-market-up" : "text-market-down"))}>
                {ticker ? formatPercent(change, locale) : "–"}
              </td>
              <td className="pr-1">
                <button
                  type="button"
                  onClick={() => onRemove(symbol)}
                  aria-label={t("remove", { symbol })}
                  title={t("remove", { symbol })}
                  className="grid size-6 place-items-center text-muted-foreground opacity-60 group-hover:opacity-100 hover:text-foreground pointer-coarse:size-11"
                >
                  <X aria-hidden="true" className="size-3.5" />
                </button>
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

/** Symbols in list order or sorted by a column; symbols without prices sort last. */
export function sortSymbols(symbols: readonly string[], tickers: Record<string, Ticker>, sort: Sort): string[] {
  if (sort.key === "position") {
    return [...symbols];
  }
  const value = (symbol: string): string | number | undefined =>
    sort.key === "symbol" ? symbol : sort.key === "price" ? tickers[symbol]?.lastPrice : tickers[symbol]?.changePercent;
  return [...symbols].sort((a, b) => {
    const left = value(a);
    const right = value(b);
    if (left === undefined || right === undefined) {
      return left === undefined ? (right === undefined ? 0 : 1) : -1;
    }
    const order = typeof left === "string" ? left.localeCompare(String(right)) : left - Number(right);
    return sort.descending ? -order : order;
  });
}

function NameDialog({ open, title, initial, onClose, onSave }: { open: boolean; title: string; initial: string; onClose: () => void; onSave: (name: string) => Promise<void> }) {
  return (
    <Dialog open={open} onOpenChange={(next) => (next ? undefined : onClose())}>
      <DialogContent className="sm:max-w-sm">{open ? <NameForm title={title} initial={initial} onClose={onClose} onSave={onSave} /> : null}</DialogContent>
    </Dialog>
  );
}

function NameForm({ title, initial, onClose, onSave }: { title: string; initial: string; onClose: () => void; onSave: (name: string) => Promise<void> }) {
  const t = useTranslations("watchlist");
  const [name, setName] = useState(initial);
  const [saving, setSaving] = useState(false);
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (name.trim() === "") return;
    setSaving(true);
    try {
      await onSave(name.trim());
    } catch (error) {
      console.warn("Watchlist name could not be saved", error);
    } finally {
      setSaving(false);
    }
  }
  return (
    <form onSubmit={submit} className="grid gap-4">
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
        <DialogDescription>{t("nameDescription", { max: MAX_WATCHLIST_NAME })}</DialogDescription>
      </DialogHeader>
      <FormField id="watchlistName" label={t("name")} value={name} maxLength={MAX_WATCHLIST_NAME} autoFocus onChange={(event) => setName(event.target.value)} />
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t("cancel")}
        </Button>
        <Button type="submit" disabled={saving || name.trim() === ""}>
          {t("save")}
        </Button>
      </DialogFooter>
    </form>
  );
}

function PanelButton({ label, onClick, children }: { label: string; onClick: () => void; children: ReactNode }) {
  return (
    <button type="button" aria-label={label} title={label} onClick={onClick} className="grid size-8 shrink-0 place-items-center text-muted-foreground pointer-coarse:size-11 hover:bg-accent hover:text-foreground [&_svg]:size-4">
      {children}
    </button>
  );
}
