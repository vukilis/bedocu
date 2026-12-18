-- Groups and ACL entries for users and groups (v5.1.0, decided 2026-12-18);
-- same as the SQLite migration 00033_groups_acl.sql, see there. Nullable
-- user_id / group_id: a UNIQUE key allows several NULLs, so one key per
-- subject kind is enough.

-- +goose Up

CREATE TABLE `groups` (
    id         BIGINT      NOT NULL AUTO_INCREMENT PRIMARY KEY,
    name       VARCHAR(64) NOT NULL /*M! COLLATE utf8mb4_uca1400_as_ci */,
    created_at BIGINT      NOT NULL,
    updated_at BIGINT      NOT NULL,
    UNIQUE KEY groups_name (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE group_members (
    group_id   BIGINT      NOT NULL,
    user_id    BIGINT      NOT NULL,
    source     VARCHAR(64) NOT NULL DEFAULT '',
    created_at BIGINT      NOT NULL,
    PRIMARY KEY (group_id, user_id),
    KEY group_members_user_id (user_id),
    CONSTRAINT group_members_group_fk FOREIGN KEY (group_id) REFERENCES `groups` (id) ON DELETE CASCADE,
    CONSTRAINT group_members_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE project_acl (
    id         BIGINT  NOT NULL AUTO_INCREMENT PRIMARY KEY,
    project_id BIGINT  NOT NULL,
    user_id    BIGINT  NULL,
    group_id   BIGINT  NULL,
    can_read   BOOLEAN NOT NULL DEFAULT 0,
    can_write  BOOLEAN NOT NULL DEFAULT 0,
    can_manage BOOLEAN NOT NULL DEFAULT 0,
    UNIQUE KEY project_acl_project_user (project_id, user_id),
    UNIQUE KEY project_acl_project_group (project_id, group_id),
    KEY project_acl_user_id (user_id),
    KEY project_acl_group_id (group_id),
    CONSTRAINT project_acl_one_subject CHECK ((user_id IS NULL) <> (group_id IS NULL)),
    CONSTRAINT project_acl_project_fk FOREIGN KEY (project_id) REFERENCES projects (id) ON DELETE CASCADE,
    CONSTRAINT project_acl_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
    CONSTRAINT project_acl_group_fk FOREIGN KEY (group_id) REFERENCES `groups` (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE collection_acl (
    id            BIGINT  NOT NULL AUTO_INCREMENT PRIMARY KEY,
    collection_id BIGINT  NOT NULL,
    user_id       BIGINT  NULL,
    group_id      BIGINT  NULL,
    can_read      BOOLEAN NOT NULL DEFAULT 0,
    can_write     BOOLEAN NOT NULL DEFAULT 0,
    can_manage    BOOLEAN NOT NULL DEFAULT 0,
    UNIQUE KEY collection_acl_collection_user (collection_id, user_id),
    UNIQUE KEY collection_acl_collection_group (collection_id, group_id),
    KEY collection_acl_user_id (user_id),
    KEY collection_acl_group_id (group_id),
    CONSTRAINT collection_acl_one_subject CHECK ((user_id IS NULL) <> (group_id IS NULL)),
    CONSTRAINT collection_acl_collection_fk FOREIGN KEY (collection_id) REFERENCES collections (id) ON DELETE CASCADE,
    CONSTRAINT collection_acl_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
    CONSTRAINT collection_acl_group_fk FOREIGN KEY (group_id) REFERENCES `groups` (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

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

ALTER TABLE auth_providers ADD COLUMN field_groups VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE auth_providers ADD COLUMN admin_group VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE user_roles ADD COLUMN source VARCHAR(64) NOT NULL DEFAULT '';

-- +goose Down

ALTER TABLE user_roles DROP COLUMN source;
ALTER TABLE auth_providers DROP COLUMN admin_group;
ALTER TABLE auth_providers DROP COLUMN field_groups;
DROP VIEW acl_collection_grants;
DROP VIEW acl_project_grants;
DROP TABLE collection_acl;
DROP TABLE project_acl;
DROP TABLE group_members;
DROP TABLE `groups`;
