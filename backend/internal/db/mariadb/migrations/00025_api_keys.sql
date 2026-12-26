-- API keys (v9.0.0, decided 2026-12-25); same as the SQLite migration
-- 00046_api_keys.sql, see there.

-- +goose Up

CREATE TABLE api_keys (
    id           BIGINT        NOT NULL AUTO_INCREMENT PRIMARY KEY,
    user_id      BIGINT        NOT NULL,
    name         VARCHAR(64)   NOT NULL,
    prefix       VARCHAR(16)   NOT NULL,
    key_hash     VARBINARY(32) NOT NULL,
    scopes       VARCHAR(1024) NOT NULL,
    expires_at   BIGINT        NULL,
    created_at   BIGINT        NOT NULL,
    last_used_at BIGINT        NULL,
    last_used_ip VARCHAR(64)   NOT NULL DEFAULT '',
    revoked_at   BIGINT        NULL,
    UNIQUE KEY api_keys_prefix (prefix),
    KEY api_keys_user (user_id, created_at),
    CONSTRAINT api_keys_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

-- +goose Down

DROP TABLE api_keys;
