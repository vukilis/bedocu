-- Groups and ACL entries for users and groups (v5.1.0, decided 2026-12-18).
-- Forward-only.
--
--   * groups: a named set of users; name unique case-insensitively.
--   * group_members: source '' = added by an admin, 'sso:<provider id>' =
--     added by the SSO group sync (which never touches '' rows).
--   * project_acl / collection_acl: next to role bindings, an entry for one
--     user or one group (exactly one of user_id / group_id). The row itself
--     is view; can_read adds read, can_write write, can_manage manage
--     (write + editing that location's permissions and appearance).
--     A collection entry counts only while the same subject has a project
--     entry (like role overrides, 00021).
--   * acl_project_grants / acl_collection_grants: every per-subject grant
--     of every user, kind 'r' role, 'u' user, 'g' group, lvl 1 view, 2 read,
--     3 write, 4 manage (roles never reach 4). The permission fragment of
--     every content query reads only these views (queries/permissions.sql).
--   * auth_providers.field_groups / admin_group and user_roles.source: the
--     SSO group mapping (source like group_members.source).

-- +goose Up

CREATE TABLE groups (
    id         INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE group_members (
    group_id   INTEGER NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    source     TEXT    NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    PRIMARY KEY (group_id, user_id)
) STRICT, WITHOUT ROWID;

CREATE INDEX group_members_user_id ON group_members (user_id);

CREATE TABLE project_acl (
    id         INTEGER PRIMARY KEY,
    project_id INTEGER NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    user_id    INTEGER REFERENCES users (id) ON DELETE CASCADE,
    group_id   INTEGER REFERENCES groups (id) ON DELETE CASCADE,
    can_read   INTEGER NOT NULL DEFAULT 0,
    can_write  INTEGER NOT NULL DEFAULT 0,
    can_manage INTEGER NOT NULL DEFAULT 0,
    CHECK ((user_id IS NULL) <> (group_id IS NULL)),
    UNIQUE (project_id, user_id),
    UNIQUE (project_id, group_id)
) STRICT;

CREATE INDEX project_acl_user_id ON project_acl (user_id);
CREATE INDEX project_acl_group_id ON project_acl (group_id);

CREATE TABLE collection_acl (
    id            INTEGER PRIMARY KEY,
    collection_id INTEGER NOT NULL REFERENCES collections (id) ON DELETE CASCADE,
    user_id       INTEGER REFERENCES users (id) ON DELETE CASCADE,
    group_id      INTEGER REFERENCES groups (id) ON DELETE CASCADE,
    can_read      INTEGER NOT NULL DEFAULT 0,
    can_write     INTEGER NOT NULL DEFAULT 0,
    can_manage    INTEGER NOT NULL DEFAULT 0,
    CHECK ((user_id IS NULL) <> (group_id IS NULL)),
    UNIQUE (collection_id, user_id),
    UNIQUE (collection_id, group_id)
) STRICT;

CREATE INDEX collection_acl_user_id ON collection_acl (user_id);
CREATE INDEX collection_acl_group_id ON collection_acl (group_id);

CREATE VIEW acl_project_grants AS
SELECT ur.user_id AS user_id, pp.project_id AS project_id, 'r' AS kind, pp.role_id AS subject_id,
       CASE WHEN pp.can_write = 1 THEN 3 WHEN pp.can_read = 1 THEN 2 ELSE 1 END AS lvl
FROM project_permissions pp JOIN user_roles ur ON ur.role_id = pp.role_id
UNION ALL
SELECT pa.user_id, pa.project_id, 'u', pa.user_id,
       CASE WHEN pa.can_manage = 1 THEN 4 WHEN pa.can_write = 1 THEN 3 WHEN pa.can_read = 1 THEN 2 ELSE 1 END
FROM project_acl pa WHERE pa.user_id IS NOT NULL
UNION ALL
SELECT gm.user_id, pa.project_id, 'g', pa.group_id,
       CASE WHEN pa.can_manage = 1 THEN 4 WHEN pa.can_write = 1 THEN 3 WHEN pa.can_read = 1 THEN 2 ELSE 1 END
FROM project_acl pa JOIN group_members gm ON gm.group_id = pa.group_id;

CREATE VIEW acl_collection_grants AS
SELECT ur.user_id AS user_id, cp.collection_id AS collection_id, co.project_id AS project_id,
       'r' AS kind, cp.role_id AS subject_id,
       CASE WHEN cp.can_write = 1 THEN 3 WHEN cp.can_read = 1 THEN 2 ELSE 1 END AS lvl
FROM collection_permissions cp
JOIN collections co ON co.id = cp.collection_id
JOIN user_roles ur ON ur.role_id = cp.role_id
UNION ALL
SELECT ca.user_id, ca.collection_id, co.project_id, 'u', ca.user_id,
       CASE WHEN ca.can_manage = 1 THEN 4 WHEN ca.can_write = 1 THEN 3 WHEN ca.can_read = 1 THEN 2 ELSE 1 END
FROM collection_acl ca JOIN collections co ON co.id = ca.collection_id
WHERE ca.user_id IS NOT NULL
UNION ALL
SELECT gm.user_id, ca.collection_id, co.project_id, 'g', ca.group_id,
       CASE WHEN ca.can_manage = 1 THEN 4 WHEN ca.can_write = 1 THEN 3 WHEN ca.can_read = 1 THEN 2 ELSE 1 END
FROM collection_acl ca
JOIN collections co ON co.id = ca.collection_id
JOIN group_members gm ON gm.group_id = ca.group_id;

ALTER TABLE auth_providers ADD COLUMN field_groups TEXT NOT NULL DEFAULT '';
ALTER TABLE auth_providers ADD COLUMN admin_group TEXT NOT NULL DEFAULT '';
ALTER TABLE user_roles ADD COLUMN source TEXT NOT NULL DEFAULT '';

-- +goose Down

ALTER TABLE user_roles DROP COLUMN source;
ALTER TABLE auth_providers DROP COLUMN admin_group;
ALTER TABLE auth_providers DROP COLUMN field_groups;
DROP VIEW acl_collection_grants;
DROP VIEW acl_project_grants;
DROP TABLE collection_acl;
DROP TABLE project_acl;
DROP TABLE group_members;
DROP TABLE groups;
