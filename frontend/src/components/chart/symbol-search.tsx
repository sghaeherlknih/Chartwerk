"use client";

/**
 * Symbol search dialog: type a coin, pair, stock or commodity, pick a result with the mouse or the keyboard.
 */
import { Search } from "lucide-react";
import { useTranslations } from "next-intl";
import { useEffect, useState, type KeyboardEvent } from "react";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { isStock, type SymbolInfo } from "@/features/chart/types";
import { useSymbolName } from "@/features/chart/use-symbol-name";
import { apiRequest } from "@/lib/api";
import { useErrorMessage } from "@/lib/use-error-message";
import { cn } from "@/lib/utils";

const SEARCH_DELAY_MS = 200;
const MAX_QUERY_LENGTH = 40;
const RESULT_LIMIT = 30;

type SymbolSearchProps = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSelect: (symbol: SymbolInfo) => void;
};

export function SymbolSearch({ open, onOpenChange, onSelect }: SymbolSearchProps) {
  const t = useTranslations("chart");
  const nameOf = useSymbolName();
  const errorMessage = useErrorMessage();
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<SymbolInfo[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [active, setActive] = useState(0);

  useEffect(() => {
    if (!open) {
      return;
    }
    let cancelled = false;
    const timer = setTimeout(() => {
      const params = new URLSearchParams({ query, limit: String(RESULT_LIMIT) });
      apiRequest<{ items: SymbolInfo[] }>("GET", `/api/v1/market/symbols?${params.toString()}`).then(
        (response) => {
          if (!cancelled) {
            setResults(response.items);
            setActive(0);
            setError(null);
          }
        },
        (failure: unknown) => {
          if (!cancelled) {
            setError(errorMessage(failure));
          }
        },
      );
    }, SEARCH_DELAY_MS);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [open, query, errorMessage]);

  function choose(symbol: SymbolInfo) {
    onSelect(symbol);
    onOpenChange(false);
    setQuery("");
  }

  function onKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.key === "ArrowDown") {
      event.preventDefault();
      setActive((index) => Math.min(index + 1, results.length - 1));
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      setActive((index) => Math.max(index - 1, 0));
    } else if (event.key === "Enter" && results[active]) {
      event.preventDefault();
      choose(results[active]);
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="top-[10%] translate-y-0 gap-4 p-0 sm:max-w-lg">
        <DialogHeader className="px-5 pt-5">
          <DialogTitle>{t("searchTitle")}</DialogTitle>
          <DialogDescription>{t("searchDescription")}</DialogDescription>
        </DialogHeader>
        <div className="relative px-5">
          <Search aria-hidden="true" className="pointer-events-none absolute top-1/2 left-8 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            autoFocus
            role="combobox"
            aria-expanded="true"
            aria-controls="symbol-results"
            aria-activedescendant={results[active] ? `symbol-${results[active].symbol}` : undefined}
            aria-label={t("searchLabel")}
            placeholder={t("searchPlaceholder")}
            value={query}
            maxLength={MAX_QUERY_LENGTH}
            onChange={(event) => setQuery(event.target.value.replace(/[^A-Za-z0-9 .&-]/g, ""))}
            onKeyDown={onKeyDown}
            className="h-12 bg-field pl-10 font-mono text-base uppercase md:text-base"
          />
        </div>
        {error ? <p className="px-5 text-sm text-destructive">{error}</p> : null}
        {/* The input keeps the focus and moves through the options (aria-activedescendant); the
            options themselves are not focusable and must not contain buttons. */}
        <ul id="symbol-results" role="listbox" aria-label={t("searchResults")} className="max-h-[50vh] overflow-y-auto border-t pb-2 empty:hidden">
          {results.map((symbol, index) => (
            <li
              key={symbol.symbol}
              id={`symbol-${symbol.symbol}`}
              role="option"
              aria-selected={index === active}
              tabIndex={-1}
              onClick={() => choose(symbol)}
              onMouseEnter={() => setActive(index)}
              className={cn("flex cursor-pointer items-center justify-between px-5 py-3 transition-colors", index === active ? "bg-accent" : "hover:bg-accent/60")}
            >
              <span className="flex items-center gap-2">
                <span className="font-mono font-semibold">{symbol.symbol}</span>
                <span className="border px-1 font-mono text-[0.625rem] text-muted-foreground uppercase tracking-wider">
                  {t(`assetClass.${symbol.assetClass ?? "crypto"}`)}
                </span>
              </span>
              <span className="truncate pl-3 text-sm text-muted-foreground">
                {isStock(symbol) ? (symbol.name ?? symbol.quote) : (nameOf(symbol) ?? `${symbol.base} / ${symbol.quote}`)}
              </span>
            </li>
          ))}
        </ul>
        {results.length === 0 && !error ? (
          <p role="status" className="border-t px-5 py-6 text-sm text-muted-foreground">
            {t("searchEmpty")}
          </p>
        ) : null}
      </DialogContent>
    </Dialog>
  );
}
