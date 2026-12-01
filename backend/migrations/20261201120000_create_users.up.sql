-- Accounts that may sign in to the application.
--
-- Data classification:
--   username       PII           the only personal field; no e-mail address is collected
--   password_hash  Confidential  argon2id hash, never returned by the API and never logged
--   everything else Internal
CREATE TABLE users (
    id                   uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    username             text        NOT NULL,
    password_hash        text        NOT NULL,
    role                 text        NOT NULL DEFAULT 'user',
    must_change_password boolean     NOT NULL DEFAULT false,
    disabled_at          timestamptz,
    last_login_at        timestamptz,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_username_format CHECK (username ~ '^[a-z0-9_-]{3,32}$'),
    CONSTRAINT users_role_valid CHECK (role IN ('admin', 'user'))
);

-- Login looks a user up by name; the unique index also enforces one account per name.
CREATE UNIQUE INDEX users_username_key ON users (username);
