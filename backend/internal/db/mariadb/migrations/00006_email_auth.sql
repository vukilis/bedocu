-- Email sign-in groundwork (decided 2026-12-13, v5.0.0); same as the SQLite
-- migration 00026_email_auth.sql, see there. The case-insensitive unique
-- email is the invisible generated column email_key (never insert into it).

-- +goose Up

/*M! UPDATE users u
JOIN (SELECT LOWER(email) AS e, MIN(id) AS keep_id FROM users WHERE email <> '' GROUP BY LOWER(email)) k
  ON LOWER(u.email) = k.e
SET u.email = ''
WHERE u.id <> k.keep_id */;

ALTER TABLE users ADD COLUMN email_verified_at BIGINT NULL;

/*M! ALTER TABLE users
    ADD COLUMN email_key VARCHAR(320) AS (NULLIF(LOWER(email), '')) VIRTUAL INVISIBLE,
    ADD UNIQUE KEY users_email (email_key) */;

CREATE TABLE auth_tokens (
    id           BIGINT        NOT NULL AUTO_INCREMENT PRIMARY KEY,
    user_id      BIGINT        NOT NULL,
    purpose      VARCHAR(16)   NOT NULL,
    token_hash   VARBINARY(32) NOT NULL,
    email        VARCHAR(320)  NOT NULL,
    browser_hash VARBINARY(32) NULL,
    attempts     BIGINT        NOT NULL DEFAULT 0,
    created_at   BIGINT        NOT NULL,
    expires_at   BIGINT        NOT NULL,
    used_at      BIGINT        NULL,
    KEY auth_tokens_user (user_id, purpose, created_at),
    KEY auth_tokens_hash (token_hash),
    KEY auth_tokens_expires (expires_at),
    CONSTRAINT auth_tokens_purpose CHECK (purpose IN ('login_code', 'magic_link', 'verify_email')),
    CONSTRAINT auth_tokens_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

ALTER TABLE sessions ADD COLUMN method VARCHAR(16) NOT NULL DEFAULT 'password';

-- +goose Down

ALTER TABLE sessions DROP COLUMN method;
DROP TABLE auth_tokens;
/*M! ALTER TABLE users DROP KEY users_email, DROP COLUMN email_key */;
ALTER TABLE users DROP COLUMN email_verified_at;
