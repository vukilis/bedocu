-- SSO providers added in the GUI (v5.0.0, migration auth_providers).
-- client_secret is sealed (internal/secretbox); never select it into an API
-- answer.

-- name: ListAuthProviders :many
SELECT * FROM auth_providers ORDER BY position, id;

-- name: GetAuthProvider :one
SELECT * FROM auth_providers WHERE id = sqlc.arg(id);

-- name: CreateAuthProviderExec :execlastid
-- MariaDB has no RETURNING here: the adapter's CreateAuthProvider reads the
-- row back with GetAuthProvider.
INSERT INTO auth_providers (
    name, template, client_id, client_secret, auth_url, token_url, userinfo_url, scopes,
    field_subject, field_username, field_email, field_display_name, field_email_verified,
    trust_email, enabled, position, created_by, env_key, field_groups, admin_group, created_at, updated_at
) VALUES (
    sqlc.arg(name), sqlc.arg(template), sqlc.arg(client_id), sqlc.arg(client_secret),
    sqlc.arg(auth_url), sqlc.arg(token_url), sqlc.arg(userinfo_url), sqlc.arg(scopes),
    sqlc.arg(field_subject), sqlc.arg(field_username), sqlc.arg(field_email),
    sqlc.arg(field_display_name), sqlc.arg(field_email_verified),
    sqlc.arg(trust_email), sqlc.arg(enabled), sqlc.arg(position), sqlc.narg(created_by), sqlc.narg(env_key),
    sqlc.arg(field_groups), sqlc.arg(admin_group), sqlc.arg(now), sqlc.arg(now)
);

-- name: UpdateAuthProvider :execrows
UPDATE auth_providers SET
    name = sqlc.arg(name), template = sqlc.arg(template), client_id = sqlc.arg(client_id),
    client_secret = sqlc.arg(client_secret), auth_url = sqlc.arg(auth_url), token_url = sqlc.arg(token_url),
    userinfo_url = sqlc.arg(userinfo_url), scopes = sqlc.arg(scopes), field_subject = sqlc.arg(field_subject),
    field_username = sqlc.arg(field_username), field_email = sqlc.arg(field_email),
    field_display_name = sqlc.arg(field_display_name), field_email_verified = sqlc.arg(field_email_verified),
    trust_email = sqlc.arg(trust_email), enabled = sqlc.arg(enabled), position = sqlc.arg(position),
    field_groups = sqlc.arg(field_groups), admin_group = sqlc.arg(admin_group),
    updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: DeleteAuthProvider :execrows
DELETE FROM auth_providers WHERE id = sqlc.arg(id);

-- name: DeleteUserIdentitiesByProvider :execrows
-- A deleted provider takes its linked identities along (same transaction).
DELETE FROM user_identities WHERE provider = sqlc.arg(provider);
