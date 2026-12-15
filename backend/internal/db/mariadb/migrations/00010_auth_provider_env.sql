-- SSO providers from env too (decided 2026-12-15, v5.0.0); same as the
-- SQLite migration 00030_auth_provider_env.sql, see there. A unique key
-- allows many NULLs (GUI providers).

-- +goose Up

ALTER TABLE auth_providers ADD COLUMN env_key VARCHAR(32) NULL;
CREATE UNIQUE INDEX auth_providers_env_key ON auth_providers (env_key);

-- +goose Down

DROP INDEX auth_providers_env_key ON auth_providers;
ALTER TABLE auth_providers DROP COLUMN env_key;
