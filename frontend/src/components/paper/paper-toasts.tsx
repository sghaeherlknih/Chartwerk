"use client";

/**
 * Toasts for executions the backend did on its own (limit and stop orders, take-profit,
 * stop-loss) or rejected; shown above every page like the alert toasts.
 */
import { ArrowLeftRight, X } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useEffect } from "react";
import { usePaper, type PaperToast } from "@/features/paper/paper-provider";
import { formatTickerPrice } from "../watchlist/watchlist-panel";

export const PAPER_TOAST_DURATION = 12_000;

export function PaperToasts() {
  const { toasts, dismissToast } = usePaper();
  const t = useTranslations("paper");
  return (
    <div aria-live="polite" aria-label={t("toastRegion")} className="pointer-events-none fixed right-[calc(0.5rem+env(safe-area-inset-right))] bottom-[calc(4.5rem+env(safe-area-inset-bottom))] z-50 grid w-[min(22rem,calc(100vw-1rem))] gap-2 md:bottom-[calc(1rem+env(safe-area-inset-bottom))]">
      {toasts.map((toast) => (
        <Toast key={toast.id} toast={toast} onDismiss={dismissToast} />
      ))}
    </div>
  );
}

function Toast({ toast, onDismiss }: { toast: PaperToast; onDismiss: (id: string) => void }) {
  const t = useTranslations("paper");
  const locale = useLocale();
  const { fill, order } = toast.notification;

  useEffect(() => {
    const timer = window.setTimeout(() => onDismiss(toast.id), PAPER_TOAST_DURATION);
    return () => window.clearTimeout(timer);
  }, [onDismiss, toast.id]);

  const text = fill
    ? t("toastFill", {
        reason: t(`reasons.${fill.reason}`),
        side: t(`sides.${fill.side}`),
        quantity: new Intl.NumberFormat(locale, { maximumFractionDigits: 8 }).format(fill.quantity),
        symbol: fill.symbol,
        price: formatTickerPrice(fill.price, locale),
      })
    : t("toastRejected", { symbol: order?.symbol ?? "" });
  return (
    <div role="status" className="pointer-events-auto flex items-start gap-3 border border-border bg-card/95 p-3 text-sm shadow-lg backdrop-blur">
      <ArrowLeftRight aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-primary" />
      <p className="min-w-0 flex-1">{text}</p>
      <button type="button" onClick={() => onDismiss(toast.id)} aria-label={t("dismiss")} className="text-muted-foreground hover:text-foreground">
        <X aria-hidden="true" className="size-4" />
      </button>
    </div>
  );
}
