-- Admin user management (v6.0.0). Forward-only.
--
--   * users.must_change_password: an admin asked the user to replace their
--     password; while set (and the account has a password) a session may
--     only change the password, read /me and log out. Cleared by the
--     user's own password change.
--   * auth_tokens.purpose gains 'invite': a one-time link an admin mails so
--     the user sets a password. SQLite can't change a CHECK in place, so
--     the table is rebuilt (nothing references it).

-- +goose Up

ALTER TABLE users ADD COLUMN must_change_password INTEGER NOT NULL DEFAULT 0 CHECK (must_change_password IN (0, 1));

CREATE TABLE auth_tokens_new (
    id           INTEGER PRIMARY KEY,
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    purpose      TEXT    NOT NULL CHECK (purpose IN ('login_code', 'magic_link', 'verify_email', 'invite')),
    token_hash   BLOB    NOT NULL,
    email        TEXT    NOT NULL,
    browser_hash BLOB,
    attempts     INTEGER NOT NULL DEFAULT 0,
    created_at   INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL,
    used_at      INTEGER
) STRICT;
INSERT INTO auth_tokens_new (id, user_id, purpose, token_hash, email, browser_hash, attempts, created_at, expires_at, used_at)
SELECT id, user_id, purpose, token_hash, email, browser_hash, attempts, created_at, expires_at, used_at FROM auth_tokens;
DROP TABLE auth_tokens;
ALTER TABLE auth_tokens_new RENAME TO auth_tokens;
CREATE INDEX auth_tokens_user ON auth_tokens (user_id, purpose, created_at);
CREATE INDEX auth_tokens_hash ON auth_tokens (token_hash);
CREATE INDEX auth_tokens_expires ON auth_tokens (expires_at);

-- +goose Down

CREATE TABLE auth_tokens_old (
    id           INTEGER PRIMARY KEY,
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    purpose      TEXT    NOT NULL CHECK (purpose IN ('login_code', 'magic_link', 'verify_email')),
    token_hash   BLOB    NOT NULL,
    email        TEXT    NOT NULL,
    browser_hash BLOB,
    attempts     INTEGER NOT NULL DEFAULT 0,
    created_at   INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL,
    used_at      INTEGER
) STRICT;
INSERT INTO auth_tokens_old
SELECT id, user_id, purpose, token_hash, email, browser_hash, attempts, created_at, expires_at, used_at
FROM auth_tokens WHERE purpose <> 'invite';
DROP TABLE auth_tokens;
ALTER TABLE auth_tokens_old RENAME TO auth_tokens;
CREATE INDEX auth_tokens_user ON auth_tokens (user_id, purpose, created_at);
CREATE INDEX auth_tokens_hash ON auth_tokens (token_hash);
CREATE INDEX auth_tokens_expires ON auth_tokens (expires_at);
ALTER TABLE users DROP COLUMN must_change_password;
