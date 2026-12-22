-- External identity bindings (e.g., Google OAuth subject -> local user).
-- No raw provider access tokens, refresh tokens, or ID tokens are stored.

CREATE TABLE IF NOT EXISTS external_identities (
    provider    TEXT NOT NULL CHECK (provider IN ('google')),
    subject     TEXT NOT NULL,
    user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    email       TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (provider, subject)
);

CREATE INDEX IF NOT EXISTS idx_external_identities_user ON external_identities (user_id);
