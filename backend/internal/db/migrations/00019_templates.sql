-- Templates (decided 2026-12-11, v2.3.0). Forward-only.
--
--   * templates: note templates. The body is a plain Markdown file:
--     notes/_templates/<slug>.md for a workspace template (project_id NULL,
--     managed by admins) or notes/<project>/_templates/<slug>.md for a
--     project template (managed by anyone with write access to the project,
--     deleted with it). The notes reconcile skips _-prefixed directories; the
--     template reconcile adopts untracked files and drops rows whose file is
--     gone.
--   * slug is unique per scope and name (case-insensitive) too. NULLs are
--     distinct in a UNIQUE constraint, so the workspace scope gets its own
--     partial indexes. templates_project_slug also serves the per-project list.
--   * type is the type of the notes created from it (see documents.type).

-- +goose Up

CREATE TABLE templates (
    id         INTEGER PRIMARY KEY,
    project_id INTEGER REFERENCES projects (id) ON DELETE CASCADE, -- NULL = workspace template
    slug       TEXT    NOT NULL, -- file name without .md
    name       TEXT    NOT NULL COLLATE NOCASE,
    type       TEXT    NOT NULL DEFAULT 'documentation'
        CHECK (type IN ('documentation', 'install', 'diagram')),
    created_by INTEGER REFERENCES users (id) ON DELETE SET NULL, -- NULL = deleted user (or adopted from disk)
    updated_by INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE UNIQUE INDEX templates_project_slug ON templates (project_id, slug) WHERE project_id IS NOT NULL;
CREATE UNIQUE INDEX templates_project_name ON templates (project_id, name) WHERE project_id IS NOT NULL;
CREATE UNIQUE INDEX templates_workspace_slug ON templates (slug) WHERE project_id IS NULL;
CREATE UNIQUE INDEX templates_workspace_name ON templates (name) WHERE project_id IS NULL;

-- +goose Down

DROP TABLE templates;
