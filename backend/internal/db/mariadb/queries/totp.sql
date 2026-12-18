-- TOTP second factor (v5.1.0, migration totp).

-- name: GetUserTOTP :one
SELECT * FROM user_totp WHERE user_id = sqlc.arg(user_id);

-- name: CreateUserTOTP :exec
INSERT INTO user_totp (user_id, secret, created_at, last_step)
VALUES (sqlc.arg(user_id), sqlc.arg(secret), sqlc.arg(now), 0);

-- name: DeleteUserTOTP :execrows
DELETE FROM user_totp WHERE user_id = sqlc.arg(user_id);

-- name: EnableUserTOTP :execrows
-- Confirms a setup with its first code (step = the matched time step).
UPDATE user_totp SET enabled_at = sqlc.arg(now), last_step = sqlc.arg(step)
WHERE user_id = sqlc.arg(user_id) AND enabled_at IS NULL;

-- name: SetUserTOTPStep :execrows
-- Accepts a code once: 0 rows = the step (or a later one) was used already.
UPDATE user_totp SET last_step = sqlc.arg(step)
WHERE user_id = sqlc.arg(user_id) AND last_step < sqlc.arg(step);

-- name: ListTOTPEnabledUserIDs :many
SELECT user_id FROM user_totp WHERE enabled_at IS NOT NULL ORDER BY user_id;

-- name: CreateTOTPRecoveryCode :exec
INSERT INTO totp_recovery_codes (user_id, code_hash, created_at)
VALUES (sqlc.arg(user_id), sqlc.arg(code_hash), sqlc.arg(now));

-- name: DeleteTOTPRecoveryCodes :exec
DELETE FROM totp_recovery_codes WHERE user_id = sqlc.arg(user_id);

-- name: UseTOTPRecoveryCode :execrows
UPDATE totp_recovery_codes SET used_at = sqlc.arg(now)
WHERE user_id = sqlc.arg(user_id) AND code_hash = sqlc.arg(code_hash) AND used_at IS NULL;

-- name: CountTOTPRecoveryCodesLeft :one
SELECT COUNT(*) FROM totp_recovery_codes WHERE user_id = sqlc.arg(user_id) AND used_at IS NULL;
