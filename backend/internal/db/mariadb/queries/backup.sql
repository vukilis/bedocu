-- Backup import (internal/notes/import.go).

-- name: GetCollectionByName :one
-- A project's collection by name (COLLATE NOCASE; served by the
-- UNIQUE (project_id, name) index).
SELECT * FROM collections WHERE project_id = sqlc.arg(project_id) AND name = sqlc.arg(name);
