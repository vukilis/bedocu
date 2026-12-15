-- SSO providers added in the GUI (decided 2026-12-13, v5.0.0); same as the
-- SQLite migration 00028_auth_providers.sql, see there. URLs and the sealed
-- secret are TEXT (the row size limit), field names VARCHAR.

-- +goose Up

CREATE TABLE auth_providers (
    id                   BIGINT       NOT NULL AUTO_INCREMENT PRIMARY KEY,
    name                 VARCHAR(64)  NOT NULL /*M! COLLATE utf8mb4_uca1400_as_ci */,
    template             VARCHAR(16)  NOT NULL,
    client_id            VARCHAR(512) NOT NULL,
    client_secret        TEXT         NOT NULL,
    auth_url             TEXT         NOT NULL,
    token_url            TEXT         NOT NULL,
    userinfo_url         TEXT         NOT NULL,
    scopes               VARCHAR(512) NOT NULL DEFAULT '',
    field_subject        VARCHAR(128) NOT NULL,
    field_username       VARCHAR(128) NOT NULL DEFAULT '',
    field_email          VARCHAR(128) NOT NULL DEFAULT '',
    field_display_name   VARCHAR(128) NOT NULL DEFAULT '',
    field_email_verified VARCHAR(128) NOT NULL DEFAULT '',
    trust_email          BOOLEAN      NOT NULL DEFAULT 0,
    enabled              BOOLEAN      NOT NULL DEFAULT 1,
    position             BIGINT       NOT NULL DEFAULT 0,
    created_by           BIGINT       NULL, -- NULL = deleted user
    created_at           BIGINT       NOT NULL,
    updated_at           BIGINT       NOT NULL,
    UNIQUE KEY auth_providers_name (name),
    CONSTRAINT auth_providers_created_by_fk FOREIGN KEY (created_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

-- +goose Down

DROP TABLE auth_providers;
