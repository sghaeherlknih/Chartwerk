/**
 * Formatting for alerts, which may belong to any symbol (and so any price precision).
 */

/** A price with at least two and at most eight decimals, e.g. "106.000,00" or "0,00001234". */
export function formatAlertPrice(value: number, locale: string): string {
  return new Intl.NumberFormat(locale, { minimumFractionDigits: 2, maximumFractionDigits: 8 }).format(value);
}

/** Date and time of a log entry in the viewer's time zone. */
export function formatAlertTime(iso: string, locale: string): string {
  return new Intl.DateTimeFormat(locale, { dateStyle: "short", timeStyle: "medium" }).format(new Date(iso));
}
