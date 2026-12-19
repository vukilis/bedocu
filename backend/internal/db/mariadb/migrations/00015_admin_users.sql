-- Admin user management (v6.0.0); same as the SQLite migration
-- 00035_admin_users.sql, see there. auth_tokens' named CHECK is dropped and
-- added again (sqlc's parser doesn't know DROP CONSTRAINT, hence /*M!).

-- +goose Up

ALTER TABLE users ADD COLUMN must_change_password BOOLEAN NOT NULL DEFAULT 0;
/*M! ALTER TABLE auth_tokens DROP CONSTRAINT auth_tokens_purpose */;
/*M! ALTER TABLE auth_tokens ADD CONSTRAINT auth_tokens_purpose
    CHECK (purpose IN ('login_code', 'magic_link', 'verify_email', 'invite')) */;

-- +goose Down

DELETE FROM auth_tokens WHERE purpose = 'invite';
/*M! ALTER TABLE auth_tokens DROP CONSTRAINT auth_tokens_purpose */;
/*M! ALTER TABLE auth_tokens ADD CONSTRAINT auth_tokens_purpose
    CHECK (purpose IN ('login_code', 'magic_link', 'verify_email')) */;
ALTER TABLE users DROP COLUMN must_change_password;
