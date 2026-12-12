-- v2.4.0: per-collection permission overrides (decided 2026-12-12).
-- Forward-only.
--
-- A row narrows or widens what a role's project binding gives inside one
-- collection (and its folders): the row itself is view, can_read adds read,
-- can_write adds write (there is no "no access" level). It takes effect only
-- while the same role has a project_permissions row on the collection's
-- project: a role bound only to a collection gets nothing. The rbac code
-- deletes a role's overrides when its project binding goes, and every
-- override of a collection when the collection moves to another project.
--
-- Effective level of a user at (project P, collection C or the root):
-- admin or owner of P → write; else the max over the user's roles R bound to
-- P of (override(R, C) if C is set and the override exists, else the
-- binding). See internal/db/queries/permissions.sql.

-- +goose Up

CREATE TABLE collection_permissions (
    role_id       INTEGER NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
    collection_id INTEGER NOT NULL REFERENCES collections (id) ON DELETE CASCADE,
    can_read      INTEGER NOT NULL DEFAULT 0,
    can_write     INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (role_id, collection_id)
) STRICT;

-- The per-collection list (side panel) and the cascade from collections.
CREATE INDEX collection_permissions_collection_id ON collection_permissions (collection_id);

-- +goose Down

DROP TABLE collection_permissions;
