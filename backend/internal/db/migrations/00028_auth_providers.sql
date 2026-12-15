-- SSO providers added in the GUI (decided 2026-12-13, v5.0.0, Memos-style):
-- OAuth 2.0 providers an admin manages in Admin → Authentication. Forward-only.
--
--   * name is unique case-insensitively; template is github|gitlab|google|
--     oidc|custom (validated in Go, so a new template needs no migration).
--   * client_secret is sealed with BEDOCU_SECRET_KEY (internal/secretbox,
--     "v1:" + base64(nonce ‖ AES-GCM ciphertext)); '' = none.
--   * scopes are space-separated; field_* are top-level keys of the userinfo
--     JSON (field_email_verified '' = use trust_email).
--   * Identities of a provider live in user_identities with provider
--     'sso:<id>'; deleting a provider deletes them in the same transaction.

-- +goose Up

CREATE TABLE auth_providers (
    id                   INTEGER PRIMARY KEY,
    name                 TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    template             TEXT    NOT NULL,
    client_id            TEXT    NOT NULL,
    client_secret        TEXT    NOT NULL DEFAULT '',
    auth_url             TEXT    NOT NULL,
    token_url            TEXT    NOT NULL,
    userinfo_url         TEXT    NOT NULL,
    scopes               TEXT    NOT NULL DEFAULT '',
    field_subject        TEXT    NOT NULL,
    field_username       TEXT    NOT NULL DEFAULT '',
    field_email          TEXT    NOT NULL DEFAULT '',
    field_display_name   TEXT    NOT NULL DEFAULT '',
    field_email_verified TEXT    NOT NULL DEFAULT '',
    trust_email          INTEGER NOT NULL DEFAULT 0 CHECK (trust_email IN (0, 1)),
    enabled              INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    position             INTEGER NOT NULL DEFAULT 0,
    created_by           INTEGER REFERENCES users (id) ON DELETE SET NULL, -- NULL = deleted user
    created_at           INTEGER NOT NULL,
    updated_at           INTEGER NOT NULL
) STRICT;

-- +goose Down

DROP TABLE auth_providers;
