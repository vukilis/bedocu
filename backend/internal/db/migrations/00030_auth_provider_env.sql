-- SSO providers from env too (decided 2026-12-15, v5.0.0). Forward-only.
--
--   * env_key is the key of a provider declared in BEDOCU_SSO_PROVIDERS
--     (lowercase [a-z][a-z0-9_]{0,31}); NULL = added in the GUI.
--   * Startup sync creates or updates rows by env_key; a key that left the
--     list keeps its row (disabled), so linked identities stay.
--   * An env provider's client_secret is '' (the secret stays in memory).

-- +goose Up

ALTER TABLE auth_providers ADD COLUMN env_key TEXT;
CREATE UNIQUE INDEX auth_providers_env_key ON auth_providers (env_key);

-- +goose Down

DROP INDEX auth_providers_env_key;
ALTER TABLE auth_providers DROP COLUMN env_key;
