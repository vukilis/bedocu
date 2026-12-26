-- OAuth applications (v9.0.0, decided 2026-12-25); same as the SQLite
-- migration 00048_oauth.sql, see there. redirect_uris is TEXT (the row size
-- limit).

-- +goose Up

CREATE TABLE oauth_apps (
    id                 BIGINT        NOT NULL AUTO_INCREMENT PRIMARY KEY,
    name               VARCHAR(64)   NOT NULL,
    client_id          VARCHAR(64)   NOT NULL,
    client_secret_hash VARBINARY(32) NOT NULL,
    redirect_uris      TEXT          NOT NULL,
    logo               VARCHAR(64)   NULL,
    created_by         BIGINT        NULL, -- NULL = deleted user
    created_at         BIGINT        NOT NULL,
    updated_at         BIGINT        NOT NULL,
    disabled_at        BIGINT        NULL,
    UNIQUE KEY oauth_apps_client_id (client_id),
    CONSTRAINT oauth_apps_created_by_fk FOREIGN KEY (created_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE oauth_grants (
    id           BIGINT        NOT NULL AUTO_INCREMENT PRIMARY KEY,
    app_id       BIGINT        NOT NULL,
    user_id      BIGINT        NOT NULL,
    scopes       VARCHAR(1024) NOT NULL,
    created_at   BIGINT        NOT NULL,
    last_used_at BIGINT        NULL,
    UNIQUE KEY oauth_grants_app_user (app_id, user_id),
    KEY oauth_grants_user (user_id, created_at),
    CONSTRAINT oauth_grants_app_fk FOREIGN KEY (app_id) REFERENCES oauth_apps (id) ON DELETE CASCADE,
    CONSTRAINT oauth_grants_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE oauth_codes (
    code_hash      VARBINARY(32) NOT NULL PRIMARY KEY,
    grant_id       BIGINT        NOT NULL,
    scopes         VARCHAR(1024) NOT NULL,
    redirect_uri   VARCHAR(1024) NOT NULL,
    code_challenge VARCHAR(64)   NOT NULL,
    created_at     BIGINT        NOT NULL,
    expires_at     BIGINT        NOT NULL,
    used_at        BIGINT        NULL,
    KEY oauth_codes_grant (grant_id),
    KEY oauth_codes_expires (expires_at),
    CONSTRAINT oauth_codes_grant_fk FOREIGN KEY (grant_id) REFERENCES oauth_grants (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE oauth_tokens (
    id         BIGINT        NOT NULL AUTO_INCREMENT PRIMARY KEY,
    grant_id   BIGINT        NOT NULL,
    kind       VARCHAR(16)   NOT NULL CHECK (kind IN ('access', 'refresh')),
    token_hash VARBINARY(32) NOT NULL,
    code_hash  VARBINARY(32) NOT NULL,
    scopes     VARCHAR(1024) NOT NULL,
    created_at BIGINT        NOT NULL,
    expires_at BIGINT        NOT NULL,
    used_at    BIGINT        NULL,
    UNIQUE KEY oauth_tokens_hash (token_hash),
    KEY oauth_tokens_grant (grant_id),
    KEY oauth_tokens_expires (expires_at),
    CONSTRAINT oauth_tokens_grant_fk FOREIGN KEY (grant_id) REFERENCES oauth_grants (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

-- +goose Down

DROP TABLE oauth_tokens;
DROP TABLE oauth_codes;
DROP TABLE oauth_grants;
DROP TABLE oauth_apps;
