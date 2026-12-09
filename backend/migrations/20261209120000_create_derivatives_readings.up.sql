-- Open interest and funding of the perpetual futures of the configured base assets
-- (DERIVATIVES_ASSETS) on several venues, for the derivatives indicators that sum all venues. The
-- backend reads every venue's current figures every five minutes and, at the start, the history of
-- the venues that keep one (about a month).
--
-- open_interest is held on one side, in units of the base asset (BTC); funding is the rate per
-- eight hours, NULL for readings taken from a venue's history.
--
-- Data classification: Public (market data, no user reference).
-- Retention: the backend keeps five-minute rows for 30 days, then only those on a full hour, and
-- deletes rows older than 400 days; it does so every hour.
CREATE TABLE derivatives_readings (
    asset         text             NOT NULL,
    venue         text             NOT NULL,
    contract      text             NOT NULL,
    taken_at      timestamptz      NOT NULL,
    open_interest double precision NOT NULL,
    funding       double precision,
    PRIMARY KEY (asset, venue, contract, taken_at),
    CONSTRAINT derivatives_readings_asset_format CHECK (asset ~ '^[A-Z0-9]{2,20}$'),
    CONSTRAINT derivatives_readings_venue CHECK (venue IN ('binance', 'bybit', 'okx', 'hyperliquid', 'deribit')),
    CONSTRAINT derivatives_readings_contract_format CHECK (contract ~ '^[A-Z0-9-]{2,30}$'),
    CONSTRAINT derivatives_readings_amounts CHECK (open_interest >= 0 AND (funding IS NULL OR abs(funding) <= 1))
);

-- The bars of one asset read a time range across all its contracts.
CREATE INDEX derivatives_readings_asset_time ON derivatives_readings (asset, taken_at);
