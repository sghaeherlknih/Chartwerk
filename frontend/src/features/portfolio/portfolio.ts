/**
 * The owner's bitcoin purchases from BTCTracker (backend route /api/v1/portfolio/lots) in the
 * BTCEUR and BTCUSD charts: a marker on the bar of each purchase, the average purchase price, and
 * per purchase the gain or loss at the current price. Pure functions; the hook loads the data.
 * Data classification: Confidential (the owner's financial data). Kept in memory only.
 */
import type { Candle } from "@/features/chart/types";

/** One purchase that is still held, as the backend returns it. */
export type Lot = {
  /** ISO time of the purchase. */
  acquiredAt: string;
  sats: number;
  /** Cost in euro cents. */
  costCents: number;
  /** Cost in dollar cents at the dollar rate of the day of purchase; null without a rate. */
  costUsdCents: number | null;
  /** Date or cost is assumed, not proven. */
  estimated: boolean;
  /** First day free of tax, YYYY-MM-DD. */
  taxFreeFrom: string;
};

export type LotsResponse = { lots: Lot[]; fetchedAt: string; stale: boolean };

export type Currency = "EUR" | "USD";

/** The charts that show the purchases, with the currency their prices are in. */
export const PORTFOLIO_SYMBOLS: Readonly<Record<string, Currency>> = { BTCEUR: "EUR", BTCUSD: "USD" };

const SATS_PER_BTC = 100_000_000;
const CENTS = 100;

/** Currency of the chart's prices when the chart shows the purchases, otherwise null. */
export function portfolioCurrency(symbol: string): Currency | null {
  return PORTFOLIO_SYMBOLS[symbol] ?? null;
}

/** What a lot cost in the currency (in whole units), or null when that is not known. */
export function lotCost(lot: Lot, currency: Currency): number | null {
  const cents = currency === "EUR" ? lot.costCents : lot.costUsdCents;
  return cents === null ? null : cents / CENTS;
}

export type PurchaseRow = {
  /** Unix seconds. */
  time: number;
  btc: number;
  /** Price per bitcoin paid, null without a cost in the currency. */
  buyPrice: number | null;
  cost: number | null;
  /** Value at the current price, null while there is none. */
  value: number | null;
  /** Gain (positive) or loss (negative) at the current price. */
  profit: number | null;
  /** Gain or loss as a share of the cost, e.g. 0.25 for +25 %. */
  profitShare: number | null;
  estimated: boolean;
  taxFreeFrom: string;
  /** Free of tax today. */
  taxFree: boolean;
};

export type PurchaseSummary = {
  rows: PurchaseRow[];
  btc: number;
  /** Sums over the purchases with a cost in the currency. */
  cost: number;
  value: number | null;
  profit: number | null;
  profitShare: number | null;
  /** Average price per bitcoin paid, null without any cost in the currency. */
  averagePrice: number | null;
  /** Purchases without a cost in the currency (dollars: no rate of that day); not in the sums. */
  withoutCost: number;
  /** Bitcoin free of tax today. */
  taxFreeBtc: number;
};

/** The purchases with their gain or loss at price, oldest first. today is YYYY-MM-DD (UTC). */
export function summarize(lots: readonly Lot[], currency: Currency, price: number | null, today: string): PurchaseSummary {
  let btc = 0;
  let cost = 0;
  let costedBtc = 0;
  let withoutCost = 0;
  let taxFreeBtc = 0;
  const rows = lots
    .map((lot): PurchaseRow => {
      const amount = lot.sats / SATS_PER_BTC;
      const paid = lotCost(lot, currency);
      const value = price === null ? null : amount * price;
      const profit = value === null || paid === null ? null : value - paid;
      const taxFree = lot.taxFreeFrom <= today;
      btc += amount;
      if (taxFree) taxFreeBtc += amount;
      if (paid === null) {
        withoutCost += 1;
      } else {
        cost += paid;
        costedBtc += amount;
      }
      return {
        time: Math.floor(Date.parse(lot.acquiredAt) / 1000),
        btc: amount,
        buyPrice: paid === null ? null : paid / amount,
        cost: paid,
        value,
        profit,
        profitShare: profit === null || !paid ? null : profit / paid,
        estimated: lot.estimated,
        taxFreeFrom: lot.taxFreeFrom,
        taxFree,
      };
    })
    .sort((a, b) => a.time - b.time);
  const costedValue = price === null ? null : costedBtc * price;
  const profit = costedValue === null || costedBtc === 0 ? null : costedValue - cost;
  return {
    rows,
    btc,
    cost,
    value: price === null ? null : btc * price,
    profit,
    profitShare: profit === null || cost === 0 ? null : profit / cost,
    averagePrice: costedBtc > 0 ? cost / costedBtc : null,
    withoutCost,
    taxFreeBtc,
  };
}

export type PurchaseMarker = {
  /** Open time of the bar the purchases fall in. */
  time: number;
  btc: number;
  count: number;
  estimated: boolean;
};

/**
 * One marker per bar with purchases, on the bar that contains them, oldest first. Purchases
 * before the first loaded bar are left out; they appear once older bars are loaded.
 */
export function purchaseMarkers(rows: readonly PurchaseRow[], candles: readonly Candle[], barSeconds: number): PurchaseMarker[] {
  if (candles.length === 0) {
    return [];
  }
  const byBar = new Map<number, PurchaseMarker>();
  const lastEnd = candles[candles.length - 1].time + barSeconds;
  for (const row of rows) {
    if (row.time < candles[0].time || row.time >= lastEnd) {
      continue;
    }
    const time = candles[barIndexAt(candles, row.time)].time;
    const marker = byBar.get(time);
    if (marker) {
      marker.btc += row.btc;
      marker.count += 1;
      marker.estimated ||= row.estimated;
    } else {
      byBar.set(time, { time, btc: row.btc, count: 1, estimated: row.estimated });
    }
  }
  return [...byBar.values()].sort((a, b) => a.time - b.time);
}

/** Index of the last bar that opens at or before time; candles are sorted and time is not before the first. */
function barIndexAt(candles: readonly Candle[], time: number): number {
  let low = 0;
  let high = candles.length - 1;
  while (low < high) {
    const middle = (low + high + 1) >> 1;
    if (candles[middle].time <= time) low = middle;
    else high = middle - 1;
  }
  return low;
}

/** Today's date in UTC as YYYY-MM-DD, the form BTCTracker uses for tax-free dates. */
export function utcToday(now: Date = new Date()): string {
  return now.toISOString().slice(0, 10);
}
