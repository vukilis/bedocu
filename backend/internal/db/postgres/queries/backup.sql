-- Backup import (internal/notes/import.go).

-- name: GetCollectionByName :one
-- A project's collection by name (case-insensitive; served by the
-- unique index on (project_id, lower(name))).
SELECT * FROM collections WHERE project_id = sqlc.arg(project_id) AND lower(name) = lower(sqlc.arg(name)::text);
