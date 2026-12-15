-- Passkeys (WebAuthn, decided 2026-12-14, v5.0.0); same as the SQLite
-- migration 00029_passkeys.sql, see there. credential_id is VARBINARY(1023)
-- (the WebAuthn maximum), within the 3072-byte key limit.

-- +goose Up

CREATE TABLE passkeys (
    id               BIGINT          NOT NULL AUTO_INCREMENT PRIMARY KEY,
    user_id          BIGINT          NOT NULL,
    name             VARCHAR(64)     NOT NULL,
    credential_id    VARBINARY(1023) NOT NULL,
    public_key       BLOB            NOT NULL,
    attestation_type VARCHAR(32)     NOT NULL DEFAULT '',
    aaguid           VARBINARY(16)   NOT NULL,
    sign_count       BIGINT          NOT NULL DEFAULT 0,
    transports       VARCHAR(255)    NOT NULL DEFAULT '',
    backup_eligible  BOOLEAN         NOT NULL DEFAULT 0,
    backup_state     BOOLEAN         NOT NULL DEFAULT 0,
    created_at       BIGINT          NOT NULL,
    last_used_at     BIGINT          NULL,
    UNIQUE KEY passkeys_credential (credential_id),
    KEY passkeys_user (user_id),
    CONSTRAINT passkeys_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

-- +goose Down

DROP TABLE passkeys;
