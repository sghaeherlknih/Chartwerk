-- An alert can watch a figure of the derivatives of its pair's base asset instead of its price:
-- the funding of all recorded venues (percent per eight hours, weighted by open interest) or how
-- much their open interest changed in the last hour, four hours or day (percent). `price` then holds
-- the level in that unit, which may be zero or negative. A log entry names what its alert watched.
--
-- Existing alerts and log entries watch the price. Data classification is unchanged: Internal.
ALTER TABLE alerts ADD COLUMN metric text NOT NULL DEFAULT 'price';
ALTER TABLE alerts ADD CONSTRAINT alerts_metric
    CHECK (metric IN ('price', 'funding', 'openInterestChange1h', 'openInterestChange4h', 'openInterestChange24h'));

ALTER TABLE alerts DROP CONSTRAINT alerts_price_range;
ALTER TABLE alerts ADD CONSTRAINT alerts_price_range
    CHECK ((metric = 'price' AND price > 0 AND price < 1e12) OR (metric <> 'price' AND price > -1000 AND price < 1000));

ALTER TABLE alert_events ADD COLUMN metric text NOT NULL DEFAULT 'price';
