-- Chart drawings (trend lines, Fibonacci, rectangles, ...) per user and symbol.
--
-- Data classification: Internal. `data` holds only the validated drawing (kind, points, style,
-- optional text); the backend re-encodes it from a strict struct, never storing client JSON as is.
-- Retention: rows are deleted with their user (foreign key cascade) or by the user.
CREATE TABLE drawings (
    id         uuid        PRIMARY KEY,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    symbol     text        NOT NULL,
    data       jsonb       NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT drawings_symbol_format CHECK (symbol ~ '^[A-Z0-9]{2,20}$'),
    CONSTRAINT drawings_data_size CHECK (pg_column_size(data) <= 65536)
);

-- The chart loads all drawings of one symbol for the signed-in user.
CREATE INDEX drawings_user_symbol_idx ON drawings (user_id, symbol, created_at);
