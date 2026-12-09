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

export type PremiumResponse = {
  symbol: string;
  interval: string;
  perpetual: string;
  bars: PremiumBar[];
};
