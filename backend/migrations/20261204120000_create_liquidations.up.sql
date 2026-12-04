-- Forced liquidations of the configured perpetual contracts (FUTURES_SYMBOLS), as the provider's
-- liquidation stream reports them, for the liquidation markers of the chart. The stream sends at
-- most the largest liquidation of each second per contract and keeps no history, so the table
-- holds a sample from the installation on.
--
-- side is the side of the forced order: 'sell' closes a long position, 'buy' a short one. price is
-- the average price of the order in the contract's quote currency, quantity the filled amount in
-- contracts.
--
-- Data classification: Public (market data, no user reference).
-- Retention: the backend deletes rows older than 400 days every hour.
CREATE TABLE liquidations (
    symbol    text             NOT NULL,
    traded_at timestamptz      NOT NULL,
    side      text             NOT NULL,
    price     double precision NOT NULL,
    quantity  double precision NOT NULL,
    -- The primary key also serves the time range reads of one contract.
    PRIMARY KEY (symbol, traded_at, side),
    CONSTRAINT liquidations_symbol_format CHECK (symbol ~ '^[A-Z0-9]{2,20}$'),
    CONSTRAINT liquidations_side CHECK (side IN ('buy', 'sell')),
    CONSTRAINT liquidations_amounts CHECK (price > 0 AND quantity > 0)
);

-- Rows arrive in time order, so a small block range index serves the hourly deletion.
CREATE INDEX liquidations_traded_at ON liquidations USING brin (traded_at);
