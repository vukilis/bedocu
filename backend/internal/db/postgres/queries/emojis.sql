-- Custom emojis (migration 00020). Images live in data/emojis/<file>.

-- name: ListCustomEmojis :many
SELECT * FROM custom_emojis ORDER BY name;

-- name: GetCustomEmoji :one
SELECT * FROM custom_emojis WHERE id = $1;

-- name: GetCustomEmojiByName :one
SELECT * FROM custom_emojis WHERE name = $1;

-- name: CreateCustomEmoji :one
INSERT INTO custom_emojis (name, file, created_by, created_at)
VALUES (sqlc.arg(name), sqlc.arg(file), sqlc.narg(created_by), sqlc.arg(now))
RETURNING *;

-- name: DeleteCustomEmoji :exec
DELETE FROM custom_emojis WHERE id = $1;

-- name: RenameCustomEmoji :execrows
UPDATE custom_emojis SET name = sqlc.arg(name) WHERE id = sqlc.arg(id);
