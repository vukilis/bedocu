-- Linked sign-in identities and email sign-up codes (decided 2026-12-13,
-- v5.0.0). Forward-only.
--
--   * user_identities: an external account (provider google or sso:<id>)
--     linked to a user; (provider, subject) is unique. email is the
--     address the provider reported at the last sign-in (shown in Settings).
--   * email_signups: one-time sign-up codes mailed to an address no account
--     uses. Only the SHA-256 of the code is stored; email is stored
--     lowercased (lookups are case-insensitive); attempts counts wrong codes.

-- +goose Up

CREATE TABLE user_identities (
    id           INTEGER PRIMARY KEY,
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    provider     TEXT    NOT NULL,
    subject      TEXT    NOT NULL,
    email        TEXT    NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL,
    last_used_at INTEGER NOT NULL,
    UNIQUE (provider, subject)
) STRICT;

CREATE INDEX user_identities_user ON user_identities (user_id);

CREATE TABLE email_signups (
    id         INTEGER PRIMARY KEY,
    email      TEXT    NOT NULL,
    token_hash BLOB    NOT NULL,
    attempts   INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    used_at    INTEGER
) STRICT;

CREATE INDEX email_signups_email ON email_signups (email, created_at);
CREATE INDEX email_signups_expires ON email_signups (expires_at);

-- +goose Down

DROP TABLE email_signups;
DROP TABLE user_identities;
