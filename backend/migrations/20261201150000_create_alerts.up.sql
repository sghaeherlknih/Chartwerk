-- Price alerts per user, and the log of alerts that fired.
--
-- Data classification: Internal (symbols, price levels, an optional note of at most 200 characters).
-- Retention: rows are deleted with their user (foreign key cascade) or by the user; the log keeps
-- only the newest entries per user (the backend prunes it whenever an alert fires).
CREATE TABLE alerts (
    id                uuid             PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id           uuid             NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    symbol            text             NOT NULL,
    condition         text             NOT NULL,
    price             double precision NOT NULL,
    frequency         text             NOT NULL,
    message           text             NOT NULL DEFAULT '',
    status            text             NOT NULL DEFAULT 'active',
    trigger_count     integer          NOT NULL DEFAULT 0,
    last_triggered_at timestamptz,
    created_at        timestamptz      NOT NULL DEFAULT now(),
    updated_at        timestamptz      NOT NULL DEFAULT now(),
    CONSTRAINT alerts_symbol_format CHECK (symbol ~ '^[A-Z0-9]{2,20}$'),
    CONSTRAINT alerts_condition CHECK (condition IN ('crossing', 'crossingUp', 'crossingDown', 'above', 'below')),
    CONSTRAINT alerts_frequency CHECK (frequency IN ('once', 'everyTime')),
    CONSTRAINT alerts_status CHECK (status IN ('active', 'paused', 'triggered')),
    CONSTRAINT alerts_price_range CHECK (price > 0 AND price < 1e12),
    CONSTRAINT alerts_message_length CHECK (char_length(message) <= 200)
);

CREATE INDEX alerts_user_idx ON alerts (user_id, created_at);
-- The checking engine loads all active alerts.
CREATE INDEX alerts_active_idx ON alerts (symbol) WHERE status = 'active';

CREATE TABLE alert_events (
    id           uuid             PRIMARY KEY DEFAULT gen_random_uuid(),
    alert_id     uuid             REFERENCES alerts (id) ON DELETE SET NULL,
    user_id      uuid             NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    symbol       text             NOT NULL,
    condition    text             NOT NULL,
    level        double precision NOT NULL,
    price        double precision NOT NULL,
    message      text             NOT NULL DEFAULT '',
    seen         boolean          NOT NULL DEFAULT false,
    triggered_at timestamptz      NOT NULL DEFAULT now()
);

CREATE INDEX alert_events_user_idx ON alert_events (user_id, triggered_at DESC);
