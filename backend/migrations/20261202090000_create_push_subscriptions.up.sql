-- Web Push subscriptions: one row per browser or installed app that receives fired alerts and
-- executed paper orders while Chartwerk is closed.
--
-- Data classification: endpoint, p256dh and auth are Confidential (together they allow sending
-- messages to the device; the endpoint URL carries the push service's token for it) and are
-- never returned by the API or logged. label is Internal.
-- Retention: rows are deleted with their user (foreign key cascade), when the user removes the
-- device or signs out on it, when the push service reports the subscription as gone, and after
-- 20 failed deliveries in a row.
CREATE TABLE push_subscriptions (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    endpoint        text        NOT NULL,
    p256dh          bytea       NOT NULL,
    auth            bytea       NOT NULL,
    label           text        NOT NULL,
    alerts          boolean     NOT NULL DEFAULT true,
    orders          boolean     NOT NULL DEFAULT true,
    failures        integer     NOT NULL DEFAULT 0,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    last_success_at timestamptz,
    -- The unique index also serves the per-user lookups.
    CONSTRAINT push_subscriptions_user_endpoint UNIQUE (user_id, endpoint),
    CONSTRAINT push_subscriptions_endpoint_length CHECK (char_length(endpoint) BETWEEN 1 AND 1024),
    CONSTRAINT push_subscriptions_key_length CHECK (octet_length(p256dh) = 65 AND octet_length(auth) = 16),
    CONSTRAINT push_subscriptions_label_length CHECK (char_length(label) BETWEEN 1 AND 60),
    CONSTRAINT push_subscriptions_failures CHECK (failures >= 0)
);

-- Registering a browser for one account releases it from any other account.
CREATE INDEX push_subscriptions_endpoint_idx ON push_subscriptions (endpoint);
