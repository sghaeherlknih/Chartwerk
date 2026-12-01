-- Paper trading: a play-money account per user, its orders, positions and fills.
--
-- Data classification: Internal (play money only, no real assets or payment data).
-- Retention: rows are deleted with their user (foreign key cascade) or when the user resets the
-- account; the fill history keeps the newest entries per user (pruned by the backend).
CREATE TABLE paper_accounts (
    user_id          uuid             PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    starting_balance double precision NOT NULL,
    cash             double precision NOT NULL,
    created_at       timestamptz      NOT NULL DEFAULT now(),
    reset_at         timestamptz      NOT NULL DEFAULT now(),
    CONSTRAINT paper_accounts_starting_balance CHECK (starting_balance > 0)
);

CREATE TABLE paper_orders (
    id           uuid             PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid             NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    symbol       text             NOT NULL,
    side         text             NOT NULL,
    type         text             NOT NULL,
    quantity     double precision NOT NULL,
    limit_price  double precision,
    stop_price   double precision,
    take_profit  double precision,
    stop_loss    double precision,
    status       text             NOT NULL DEFAULT 'open',
    fill_price   double precision,
    reason       text             NOT NULL DEFAULT '',
    created_at   timestamptz      NOT NULL DEFAULT now(),
    closed_at    timestamptz,
    CONSTRAINT paper_orders_symbol_format CHECK (symbol ~ '^[A-Z0-9]{2,20}$'),
    CONSTRAINT paper_orders_side CHECK (side IN ('buy', 'sell')),
    CONSTRAINT paper_orders_type CHECK (type IN ('market', 'limit', 'stop')),
    CONSTRAINT paper_orders_status CHECK (status IN ('open', 'filled', 'cancelled', 'rejected')),
    CONSTRAINT paper_orders_quantity CHECK (quantity > 0)
);

CREATE INDEX paper_orders_user_idx ON paper_orders (user_id, created_at DESC);
-- The execution engine loads all open orders.
CREATE INDEX paper_orders_open_idx ON paper_orders (symbol) WHERE status = 'open';

CREATE TABLE paper_positions (
    user_id      uuid             NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    symbol       text             NOT NULL,
    quantity     double precision NOT NULL,
    avg_price    double precision NOT NULL,
    take_profit  double precision,
    stop_loss    double precision,
    opened_at    timestamptz      NOT NULL DEFAULT now(),
    updated_at   timestamptz      NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, symbol),
    CONSTRAINT paper_positions_quantity CHECK (quantity <> 0)
);

CREATE TABLE paper_fills (
    id           uuid             PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid             NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    order_id     uuid             REFERENCES paper_orders (id) ON DELETE SET NULL,
    symbol       text             NOT NULL,
    side         text             NOT NULL,
    quantity     double precision NOT NULL,
    price        double precision NOT NULL,
    fee          double precision NOT NULL,
    realized_pnl double precision NOT NULL,
    reason       text             NOT NULL,
    created_at   timestamptz      NOT NULL DEFAULT now()
);

CREATE INDEX paper_fills_user_idx ON paper_fills (user_id, created_at DESC);
