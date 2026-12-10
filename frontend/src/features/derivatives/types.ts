/**
 * Answers of the backend's derivatives routes (/api/v1/market/funding and /premium): data of the
 * perpetual that stands for a crypto pair. `perpetual` is empty when there is none.
 */

/** One settled funding rate: the share of the position value longs paid shorts. */
export type FundingPoint = { time: number; rate: number };

/** The rate the next settlement (at `time`) would apply if it happened now. */
export type FundingEstimate = { time: number; rate: number };

export type FundingResponse = {
  symbol: string;
  perpetual: string;
  points: FundingPoint[];
  estimate: FundingEstimate | null;
};

/** One bar of the premium index: how far the perpetual traded above the index, as a share of it. */
export type PremiumBar = { time: number; open: number; high: number; low: number; close: number };

/**
 * What the perpetuals of a base asset held on all venues on one bar: the open interest (one side,
 * in units of the base asset) in all and per venue, and the funding per eight hours weighted by
 * open interest (null while no venue reported one).
 */
export type VenuesBar = { time: number; openInterest: number; venues: Record<string, number>; funding: number | null };

/** Answer of /api/v1/market/derivatives; `assets` lists the recorded base assets. */
export type VenuesResponse = { recorded: boolean; asset: string; assets: string[]; bars: VenuesBar[] };

/** The basis of the quarterly contract at one moment: its share above the index price, and that scaled to a year. */
export type BasisPoint = { time: number; rate: number; annualized: number };

/** Answer of /api/v1/market/basis; `pair` is empty without a quarterly contract, `periodSeconds` the spacing of the readings. */
export type BasisResponse = { symbol: string; interval: string; pair: string; periodSeconds: number; points: BasisPoint[] };

/** The closes of one bar on Coinbase (US dollars) and on Binance (USDT). */
export type SpotPremiumPoint = { time: number; coinbase: number; binance: number };

/** Answer of /api/v1/market/coinbase-premium; `product` is empty when one of the markets does not exist. */
export type SpotPremiumResponse = { symbol: string; interval: string; product: string; binance: string; points: SpotPremiumPoint[] };

export type PremiumResponse = {
  symbol: string;
  interval: string;
  perpetual: string;
  bars: PremiumBar[];
};
