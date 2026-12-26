-- OAuth applications (v9.0.0, decided 2026-12-25): bedocu as an OAuth 2.0
-- provider. Forward-only. Client secrets, codes and tokens are stored only
-- as SHA-256 hashes.
--
--   * oauth_apps: registered by admins. redirect_uris holds one URI per
--     line; logo is a file name in data/oauth-logos. disabled_at pauses the
--     app: its tokens are refused until it is enabled again.
--   * oauth_grants: what a user allowed an app (scopes as in api_keys), one
--     row per app and user. Revoking deletes the row, and with it every
--     code and token of the pair.
--   * oauth_codes: used_at keeps a used code until the sweep, so a second
--     use is noticed.
--   * oauth_tokens: code_hash is the authorization code the token goes back
--     to (also after refreshes). used_at is set when a refresh token is
--     exchanged for a new one.

-- +goose Up

CREATE TABLE oauth_apps (
    id                 INTEGER PRIMARY KEY,
    name               TEXT    NOT NULL,
    client_id          TEXT    NOT NULL UNIQUE,
    client_secret_hash BLOB    NOT NULL,
    redirect_uris      TEXT    NOT NULL,
    logo               TEXT,
    created_by         INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at         INTEGER NOT NULL,
    updated_at         INTEGER NOT NULL,
    disabled_at        INTEGER
) STRICT;

CREATE TABLE oauth_grants (
    id           INTEGER PRIMARY KEY,
    app_id       INTEGER NOT NULL REFERENCES oauth_apps (id) ON DELETE CASCADE,
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    scopes       TEXT    NOT NULL,
    created_at   INTEGER NOT NULL,
    last_used_at INTEGER,
    UNIQUE (app_id, user_id)
) STRICT;

CREATE INDEX oauth_grants_user ON oauth_grants (user_id, created_at);

CREATE TABLE oauth_codes (
    code_hash      BLOB    PRIMARY KEY,
    grant_id       INTEGER NOT NULL REFERENCES oauth_grants (id) ON DELETE CASCADE,
    scopes         TEXT    NOT NULL,
    redirect_uri   TEXT    NOT NULL,
    code_challenge TEXT    NOT NULL,
    created_at     INTEGER NOT NULL,
    expires_at     INTEGER NOT NULL,
    used_at        INTEGER
) STRICT;

CREATE INDEX oauth_codes_grant ON oauth_codes (grant_id);
CREATE INDEX oauth_codes_expires ON oauth_codes (expires_at);

CREATE TABLE oauth_tokens (
    id         INTEGER PRIMARY KEY,
    grant_id   INTEGER NOT NULL REFERENCES oauth_grants (id) ON DELETE CASCADE,
    kind       TEXT    NOT NULL CHECK (kind IN ('access', 'refresh')),
    token_hash BLOB    NOT NULL UNIQUE,
    code_hash  BLOB    NOT NULL,
    scopes     TEXT    NOT NULL,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    used_at    INTEGER
) STRICT;

CREATE INDEX oauth_tokens_grant ON oauth_tokens (grant_id);
CREATE INDEX oauth_tokens_expires ON oauth_tokens (expires_at);

-- +goose Down

DROP TABLE oauth_tokens;
DROP TABLE oauth_codes;
DROP TABLE oauth_grants;
DROP TABLE oauth_apps;
