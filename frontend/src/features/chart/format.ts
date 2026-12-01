/**
 * Locale-aware formatting for chart labels. Times are shown in the viewer's time zone; the chart
 * library itself would show UTC.
 */

/** Tick mark kinds of the chart's time axis (values of lightweight-charts' TickMarkType). */
export const TICK_MARK = { year: 0, month: 1, dayOfMonth: 2, time: 3, timeWithSeconds: 4 } as const;

const tickFormats: Record<number, Intl.DateTimeFormatOptions> = {
  [TICK_MARK.year]: { year: "numeric" },
  [TICK_MARK.month]: { month: "short" },
  [TICK_MARK.dayOfMonth]: { day: "numeric", month: "short" },
  [TICK_MARK.time]: { hour: "2-digit", minute: "2-digit" },
  [TICK_MARK.timeWithSeconds]: { hour: "2-digit", minute: "2-digit", second: "2-digit" },
};

/** Formats a time-axis label for a bar time in Unix seconds. */
export function formatTickMark(time: number, tickMarkType: number, locale: string, timeZone?: string): string {
  const options = tickFormats[tickMarkType] ?? tickFormats[TICK_MARK.time];
  return new Intl.DateTimeFormat(locale, { ...options, timeZone }).format(time * 1000);
}

/** Formats the crosshair time label; seconds only for second candles. */
export function formatCrosshairTime(time: number, withSeconds: boolean, locale: string, timeZone?: string): string {
  return new Intl.DateTimeFormat(locale, {
    dateStyle: "medium",
    timeStyle: withSeconds ? "medium" : "short",
    timeZone,
  }).format(time * 1000);
}

/** Returns a price formatter with a fixed number of decimals. */
export function priceFormatter(locale: string, precision: number): (price: number) => string {
  const format = new Intl.NumberFormat(locale, {
    minimumFractionDigits: precision,
    maximumFractionDigits: precision,
  });
  return (price: number) => format.format(price);
}

/** Formats a signed percentage such as "+2,35 %". */
export function formatPercent(value: number, locale: string): string {
  return new Intl.NumberFormat(locale, {
    style: "percent",
    signDisplay: "exceptZero",
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  }).format(value / 100);
}

/** Formats large volumes compactly, e.g. "12,3 Tsd.". */
export function formatVolume(value: number, locale: string): string {
  return new Intl.NumberFormat(locale, { notation: "compact", maximumFractionDigits: 2 }).format(value);
}

export type DurationUnits = { days: string; hours: string; minutes: string; seconds: string };

/** Formats a span with its two largest units, e.g. "3 T 4 Std" or "-12 Min 30 s". */
export function formatDuration(totalSeconds: number, units: DurationUnits): string {
  const sign = totalSeconds < 0 ? "-" : "";
  let rest = Math.round(Math.abs(totalSeconds));
  const sizes = [
    [86_400, units.days],
    [3_600, units.hours],
    [60, units.minutes],
    [1, units.seconds],
  ] as const;
  const parts: string[] = [];
  for (const [index, [size, unit]] of sizes.entries()) {
    const amount = Math.floor(rest / size);
    rest -= amount * size;
    if (amount > 0) {
      parts.push(`${amount} ${unit}`);
      // Only the next smaller unit may follow, and only if it is not zero.
      const [nextSize, nextUnit] = sizes[index + 1] ?? [];
      const next = nextSize ? Math.floor(rest / nextSize) : 0;
      if (next > 0) parts.push(`${next} ${nextUnit}`);
      break;
    }
  }
  return sign + (parts.length > 0 ? parts.join(" ") : `0 ${units.seconds}`);
}
