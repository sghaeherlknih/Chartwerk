-- Recorded order books of the configured crypto pairs (ORDERBOOK_SYMBOLS), one row per pair and
-- minute, for the order book heatmap. The provider keeps no history of its books.
--
-- Bucket k of a row holds the value (price times quantity, in the quote currency) of the orders
-- priced from k * step up to (k + 1) * step: bids[i] is bucket bids_from + i, asks[i] bucket
-- asks_from + i (arrays start at index 1 in SQL).
--
-- Data classification: Public (market data, no user reference).
-- Retention: the backend deletes rows older than 7 days every hour.
CREATE TABLE orderbook_snapshots (
    symbol    text             NOT NULL,
    taken_at  timestamptz      NOT NULL,
    step      double precision NOT NULL,
    bids_from bigint           NOT NULL,
    bids      real[]           NOT NULL,
    asks_from bigint           NOT NULL,
    asks      real[]           NOT NULL,
    -- The primary key also serves the time range reads of one pair.
    PRIMARY KEY (symbol, taken_at),
    CONSTRAINT orderbook_snapshots_symbol_format CHECK (symbol ~ '^[A-Z0-9]{2,20}$'),
    CONSTRAINT orderbook_snapshots_step CHECK (step > 0),
    CONSTRAINT orderbook_snapshots_size CHECK (cardinality(bids) <= 1000 AND cardinality(asks) <= 1000)
);
