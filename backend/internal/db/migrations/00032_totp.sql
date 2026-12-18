-- TOTP second factor (v5.1.0, decided 2026-12-17). Forward-only.
--
--   * user_totp: one row per user. secret is sealed with BEDOCU_SECRET_KEY
--     (secretbox "v1:..."); enabled_at NULL = setup started but not
--     confirmed with a code; last_step is the last accepted time step, so
--     a code can't be used twice.
--   * totp_recovery_codes: SHA-256 of the normalized code (lowercase, no
--     spaces or dashes); used_at NULL = still usable.

-- +goose Up

CREATE TABLE user_totp (
    user_id    INTEGER PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    secret     TEXT    NOT NULL,
    created_at INTEGER NOT NULL,
    enabled_at INTEGER,
    last_step  INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE TABLE totp_recovery_codes (
    id         INTEGER PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    code_hash  BLOB    NOT NULL,
    created_at INTEGER NOT NULL,
    used_at    INTEGER
) STRICT;

CREATE INDEX totp_recovery_codes_user ON totp_recovery_codes (user_id);

-- +goose Down

DROP TABLE totp_recovery_codes;
DROP TABLE user_totp;
