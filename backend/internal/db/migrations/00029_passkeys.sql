-- Passkeys (WebAuthn, decided 2026-12-14, v5.0.0). Forward-only.
--
--   * One row per discoverable credential; credential_id is the raw
--     credential id (unique), public_key the COSE key, aaguid the
--     authenticator model (16 bytes, zeros when not reported).
--   * transports is a comma list (usb, nfc, ble, internal, hybrid, ...).
--   * backup_eligible / backup_state are the BE / BS flags; backup_state is
--     refreshed on every sign-in ("synced passkey" in Settings).
--   * last_used_at NULL = never used to sign in.

-- +goose Up

CREATE TABLE passkeys (
    id               INTEGER PRIMARY KEY,
    user_id          INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name             TEXT    NOT NULL,
    credential_id    BLOB    NOT NULL UNIQUE,
    public_key       BLOB    NOT NULL,
    attestation_type TEXT    NOT NULL DEFAULT '',
    aaguid           BLOB    NOT NULL,
    sign_count       INTEGER NOT NULL DEFAULT 0,
    transports       TEXT    NOT NULL DEFAULT '',
    backup_eligible  INTEGER NOT NULL DEFAULT 0 CHECK (backup_eligible IN (0, 1)),
    backup_state     INTEGER NOT NULL DEFAULT 0 CHECK (backup_state IN (0, 1)),
    created_at       INTEGER NOT NULL,
    last_used_at     INTEGER
) STRICT;

CREATE INDEX passkeys_user ON passkeys (user_id);

-- +goose Down

DROP TABLE passkeys;
