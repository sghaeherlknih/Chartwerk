"use client";

/**
 * Side panel for paper trading: account value and profit, an order ticket for the symbol of the
 * active chart, and tabs with positions (take-profit, stop-loss, close), open orders (cancel)
 * and the fill history. On phones it covers the chart.
 */
import { RotateCcw, X } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useEffect, useMemo, useState, type FormEvent, type ReactNode } from "react";
import { FormAlert } from "@/components/form-alert";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { formatPercent } from "@/features/chart/format";
import type { AssetClass } from "@/features/chart/types";
import { usePaper } from "@/features/paper/paper-provider";
import {
  DEFAULT_STARTING_BALANCE,
  equityOf,
  ORDER_TYPES,
  PAPER_FEE_RATE,
  PAPER_QUOTE,
  unrealizedOf,
  type OrderSide,
  type OrderType,
  type PaperPosition,
} from "@/features/paper/types";
import { useTickers } from "@/features/watchlists/use-tickers";
import { fieldIssuesOf } from "@/lib/api";
import { useErrorMessage } from "@/lib/use-error-message";
import { cn } from "@/lib/utils";
import { formatTickerPrice } from "../watchlist/watchlist-panel";

type Tab = "positions" | "orders" | "history";

function money(value: number, locale: string): string {
  return new Intl.NumberFormat(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(value);
}

function quantityText(value: number, locale: string): string {
  return new Intl.NumberFormat(locale, { maximumFractionDigits: 8 }).format(value);
}

function parseNumber(text: string): number | undefined {
  if (text.trim() === "") return undefined;
  const value = Number(text.replace(",", "."));
  return Number.isFinite(value) ? value : Number.NaN;
}

/** `assetClass`: the chart's symbol's, null while it loads; commodity contracts cannot be traded. */
export function TradingPanel({ symbol, assetClass = null, onClose }: { symbol: string; assetClass?: AssetClass | null; onClose: () => void }) {
  const t = useTranslations("paper");
  const locale = useLocale();
  const paper = usePaper();
  const [tab, setTab] = useState<Tab>("positions");
  const [resetOpen, setResetOpen] = useState(false);
  const snapshot = paper.snapshot;
  const symbols = useMemo(() => [...new Set([symbol, ...(snapshot?.positions.map((position) => position.symbol) ?? [])])].sort(), [symbol, snapshot?.positions]);
  const tickers = useTickers(symbols);
  const prices = useMemo(() => Object.fromEntries(Object.entries(tickers).map(([key, ticker]) => [key, ticker.lastPrice])), [tickers]);
  const { reloadFills } = paper;

  useEffect(() => {
    if (tab === "history") void reloadFills();
  }, [tab, reloadFills]);

  const equity = snapshot ? equityOf(snapshot, prices) : 0;
  const profit = snapshot ? equity - snapshot.account.startingBalance : 0;

  return (
    <aside aria-label={t("panel")} className="absolute inset-0 z-40 flex flex-col bg-background md:relative md:inset-auto md:w-80 md:shrink-0 md:border-l">
      <div className="flex items-center gap-2 border-b px-3 py-2">
        <h2 className="eyebrow flex-1">{t("panel")}</h2>
        <button type="button" onClick={() => setResetOpen(true)} aria-label={t("reset")} title={t("reset")} className="text-muted-foreground hover:text-foreground">
          <RotateCcw aria-hidden="true" className="size-4" />
        </button>
        <button type="button" onClick={onClose} aria-label={t("close")} className="text-muted-foreground hover:text-foreground">
          <X aria-hidden="true" className="size-4" />
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto">
        {snapshot ? (
          <>
            <dl aria-label={t("summary")} className="grid grid-cols-2 gap-x-3 gap-y-1 border-b px-3 py-2 text-sm">
              <dt className="text-muted-foreground">{t("equity")}</dt>
              <dd className="text-right font-mono tabular-nums">{money(equity, locale)}</dd>
              <dt className="text-muted-foreground">{t("cash")}</dt>
              <dd className="text-right font-mono tabular-nums">{money(snapshot.account.cash, locale)}</dd>
              <dt className="text-muted-foreground">{t("profit")}</dt>
              <dd className={cn("text-right font-mono tabular-nums", profit >= 0 ? "text-market-up" : "text-market-down")}>
                {money(profit, locale)} ({formatPercent((profit / snapshot.account.startingBalance) * 100, locale)})
              </dd>
            </dl>
            <OrderTicket symbol={symbol} commodity={assetClass === "commodity"} price={prices[symbol]} cash={snapshot.account.cash} />
            <div role="tablist" aria-label={t("panel")} className="flex border-y text-sm">
              {(["positions", "orders", "history"] as const).map((key) => (
                <button
                  key={key}
                  type="button"
                  role="tab"
                  aria-selected={tab === key}
                  onClick={() => setTab(key)}
                  className={cn("flex-1 px-2 py-2 text-muted-foreground", tab === key && "border-b-2 border-primary text-foreground")}
                >
                  {t(`tabs.${key}`, { count: key === "positions" ? snapshot.positions.length : key === "orders" ? snapshot.orders.length : paper.fills.length })}
                </button>
              ))}
            </div>
            <div role="tabpanel">
              {tab === "positions" ? <Positions positions={snapshot.positions} prices={prices} /> : null}
              {tab === "orders" ? <Orders /> : null}
              {tab === "history" ? <History /> : null}
            </div>
          </>
        ) : (
          <p role="status" className="p-4 text-sm text-muted-foreground">
            {t("loading")}
          </p>
        )}
      </div>
      <p className="border-t px-3 py-2 text-xs text-muted-foreground">{t("disclaimer", { fee: formatPercent(PAPER_FEE_RATE * 100, locale).replace("+", "") })}</p>
      <ResetDialog open={resetOpen} onClose={() => setResetOpen(false)} />
    </aside>
  );
}

function OrderTicket({ symbol, commodity, price, cash }: { symbol: string; commodity: boolean; price: number | undefined; cash: number }) {
  const t = useTranslations("paper");
  const locale = useLocale();
  const errorMessage = useErrorMessage();
  const { placeOrder } = usePaper();
  const [side, setSide] = useState<OrderSide>("buy");
  const [type, setType] = useState<OrderType>("market");
  const [quantity, setQuantity] = useState("");
  const [orderPrice, setOrderPrice] = useState("");
  const [takeProfit, setTakeProfit] = useState("");
  const [stopLoss, setStopLoss] = useState("");
  const [error, setError] = useState<unknown>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  // Commodity contracts are quoted in USDT too, but the paper broker trades crypto pairs only.
  const supported = symbol.endsWith(PAPER_QUOTE) && !commodity;
  const issues = fieldIssuesOf(error);
  const reference = type === "market" ? price : parseNumber(orderPrice);
  const value = (parseNumber(quantity) ?? 0) * (reference ?? 0);

  function fillShare(share: number) {
    if (!reference || !(reference > 0)) return;
    const amount = (cash * share) / (reference * (1 + PAPER_FEE_RATE));
    setQuantity(String(Number(amount.toFixed(6))));
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError(null);
    setNotice(null);
    setBusy(true);
    try {
      const priceValue = parseNumber(orderPrice);
      const result = await placeOrder({
        symbol,
        side,
        type,
        quantity: parseNumber(quantity) ?? 0,
        limitPrice: type === "limit" ? priceValue : undefined,
        stopPrice: type === "stop" ? priceValue : undefined,
        takeProfit: parseNumber(takeProfit),
        stopLoss: parseNumber(stopLoss),
      });
      setNotice(
        result.fill
          ? t("filled", { side: t(`sides.${side}`), quantity: quantityText(result.fill.quantity, locale), symbol, price: formatTickerPrice(result.fill.price, locale) })
          : t("placed", { type: t(`types.${type}`) }),
      );
      setQuantity("");
      setTakeProfit("");
      setStopLoss("");
    } catch (failure) {
      setError(failure);
    } finally {
      setBusy(false);
    }
  }

  if (!supported) {
    return <p className="border-b px-3 py-3 text-sm text-muted-foreground">{commodity ? t("cryptoOnly", { quote: PAPER_QUOTE }) : t("unsupported", { symbol, quote: PAPER_QUOTE })}</p>;
  }
  return (
    <form onSubmit={submit} noValidate aria-label={t("ticket")} className="grid gap-2 border-b px-3 py-3 text-sm">
      <div className="flex items-baseline justify-between">
        <span className="font-mono font-semibold">{symbol}</span>
        <span className="font-mono text-xs text-muted-foreground">{price ? formatTickerPrice(price, locale) : "–"}</span>
      </div>
      <div role="radiogroup" aria-label={t("side")} className="grid grid-cols-2 gap-1">
        {(["buy", "sell"] as const).map((option) => (
          <button
            key={option}
            type="button"
            role="radio"
            aria-checked={side === option}
            onClick={() => setSide(option)}
            className={cn(
              "border py-1.5 font-medium",
              side === option ? (option === "buy" ? "border-market-up bg-market-up/15 text-market-up" : "border-market-down bg-market-down/15 text-market-down") : "text-muted-foreground",
            )}
          >
            {t(`sides.${option}`)}
          </button>
        ))}
      </div>
      <Field label={t("type")} id="paperType">
        <select id="paperType" value={type} onChange={(event) => setType(event.target.value as OrderType)} className="h-9 w-full border border-input bg-field px-2">
          {ORDER_TYPES.map((option) => (
            <option key={option} value={option}>
              {t(`types.${option}`)}
            </option>
          ))}
        </select>
      </Field>
      {type !== "market" ? (
        <Field label={type === "limit" ? t("limitPrice") : t("stopPrice")} id="paperPrice" error={issues.limitPrice || issues.stopPrice ? t("invalidPrice") : undefined}>
          <input id="paperPrice" inputMode="decimal" value={orderPrice} onChange={(event) => setOrderPrice(event.target.value)} className="h-9 w-full border border-input bg-field px-2 font-mono" />
        </Field>
      ) : null}
      <Field label={t("quantity")} id="paperQuantity" error={issues.quantity ? t("invalidQuantity") : undefined} hint={t("value", { value: money(value > 0 ? value : 0, locale), quote: PAPER_QUOTE })}>
        <input id="paperQuantity" inputMode="decimal" value={quantity} onChange={(event) => setQuantity(event.target.value)} className="h-9 w-full border border-input bg-field px-2 font-mono" />
      </Field>
      {side === "buy" ? (
        <div className="flex gap-1">
          {[0.25, 0.5, 1].map((share) => (
            <button key={share} type="button" onClick={() => fillShare(share)} className="flex-1 border py-0.5 font-mono text-xs text-muted-foreground hover:text-foreground">
              {share * 100} %
            </button>
          ))}
        </div>
      ) : null}
      <div className="grid grid-cols-2 gap-2">
        <Field label={t("takeProfit")} id="paperTakeProfit" error={issues.takeProfit ? t("invalidTakeProfit") : undefined}>
          <input id="paperTakeProfit" inputMode="decimal" value={takeProfit} onChange={(event) => setTakeProfit(event.target.value)} className="h-9 w-full border border-input bg-field px-2 font-mono" />
        </Field>
        <Field label={t("stopLoss")} id="paperStopLoss" error={issues.stopLoss ? t("invalidStopLoss") : undefined}>
          <input id="paperStopLoss" inputMode="decimal" value={stopLoss} onChange={(event) => setStopLoss(event.target.value)} className="h-9 w-full border border-input bg-field px-2 font-mono" />
        </Field>
      </div>
      <FormAlert message={error && Object.keys(issues).length === 0 ? errorMessage(error) : null} />
      {notice ? (
        <p role="status" className="text-xs text-market-up">
          {notice}
        </p>
      ) : null}
      <Button type="submit" disabled={busy} className={side === "buy" ? "bg-market-up text-white hover:bg-market-up/90" : "bg-market-down text-white hover:bg-market-down/90"}>
        {t(side === "buy" ? "submitBuy" : "submitSell", { symbol })}
      </Button>
    </form>
  );
}

function Field({ label, id, error, hint, children }: { label: string; id: string; error?: string; hint?: string; children: ReactNode }) {
  return (
    <div className="grid gap-1">
      <label htmlFor={id} className="eyebrow">
        {label}
      </label>
      {children}
      {error ? <span className="text-xs text-destructive">{error}</span> : null}
      {hint ? <span className="text-xs text-muted-foreground">{hint}</span> : null}
    </div>
  );
}

function Positions({ positions, prices }: { positions: PaperPosition[]; prices: Record<string, number | undefined> }) {
  const t = useTranslations("paper");
  const locale = useLocale();
  const { closePosition } = usePaper();
  const [editing, setEditing] = useState<PaperPosition | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  if (positions.length === 0) {
    return <p className="p-3 text-sm text-muted-foreground">{t("noPositions")}</p>;
  }
  return (
    <>
      {failure ? (
        <p role="alert" className="px-3 pt-2 text-xs text-destructive">
          {failure}
        </p>
      ) : null}
      <ul aria-label={t("tabs.positions", { count: positions.length })} className="divide-y">
        {positions.map((position) => {
          const price = prices[position.symbol];
          const pnl = price === undefined ? undefined : unrealizedOf(position, price);
          return (
            <li key={position.symbol} className="grid gap-1 px-3 py-2 text-sm">
              <div className="flex items-center gap-2">
                <span className={cn("font-mono text-xs uppercase", position.quantity > 0 ? "text-market-up" : "text-market-down")}>{position.quantity > 0 ? t("long") : t("short")}</span>
                <span className="font-mono font-semibold">{position.symbol}</span>
                <span className="ml-auto font-mono tabular-nums">{quantityText(Math.abs(position.quantity), locale)}</span>
              </div>
              <div className="flex items-center gap-2 font-mono text-xs text-muted-foreground">
                <span>{t("entry", { price: formatTickerPrice(position.avgPrice, locale) })}</span>
                {pnl !== undefined ? <span className={cn("ml-auto", pnl >= 0 ? "text-market-up" : "text-market-down")}>{money(pnl, locale)}</span> : null}
              </div>
              <div className="flex items-center gap-2 text-xs">
                <span className="text-muted-foreground">
                  {t("brackets", {
                    takeProfit: position.takeProfit === null ? "–" : formatTickerPrice(position.takeProfit, locale),
                    stopLoss: position.stopLoss === null ? "–" : formatTickerPrice(position.stopLoss, locale),
                  })}
                </span>
                <button type="button" onClick={() => setEditing(position)} className="ml-auto underline-offset-2 hover:underline">
                  {t("editBrackets")}
                </button>
                <button
                  type="button"
                  onClick={() => closePosition(position.symbol).then(() => setFailure(null), () => setFailure(t("actionFailed")))}
                  className="font-medium text-primary hover:underline"
                  aria-label={t("closePosition", { symbol: position.symbol })}
                >
                  {t("closeShort")}
                </button>
              </div>
            </li>
          );
        })}
      </ul>
      <BracketsDialog position={editing} onClose={() => setEditing(null)} />
    </>
  );
}

function Orders() {
  const t = useTranslations("paper");
  const locale = useLocale();
  const { snapshot, cancelOrder } = usePaper();
  const orders = snapshot?.orders ?? [];
  if (orders.length === 0) {
    return <p className="p-3 text-sm text-muted-foreground">{t("noOrders")}</p>;
  }
  return (
    <ul aria-label={t("tabs.orders", { count: orders.length })} className="divide-y">
      {orders.map((order) => (
        <li key={order.id} className="flex items-center gap-2 px-3 py-2 text-sm">
          <span className={cn("font-mono text-xs uppercase", order.side === "buy" ? "text-market-up" : "text-market-down")}>{t(`sides.${order.side}`)}</span>
          <span className="font-mono">{order.symbol}</span>
          <span className="text-xs text-muted-foreground">
            {t(`types.${order.type}`)} {formatTickerPrice(order.limitPrice ?? order.stopPrice ?? 0, locale)} · {quantityText(order.quantity, locale)}
          </span>
          <button
            type="button"
            onClick={() => void cancelOrder(order.id).catch((error: unknown) => console.warn("Order could not be cancelled", error))}
            aria-label={t("cancelOrder", { symbol: order.symbol })}
            className="ml-auto text-muted-foreground hover:text-foreground"
          >
            <X aria-hidden="true" className="size-3.5" />
          </button>
        </li>
      ))}
    </ul>
  );
}

function History() {
  const t = useTranslations("paper");
  const locale = useLocale();
  const { fills } = usePaper();
  if (fills.length === 0) {
    return <p className="p-3 text-sm text-muted-foreground">{t("noHistory")}</p>;
  }
  return (
    <ul aria-label={t("tabs.history", { count: fills.length })} className="divide-y">
      {fills.map((fill) => (
        <li key={fill.id} className="grid gap-0.5 px-3 py-2 text-sm">
          <span className="flex items-center gap-2">
            <span className={cn("font-mono text-xs uppercase", fill.side === "buy" ? "text-market-up" : "text-market-down")}>{t(`sides.${fill.side}`)}</span>
            <span className="font-mono">{fill.symbol}</span>
            <span className="ml-auto font-mono tabular-nums">
              {quantityText(fill.quantity, locale)} × {formatTickerPrice(fill.price, locale)}
            </span>
          </span>
          <span className="flex items-center gap-2 font-mono text-xs text-muted-foreground">
            <span>{new Intl.DateTimeFormat(locale, { dateStyle: "short", timeStyle: "short" }).format(new Date(fill.createdAt))}</span>
            <span>{t(`reasons.${fill.reason}`)}</span>
            {fill.realizedPnl !== 0 ? <span className={cn("ml-auto", fill.realizedPnl >= 0 ? "text-market-up" : "text-market-down")}>{money(fill.realizedPnl, locale)}</span> : null}
          </span>
        </li>
      ))}
    </ul>
  );
}

function BracketsDialog({ position, onClose }: { position: PaperPosition | null; onClose: () => void }) {
  return (
    <Dialog open={position !== null} onOpenChange={(open) => (open ? undefined : onClose())}>
      <DialogContent className="sm:max-w-sm">{position ? <BracketsForm key={position.symbol} position={position} onClose={onClose} /> : null}</DialogContent>
    </Dialog>
  );
}

function BracketsForm({ position, onClose }: { position: PaperPosition; onClose: () => void }) {
  const t = useTranslations("paper");
  const { setBrackets } = usePaper();
  const [takeProfit, setTakeProfit] = useState(position.takeProfit === null ? "" : String(position.takeProfit));
  const [stopLoss, setStopLoss] = useState(position.stopLoss === null ? "" : String(position.stopLoss));
  const [error, setError] = useState<unknown>(null);
  const issues = fieldIssuesOf(error);
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    try {
      await setBrackets(position.symbol, parseNumber(takeProfit) ?? null, parseNumber(stopLoss) ?? null);
      onClose();
    } catch (failure) {
      setError(failure);
    }
  }
  return (
    <form onSubmit={submit} noValidate className="grid gap-4">
      <DialogHeader>
        <DialogTitle>{t("bracketsTitle", { symbol: position.symbol })}</DialogTitle>
        <DialogDescription>{t("bracketsDescription")}</DialogDescription>
      </DialogHeader>
      <Field label={t("takeProfit")} id="bracketTakeProfit" error={issues.takeProfit ? t("invalidTakeProfit") : undefined}>
        <input id="bracketTakeProfit" inputMode="decimal" value={takeProfit} onChange={(event) => setTakeProfit(event.target.value)} className="h-10 w-full border border-input bg-field px-2 font-mono" />
      </Field>
      <Field label={t("stopLoss")} id="bracketStopLoss" error={issues.stopLoss ? t("invalidStopLoss") : undefined}>
        <input id="bracketStopLoss" inputMode="decimal" value={stopLoss} onChange={(event) => setStopLoss(event.target.value)} className="h-10 w-full border border-input bg-field px-2 font-mono" />
      </Field>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t("cancel")}
        </Button>
        <Button type="submit">{t("save")}</Button>
      </DialogFooter>
    </form>
  );
}

function ResetDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const t = useTranslations("paper");
  const { reset } = usePaper();
  const [balance, setBalance] = useState(String(DEFAULT_STARTING_BALANCE));
  const [invalid, setInvalid] = useState(false);
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const value = parseNumber(balance);
    if (value === undefined || !(value >= 100 && value <= 100_000_000)) {
      setInvalid(true);
      return;
    }
    try {
      await reset(value);
      onClose();
    } catch (error) {
      console.warn("Paper account could not be reset", error);
      setInvalid(true);
    }
  }
  return (
    <Dialog open={open} onOpenChange={(next) => (next ? undefined : onClose())}>
      <DialogContent className="sm:max-w-sm">
        <form onSubmit={submit} noValidate className="grid gap-4">
          <DialogHeader>
            <DialogTitle>{t("resetTitle")}</DialogTitle>
            <DialogDescription>{t("resetDescription")}</DialogDescription>
          </DialogHeader>
          <Field label={t("startingBalance", { quote: PAPER_QUOTE })} id="paperBalance" error={invalid ? t("invalidBalance") : undefined}>
            <input id="paperBalance" inputMode="decimal" value={balance} onChange={(event) => setBalance(event.target.value)} className="h-10 w-full border border-input bg-field px-2 font-mono" />
          </Field>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t("cancel")}
            </Button>
            <Button type="submit" variant="destructive">
              {t("resetConfirm")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
