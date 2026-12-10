/**
 * Formatting for alerts, which may belong to any symbol (and so any price precision) or watch a
 * derivatives figure in percent.
 */
import type { AlertMetric } from "./types";

/** A price with at least two and at most eight decimals, e.g. "106.000,00" or "0,00001234". */
export function formatAlertPrice(value: number, locale: string): string {
  return new Intl.NumberFormat(locale, { minimumFractionDigits: 2, maximumFractionDigits: 8 }).format(value);
}

/** A level or value in the unit of what the alert watches: a price, or a figure such as "0,015 %". */
export function formatAlertLevel(value: number, metric: AlertMetric | undefined, locale: string): string {
  if (metric === undefined || metric === "price") {
    return formatAlertPrice(value, locale);
  }
  return `${new Intl.NumberFormat(locale, { minimumFractionDigits: 2, maximumFractionDigits: 4 }).format(value)} %`;
}

/** Date and time of a log entry in the viewer's time zone. */
export function formatAlertTime(iso: string, locale: string): string {
  return new Intl.DateTimeFormat(locale, { dateStyle: "short", timeStyle: "medium" }).format(new Date(iso));
}
