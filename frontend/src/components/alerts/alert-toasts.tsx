"use client";

/**
 * Toasts for fired alerts, top right above every page. Each one closes on click or after a
 * while; the log in the alerts panel keeps them all.
 */
import { BellRing, X } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useEffect } from "react";
import { useAlerts, type AlertToast } from "@/features/alerts/alerts-provider";
import { formatAlertPrice } from "@/features/alerts/format";

/** How long a toast stays (ms). */
export const TOAST_DURATION = 15_000;

export function AlertToasts() {
  const { toasts, dismissToast } = useAlerts();
  const t = useTranslations("alerts");
  return (
    <div aria-live="assertive" aria-label={t("toastRegion")} className="pointer-events-none fixed top-[calc(4rem+env(safe-area-inset-top))] right-[calc(0.5rem+env(safe-area-inset-right))] z-50 grid w-[min(22rem,calc(100vw-1rem))] gap-2">
      {toasts.map((toast) => (
        <Toast key={toast.id} toast={toast} onDismiss={dismissToast} />
      ))}
    </div>
  );
}

function Toast({ toast, onDismiss }: { toast: AlertToast; onDismiss: (id: string) => void }) {
  const t = useTranslations("alerts");
  const locale = useLocale();
  const { event } = toast;

  // onDismiss is stable, so the timer runs once per toast however often the list re-renders.
  useEffect(() => {
    const timer = window.setTimeout(() => onDismiss(toast.id), TOAST_DURATION);
    return () => window.clearTimeout(timer);
  }, [onDismiss, toast.id]);

  return (
    <div role="alert" className="pointer-events-auto flex items-start gap-3 border border-primary/60 bg-card/95 p-3 shadow-lg backdrop-blur">
      <BellRing aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-primary" />
      <div className="min-w-0 flex-1 text-sm">
        <p className="font-medium">
          {t("toastTitle", { symbol: event.symbol, condition: t(`conditions.${event.condition}`), level: formatAlertPrice(event.level, locale) })}
        </p>
        <p className="font-mono text-xs text-muted-foreground">{t("toastPrice", { price: formatAlertPrice(event.price, locale) })}</p>
        {event.message ? <p className="mt-1 break-words">{event.message}</p> : null}
      </div>
      <button type="button" onClick={() => onDismiss(toast.id)} aria-label={t("dismiss")} className="text-muted-foreground hover:text-foreground">
        <X aria-hidden="true" className="size-4" />
      </button>
    </div>
  );
}
