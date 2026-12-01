-- Signed-in browser sessions.
--
-- The cookie carries a random token; only its SHA-256 hash is stored, so a database leak does not
-- expose usable session tokens. A session ends at whichever expiry comes first: idle (extended
-- while the session is used) or absolute (fixed at sign-in).
--
-- Data classification: token_hash Confidential, everything else Internal.
-- Retention: expired rows are deleted by the backend's session cleanup job.
CREATE TABLE sessions (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id             uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash          bytea       NOT NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    last_seen_at        timestamptz NOT NULL DEFAULT now(),
    idle_expires_at     timestamptz NOT NULL,
    absolute_expires_at timestamptz NOT NULL
);

-- Every authenticated request looks its session up by token hash.
CREATE UNIQUE INDEX sessions_token_hash_key ON sessions (token_hash);
-- Revoking all sessions of a user (password change, account disabled).
CREATE INDEX sessions_user_id_idx ON sessions (user_id);
-- The cleanup job deletes by expiry.
CREATE INDEX sessions_idle_expires_at_idx ON sessions (idle_expires_at);
