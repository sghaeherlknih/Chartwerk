"use client";

/**
 * The words of an alert in the user's language: what it watches and its level, and the price or
 * figure when it fired. Shared by the toasts, the panel and system notifications.
 */
import { useLocale, useTranslations } from "next-intl";
import { useMemo } from "react";
import { formatAlertLevel } from "./format";
import type { AlertCondition, AlertMetric } from "./types";

export type AlertText = {
  /** "BTCUSDT kreuzt nach oben 106.000,00" or "BTCUSDT Funding über 0,05 %". */
  title: (symbol: string, metric: AlertMetric | undefined, condition: AlertCondition, level: number) => string;
  /** What the alert watches beside the price, e.g. "Funding"; "" for the price. */
  metricName: (metric: AlertMetric | undefined) => string;
  /** "Kurs 106.010,50" or "Wert 0,0123 %". */
  value: (metric: AlertMetric | undefined, value: number) => string;
  level: (metric: AlertMetric | undefined, value: number) => string;
};

export function useAlertText(): AlertText {
  const t = useTranslations("alerts");
  const locale = useLocale();
  return useMemo(() => {
    const watchesPrice = (metric: AlertMetric | undefined) => metric === undefined || metric === "price";
    const metricName = (metric: AlertMetric | undefined) => (watchesPrice(metric) ? "" : t(`metricNames.${metric}`));
    return {
      title: (symbol, metric, condition, level) => {
        const values = { symbol, condition: t(`conditions.${condition}`), level: formatAlertLevel(level, metric, locale) };
        return watchesPrice(metric) ? t("toastTitle", values) : t("metricTitle", { ...values, metric: metricName(metric) });
      },
      metricName,
      value: (metric, value) =>
        watchesPrice(metric) ? t("toastPrice", { price: formatAlertLevel(value, metric, locale) }) : t("toastValue", { value: formatAlertLevel(value, metric, locale) }),
      level: (metric, value) => formatAlertLevel(value, metric, locale),
    };
  }, [t, locale]);
}
