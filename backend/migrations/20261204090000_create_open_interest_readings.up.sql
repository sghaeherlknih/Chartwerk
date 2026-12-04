-- Recorded open interest of the configured perpetual contracts (FUTURES_SYMBOLS), one row per
-- contract and hour, for the liquidation heatmap. The provider keeps only a month of this history;
-- with the recording the heatmap looks back up to a year.
--
-- open_interest is given in units of the contract's base asset (BTC for BTCUSDT), value in its
-- quote currency.
--
-- Data classification: Public (market data, no user reference).
-- Retention: the backend deletes rows older than 400 days every hour.
CREATE TABLE open_interest_readings (
    symbol        text             NOT NULL,
    taken_at      timestamptz      NOT NULL,
    open_interest double precision NOT NULL,
    value         double precision NOT NULL,
    -- The primary key also serves the reads of one contract's newest readings.
    PRIMARY KEY (symbol, taken_at),
    CONSTRAINT open_interest_readings_symbol_format CHECK (symbol ~ '^[A-Z0-9]{2,20}$'),
    CONSTRAINT open_interest_readings_amounts CHECK (open_interest >= 0 AND value >= 0)
);
