-- Second sign-in step: passkeys (WebAuthn) and one-time recovery codes.
--
-- A correct password only opens a short "password step" session; the passkey (or a recovery code)
-- completes the sign-in. Existing sessions have no verified_at and therefore have to pass the new
-- step before they reach the app again.

-- verified_at: when the session passed the second step; NULL while only the password is proven.
-- device:      coarse browser/system label ("chrome/windows") for the session list. It is derived
--              from the User-Agent; the header itself is not stored.
-- ceremony:    the pending passkey ceremony (challenge and expiry) of this session, used once.
ALTER TABLE sessions
    ADD COLUMN verified_at   timestamptz,
    ADD COLUMN device        text NOT NULL DEFAULT 'other/other',
    ADD COLUMN ceremony      jsonb,
    ADD COLUMN ceremony_kind text,
    ADD CONSTRAINT sessions_device_length CHECK (char_length(device) <= 32),
    ADD CONSTRAINT sessions_ceremony_kind_valid
        CHECK (ceremony_kind IS NULL OR ceremony_kind IN ('enroll', 'verify', 'add'));

-- A passkey is a key pair. The private key never leaves the user's device; this table holds only
-- the public key and bookkeeping, so a copy of it cannot be used to sign in.
--
-- credential is the credential record as the WebAuthn library (go-webauthn, pinned) serializes it:
-- public key, signature counter, flags, transports. credential_id repeats its identifier in a
-- column of its own so that it can be unique and indexed.
--
-- Data classification: Confidential.
CREATE TABLE passkeys (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    credential_id bytea       NOT NULL,
    credential    jsonb       NOT NULL,
    name          text        NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    last_used_at  timestamptz,
    CONSTRAINT passkeys_name_length CHECK (char_length(name) <= 64)
);

-- One device key belongs to exactly one account.
CREATE UNIQUE INDEX passkeys_credential_id_key ON passkeys (credential_id);
-- Every second step loads the passkeys of one user.
CREATE INDEX passkeys_user_id_idx ON passkeys (user_id);

-- One-time recovery codes: the way back in when the passkey device is lost.
--
-- Each code is random (80 bits) and shown to the user exactly once. Only its SHA-256 is stored, so
-- the table reveals no usable code. A used code stays as a row with used_at set: it can never be
-- used again, and the use remains on record.
--
-- Data classification: Confidential.
CREATE TABLE recovery_codes (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    code_hash  text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    used_at    timestamptz
);

-- Looked up by user and hash when a code is entered.
CREATE UNIQUE INDEX recovery_codes_user_code_key ON recovery_codes (user_id, code_hash);
