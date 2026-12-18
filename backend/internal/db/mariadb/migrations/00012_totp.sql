-- TOTP second factor (v5.1.0, decided 2026-12-17); same as the SQLite
-- migration 00032_totp.sql, see there.

-- +goose Up

CREATE TABLE user_totp (
    user_id    BIGINT       NOT NULL PRIMARY KEY,
    secret     VARCHAR(255) NOT NULL,
    created_at BIGINT       NOT NULL,
    enabled_at BIGINT       NULL,
    last_step  BIGINT       NOT NULL DEFAULT 0,
    CONSTRAINT user_totp_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE totp_recovery_codes (
    id         BIGINT        NOT NULL AUTO_INCREMENT PRIMARY KEY,
    user_id    BIGINT        NOT NULL,
    code_hash  VARBINARY(32) NOT NULL,
    created_at BIGINT        NOT NULL,
    used_at    BIGINT        NULL,
    KEY totp_recovery_codes_user (user_id),
    CONSTRAINT totp_recovery_codes_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

-- +goose Down

DROP TABLE totp_recovery_codes;
DROP TABLE user_totp;
