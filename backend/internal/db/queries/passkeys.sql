-- Passkeys (WebAuthn, v5.0.0, migration passkeys).

-- name: CreatePasskey :exec
INSERT INTO passkeys (user_id, name, credential_id, public_key, attestation_type, aaguid,
                      sign_count, transports, backup_eligible, backup_state, created_at)
VALUES (sqlc.arg(user_id), sqlc.arg(name), sqlc.arg(credential_id), sqlc.arg(public_key),
        sqlc.arg(attestation_type), sqlc.arg(aaguid), sqlc.arg(sign_count), sqlc.arg(transports),
        sqlc.arg(backup_eligible), sqlc.arg(backup_state), sqlc.arg(now));

-- name: GetPasskeyByCredentialID :one
SELECT * FROM passkeys WHERE credential_id = sqlc.arg(credential_id);

-- name: GetPasskey :one
SELECT * FROM passkeys WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: ListPasskeys :many
SELECT * FROM passkeys WHERE user_id = sqlc.arg(user_id) ORDER BY created_at, id;

-- name: RenamePasskey :execrows
UPDATE passkeys SET name = sqlc.arg(name) WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: TouchPasskey :exec
-- A sign-in with the passkey: new signature counter and backup state.
UPDATE passkeys SET sign_count = sqlc.arg(sign_count), backup_state = sqlc.arg(backup_state),
                    last_used_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: DeletePasskey :execrows
DELETE FROM passkeys WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: CountUserPasskeys :one
SELECT COUNT(*) FROM passkeys WHERE user_id = sqlc.arg(user_id);

-- name: CountActiveAdminsWithPasskey :one
-- Active admins with a passkey (lockout notice).
SELECT COUNT(DISTINCT u.id) FROM users u
JOIN user_roles ur ON ur.user_id = u.id AND ur.role_id = 1
JOIN passkeys p ON p.user_id = u.id
WHERE u.disabled_at IS NULL;
