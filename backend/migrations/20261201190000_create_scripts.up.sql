-- ChartScript sources per user (custom indicators and strategies). The backend only stores the
-- text; scripts run in the browser of their owner.
--
-- Data classification: Internal. Retention: rows are deleted with their user (foreign key
-- cascade) or by the user.
CREATE TABLE scripts (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       text        NOT NULL,
    source     text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT scripts_name_length CHECK (char_length(name) BETWEEN 1 AND 60),
    CONSTRAINT scripts_source_length CHECK (char_length(source) <= 20000)
);

CREATE INDEX scripts_user_idx ON scripts (user_id, created_at);
