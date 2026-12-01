-- Settings documents per user, e.g. the chart settings (symbol, timeframe, style, indicators),
-- so every device of the user starts with the same chart.
--
-- Data classification: Internal (no personal data; the frontend validates the document again on
-- every read). Retention: rows are deleted with their user (foreign key cascade).
CREATE TABLE user_settings (
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       text        NOT NULL,
    data       jsonb       NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, name),
    CONSTRAINT user_settings_name CHECK (name IN ('chart')),
    CONSTRAINT user_settings_data_object CHECK (jsonb_typeof(data) = 'object'),
    CONSTRAINT user_settings_data_size CHECK (pg_column_size(data) <= 65536)
);
