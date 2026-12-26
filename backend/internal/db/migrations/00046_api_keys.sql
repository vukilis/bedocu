-- API keys (v9.0.0, decided 2026-12-25). Forward-only.
--
--   * prefix: the public part of bdk_<prefix>_<secret>, shown in lists and
--     used for the lookup; key_hash is the SHA-256 of the whole key.
--   * scopes: space-separated "<resource>:read|write" (write includes read).
--   * expires_at NULL = never. revoked_at keeps the row, so a revoked key
--     that is still in use can be attributed to its owner in the log.

-- +goose Up

CREATE TABLE api_keys (
    id           INTEGER PRIMARY KEY,
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         TEXT    NOT NULL,
    prefix       TEXT    NOT NULL UNIQUE,
    key_hash     BLOB    NOT NULL,
    scopes       TEXT    NOT NULL,
    expires_at   INTEGER,
    created_at   INTEGER NOT NULL,
    last_used_at INTEGER,
    last_used_ip TEXT    NOT NULL DEFAULT '',
    revoked_at   INTEGER
) STRICT;

CREATE INDEX api_keys_user ON api_keys (user_id, created_at);

-- +goose Down

DROP TABLE api_keys;
