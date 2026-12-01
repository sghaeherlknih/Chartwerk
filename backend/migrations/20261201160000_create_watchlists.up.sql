-- Watchlists: named, ordered lists of symbols per user.
--
-- Data classification: Internal. Retention: rows are deleted with their user (foreign key
-- cascade) or by the user.
CREATE TABLE watchlists (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       text        NOT NULL,
    symbols    text[]      NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT watchlists_name_length CHECK (char_length(name) BETWEEN 1 AND 40),
    CONSTRAINT watchlists_symbol_count CHECK (cardinality(symbols) <= 200),
    CONSTRAINT watchlists_symbol_format CHECK (array_to_string(symbols, ',') ~ '^([A-Z0-9]{2,20}(,|$))*$')
);

CREATE INDEX watchlists_user_idx ON watchlists (user_id, created_at);
