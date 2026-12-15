-- Email sign-in groundwork (decided 2026-12-13, v5.0.0). Forward-only.
--
--   * users.email becomes unique case-insensitively when not empty. Where
--     accounts share an address, only the oldest one keeps it (the others
--     get ''). email_verified_at: when the address was proven (NULL = not
--     verified); email code and magic link sign in only through a verified
--     address. Existing addresses start unverified.
--   * auth_tokens: one-time email codes and magic links (login_code,
--     magic_link) and email verification codes (verify_email). Only the
--     SHA-256 of the code or token is stored; email is the address it was
--     sent to; browser_hash binds a magic link to the browser that asked
--     for it (NULL = needs a confirm step); attempts counts wrong codes.
--   * sessions.method: how the session signed in (password, email_code,
--     magic_link, passkey, google, sso).

-- +goose Up

UPDATE users SET email = ''
WHERE email <> ''
  AND EXISTS (SELECT 1 FROM users o WHERE lower(o.email) = lower(users.email) AND o.id < users.id);

ALTER TABLE users ADD COLUMN email_verified_at INTEGER;
CREATE UNIQUE INDEX users_email ON users (lower(email)) WHERE email <> '';

CREATE TABLE auth_tokens (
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

CREATE INDEX auth_tokens_user ON auth_tokens (user_id, purpose, created_at);
CREATE INDEX auth_tokens_hash ON auth_tokens (token_hash);
CREATE INDEX auth_tokens_expires ON auth_tokens (expires_at);

ALTER TABLE sessions ADD COLUMN method TEXT NOT NULL DEFAULT 'password';

-- +goose Down

ALTER TABLE sessions DROP COLUMN method;
DROP TABLE auth_tokens;
DROP INDEX users_email;
ALTER TABLE users DROP COLUMN email_verified_at;
