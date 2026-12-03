"use client";

/**
 * "My purchases" below the BTCEUR and BTCUSD charts: the bitcoin still held according to
 * BTCTracker, each purchase with its price, cost, value and gain or loss at the current price,
 * and the totals. Estimated purchases are marked; dollar amounts use the rate of the day of
 * purchase. Data classification: Confidential, shown only to the account the backend allows.
 */
import { X } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { formatPercent } from "@/features/chart/format";
import type { Currency, PurchaseSummary } from "@/features/portfolio/portfolio";
import type { PortfolioState } from "@/features/portfolio/use-portfolio";
import { cn } from "@/lib/utils";

type PurchasesPanelProps = {
  state: PortfolioState;
  summary: PurchaseSummary | null;
  currency: Currency;
  onClose: () => void;
};

const BTC_DIGITS = 8;

export function PurchasesPanel({ state, summary, currency, onClose }: PurchasesPanelProps) {
  const t = useTranslations("portfolio");
  const locale = useLocale();
  const money = (value: number | null, signed = false) =>
    value === null ? "–" : new Intl.NumberFormat(locale, { style: "currency", currency, signDisplay: signed ? "exceptZero" : "auto" }).format(value);
  const btc = (value: number) => new Intl.NumberFormat(locale, { minimumFractionDigits: BTC_DIGITS, maximumFractionDigits: BTC_DIGITS }).format(value);
  const percent = (share: number | null) => (share === null ? "–" : formatPercent(share * 100, locale));
  // Gain with its share, or a single dash when there is no cost to compare with.
  const gain = (profit: number | null, share: number | null) => (profit === null ? "–" : `${money(profit, true)} (${percent(share)})`);
  const day = (iso: string) => new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeZone: "UTC" }).format(new Date(`${iso}T00:00:00Z`));
  const moment = (seconds: number) => new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(new Date(seconds * 1000));
  const tone = (value: number | null) => (value === null || value === 0 ? undefined : value > 0 ? "text-market-up" : "text-market-down");

  return (
    <section aria-label={t("panel")} className="flex h-[45vh] shrink-0 flex-col border-t bg-card md:h-72">
      <div className="flex items-center gap-2 border-b px-2 py-1">
        <h2 className="eyebrow shrink-0 px-1">{t("panel")}</h2>
        <span className="truncate text-xs text-muted-foreground">
          {state.status === "ready" ? t(state.stale ? "staleAsOf" : "asOf", { time: moment(Date.parse(state.fetchedAt) / 1000) }) : null}
        </span>
        <button type="button" onClick={onClose} aria-label={t("close")} className="ml-auto text-muted-foreground hover:text-foreground">
          <X aria-hidden="true" className="size-4" />
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-auto">
        {state.status === "loading" ? (
          <p className="p-3 text-sm text-muted-foreground">{t("loading")}</p>
        ) : state.status === "error" ? (
          <p role="alert" className="p-3 text-sm text-destructive">
            {t("unavailable")}
          </p>
        ) : !summary || summary.rows.length === 0 ? (
          <p className="p-3 text-sm text-muted-foreground">{t("empty")}</p>
        ) : (
          <>
            <dl aria-label={t("totals")} className="grid grid-cols-2 gap-x-4 gap-y-1 border-b p-3 text-sm sm:grid-cols-3 lg:grid-cols-6">
              <Figure label={t("holding")} value={`${btc(summary.btc)} BTC`} />
              <Figure label={t("cost")} value={money(summary.cost)} />
              <Figure label={t("value")} value={money(summary.value)} />
              <Figure label={t("profit")} value={gain(summary.profit, summary.profitShare)} className={tone(summary.profit)} />
              <Figure label={t("averagePrice")} value={money(summary.averagePrice)} />
              <Figure label={t("taxFreeNow")} value={`${btc(summary.taxFreeBtc)} BTC`} />
            </dl>
            {summary.withoutCost > 0 ? <p className="px-3 pt-2 text-xs text-muted-foreground">{t("withoutRate", { count: summary.withoutCost })}</p> : null}
            <table className="w-full text-xs">
              <thead className="eyebrow sticky top-0 bg-card text-muted-foreground">
                <tr>
                  <th scope="col" className="px-2 py-1 text-left font-normal">{t("columns.date")}</th>
                  <th scope="col" className="px-2 py-1 text-right font-normal">{t("columns.btc")}</th>
                  <th scope="col" className="px-2 py-1 text-right font-normal">{t("columns.buyPrice")}</th>
                  <th scope="col" className="px-2 py-1 text-right font-normal">{t("columns.cost")}</th>
                  <th scope="col" className="px-2 py-1 text-right font-normal">{t("columns.value")}</th>
                  <th scope="col" className="px-2 py-1 text-right font-normal">{t("columns.profit")}</th>
                  <th scope="col" className="px-2 py-1 text-right font-normal">{t("columns.taxFree")}</th>
                </tr>
              </thead>
              <tbody className="font-mono tabular-nums">
                {[...summary.rows].reverse().map((row, index) => (
                  <tr key={`${row.time}-${index}`} className="border-t">
                    <td className="px-2 py-1 whitespace-nowrap">
                      {moment(row.time)}
                      {row.estimated ? (
                        <span className="ml-1 font-sans text-muted-foreground" title={t("estimatedHint")}>
                          ({t("estimated")})
                        </span>
                      ) : null}
                    </td>
                    <td className="px-2 py-1 text-right">{btc(row.btc)}</td>
                    <td className="px-2 py-1 text-right">{money(row.buyPrice)}</td>
                    <td className="px-2 py-1 text-right">{money(row.cost)}</td>
                    <td className="px-2 py-1 text-right">{money(row.value)}</td>
                    <td className={cn("px-2 py-1 text-right whitespace-nowrap", tone(row.profit))}>
                      {gain(row.profit, row.profitShare)}
                    </td>
                    <td className={cn("px-2 py-1 text-right whitespace-nowrap", row.taxFree && "text-market-up")}>{row.taxFree ? t("taxFreeSince", { date: day(row.taxFreeFrom) }) : day(row.taxFreeFrom)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </>
        )}
      </div>
    </section>
  );
}

function Figure({ label, value, className }: { label: string; value: string; className?: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className={cn("truncate font-mono tabular-nums", className)}>{value}</dd>
    </div>
  );
}
