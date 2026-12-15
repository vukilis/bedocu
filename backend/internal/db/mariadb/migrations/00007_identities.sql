-- Linked sign-in identities and email sign-up codes (decided 2026-12-13,
-- v5.0.0); same as the SQLite migration 00027_identities.sql, see there.

-- +goose Up

CREATE TABLE user_identities (
    id           BIGINT       NOT NULL AUTO_INCREMENT PRIMARY KEY,
    user_id      BIGINT       NOT NULL,
    provider     VARCHAR(16)  NOT NULL,
    subject      VARCHAR(255) NOT NULL,
    email        VARCHAR(320) NOT NULL DEFAULT '',
    created_at   BIGINT       NOT NULL,
    last_used_at BIGINT       NOT NULL,
    UNIQUE KEY user_identities_subject (provider, subject),
    KEY user_identities_user (user_id),
    CONSTRAINT user_identities_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE email_signups (
    id         BIGINT        NOT NULL AUTO_INCREMENT PRIMARY KEY,
    email      VARCHAR(320)  NOT NULL,
    token_hash VARBINARY(32) NOT NULL,
    attempts   BIGINT        NOT NULL DEFAULT 0,
    created_at BIGINT        NOT NULL,
    expires_at BIGINT        NOT NULL,
    used_at    BIGINT        NULL,
    KEY email_signups_email (email, created_at),
    KEY email_signups_expires (expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

-- +goose Down

DROP TABLE email_signups;
DROP TABLE user_identities;
