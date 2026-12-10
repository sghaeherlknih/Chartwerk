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

/** Axis labels never show more decimals than this. */
const MAX_AXIS_DECIMALS = 8;

/**
 * Decimals for an axis label: the symbol's precision, more for values below 1 so that at least two
 * significant digits show (a funding rate of 0.0003 % is not "0.00").
 */
function axisDecimals(value: number, precision: number): number {
  const magnitude = Math.abs(value);
  if (!Number.isFinite(magnitude) || magnitude === 0 || magnitude >= 1) {
    return precision;
  }
  return Math.min(MAX_AXIS_DECIMALS, Math.max(precision, Math.ceil(-Math.log10(magnitude)) + 1));
}

/**
 * Formats single axis labels (last value, crosshair) with at least `precision` decimals, more for
 * small values: a funding rate of 0.0003 % is not "0.00".
 */
export function axisPriceFormatter(locale: string, precision: number): (price: number) => string {
  const formats = formattersByDecimals(locale);
  return (price: number) => formats(axisDecimals(price, precision))(price);
}

/** Formats the tick marks of one price scale with the same decimals: enough to tell neighbours apart. */
export function axisTickmarksFormatter(locale: string, precision: number): (prices: readonly number[]) => string[] {
  const formats = formattersByDecimals(locale);
  return (prices: readonly number[]) => {
    const step = smallestGap(prices);
    return prices.map(formats(Number.isFinite(step) ? stepDecimals(step, precision) : precision));
  };
}

/** Compact labels never show more decimals than this ("12,512 Mrd."). */
const MAX_COMPACT_DECIMALS = 3;

/** Formats single axis labels of amounts compactly, as the legend does ("12,51 Mrd."). */
export function axisVolumeFormatter(locale: string): (value: number) => string {
  const format = new Intl.NumberFormat(locale, { notation: "compact", maximumFractionDigits: 2 });
  return (value: number) => format.format(value);
}

/** Formats the tick marks of an amount scale compactly, with enough decimals to tell neighbours apart. */
export function axisVolumeTickmarksFormatter(locale: string): (values: readonly number[]) => string[] {
  const made = new Map<number, Intl.NumberFormat>();
  return (values: readonly number[]) => {
    const step = smallestGap(values);
    const largest = Math.max(0, ...values.map(Math.abs));
    // Compact notation groups by thousands (Mio., Mrd.); the decimals follow the largest tick's group.
    const group = largest >= 1000 ? 10 ** (3 * Math.floor(Math.log10(largest) / 3)) : 1;
    const decimals = Number.isFinite(step) ? Math.min(MAX_COMPACT_DECIMALS, stepDecimals(step / group, 0)) : 0;
    let format = made.get(decimals);
    if (!format) {
      format = new Intl.NumberFormat(locale, { notation: "compact", minimumFractionDigits: decimals, maximumFractionDigits: decimals });
      made.set(decimals, format);
    }
    return values.map((value) => format.format(value));
  };
}

/** The smallest distance between neighbouring tick marks; Infinity for fewer than two. */
function smallestGap(values: readonly number[]): number {
  let step = Infinity;
  for (let i = 1; i < values.length; i++) {
    const gap = Math.abs(values[i] - values[i - 1]);
    if (gap > 0) step = Math.min(step, gap);
  }
  return step;
}

/** The fewest decimals, at least `precision`, that show a tick spacing exactly. */
function stepDecimals(step: number, precision: number): number {
  for (let decimals = precision; decimals < MAX_AXIS_DECIMALS; decimals++) {
    const scaled = step * 10 ** decimals;
    if (Math.abs(scaled - Math.round(scaled)) < 1e-6 * scaled) {
      return decimals;
    }
  }
  return MAX_AXIS_DECIMALS;
}

/** Price formatters of the locale, made once per number of decimals (axes format on every frame). */
function formattersByDecimals(locale: string): (decimals: number) => (price: number) => string {
  const made = new Map<number, (price: number) => string>();
  return (decimals) => {
    let format = made.get(decimals);
    if (!format) {
      format = priceFormatter(locale, decimals);
      made.set(decimals, format);
    }
    return format;
  };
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
