-- v2.0.0: the v1 "category" becomes a "project" (decided 2026-12-10).
-- Forward-only. The on-disk layout of notes/ does not change here.
--
--   * Tables categories → projects, category_permissions → project_permissions.
--     With foreign_keys on and legacy_alter_table off, SQLite rewrites the
--     REFERENCES clauses of the other tables.
--   * Columns category_id → project_id on project_permissions, documents,
--     attachments and document_versions.
--   * SQLite cannot rename an index, so the indexes named after the category
--     are dropped and recreated with the same columns and WHERE clauses.
--   * Audit data: the log area 'category' and the target type 'category'
--     become 'project', the admin action 'category_transfer' becomes
--     'project_transfer', and the meta keys naming categories are renamed.
--     The audit_logs.category column (the log area) keeps its name.

-- +goose Up

ALTER TABLE categories RENAME TO projects;
ALTER TABLE category_permissions RENAME TO project_permissions;

ALTER TABLE project_permissions RENAME COLUMN category_id TO project_id;
ALTER TABLE documents RENAME COLUMN category_id TO project_id;
ALTER TABLE attachments RENAME COLUMN category_id TO project_id;
ALTER TABLE document_versions RENAME COLUMN category_id TO project_id;

DROP INDEX category_permissions_category_id;
CREATE INDEX project_permissions_project_id ON project_permissions (project_id);
DROP INDEX documents_category_id;
CREATE INDEX documents_project_id ON documents (project_id, updated_at);
DROP INDEX documents_category_title;
CREATE INDEX documents_project_title ON documents (project_id, title COLLATE NOCASE, id) WHERE archived_at IS NULL;
DROP INDEX documents_category_folder_slug;
CREATE UNIQUE INDEX documents_project_folder_slug ON documents (project_id, folder, slug) WHERE archived_at IS NULL;
DROP INDEX attachments_category_created;
CREATE INDEX attachments_project_created ON attachments (project_id, created_at);
DROP INDEX document_versions_category_id;
CREATE INDEX document_versions_project_id ON document_versions (project_id);

UPDATE audit_logs SET category = 'project' WHERE category = 'category';
UPDATE audit_logs SET target_type = 'project' WHERE target_type = 'category';
UPDATE audit_logs SET action = 'project_transfer' WHERE category = 'admin' AND action = 'category_transfer';
UPDATE audit_logs SET meta_json = json_set(json_remove(meta_json, '$.category_id'), '$.project_id', json_extract(meta_json, '$.category_id'))
WHERE json_valid(meta_json) AND json_type(meta_json, '$.category_id') IS NOT NULL;
UPDATE audit_logs SET meta_json = json_set(json_remove(meta_json, '$.from_category_id'), '$.from_project_id', json_extract(meta_json, '$.from_category_id'))
WHERE json_valid(meta_json) AND json_type(meta_json, '$.from_category_id') IS NOT NULL;
UPDATE audit_logs SET meta_json = json_set(json_remove(meta_json, '$.categories_transferred'), '$.projects_transferred', json_extract(meta_json, '$.categories_transferred'))
WHERE json_valid(meta_json) AND json_type(meta_json, '$.categories_transferred') IS NOT NULL;
UPDATE audit_logs SET meta_json = json_set(json_remove(meta_json, '$.categories_created'), '$.projects_created', json_extract(meta_json, '$.categories_created'))
WHERE json_valid(meta_json) AND json_type(meta_json, '$.categories_created') IS NOT NULL;
UPDATE audit_logs SET meta_json = json_set(json_remove(meta_json, '$.categories'), '$.projects', json_extract(meta_json, '$.categories'))
WHERE json_valid(meta_json) AND json_type(meta_json, '$.categories') IS NOT NULL;

-- +goose Down

UPDATE audit_logs SET meta_json = json_set(json_remove(meta_json, '$.projects'), '$.categories', json_extract(meta_json, '$.projects'))
WHERE json_valid(meta_json) AND json_type(meta_json, '$.projects') IS NOT NULL;
UPDATE audit_logs SET meta_json = json_set(json_remove(meta_json, '$.projects_created'), '$.categories_created', json_extract(meta_json, '$.projects_created'))
WHERE json_valid(meta_json) AND json_type(meta_json, '$.projects_created') IS NOT NULL;
UPDATE audit_logs SET meta_json = json_set(json_remove(meta_json, '$.projects_transferred'), '$.categories_transferred', json_extract(meta_json, '$.projects_transferred'))
WHERE json_valid(meta_json) AND json_type(meta_json, '$.projects_transferred') IS NOT NULL;
UPDATE audit_logs SET meta_json = json_set(json_remove(meta_json, '$.from_project_id'), '$.from_category_id', json_extract(meta_json, '$.from_project_id'))
WHERE json_valid(meta_json) AND json_type(meta_json, '$.from_project_id') IS NOT NULL;
UPDATE audit_logs SET meta_json = json_set(json_remove(meta_json, '$.project_id'), '$.category_id', json_extract(meta_json, '$.project_id'))
WHERE json_valid(meta_json) AND json_type(meta_json, '$.project_id') IS NOT NULL;
UPDATE audit_logs SET action = 'category_transfer' WHERE category = 'admin' AND action = 'project_transfer';
UPDATE audit_logs SET target_type = 'category' WHERE target_type = 'project';
UPDATE audit_logs SET category = 'category' WHERE category = 'project';

DROP INDEX document_versions_project_id;
CREATE INDEX document_versions_category_id ON document_versions (project_id);
DROP INDEX attachments_project_created;
CREATE INDEX attachments_category_created ON attachments (project_id, created_at);
DROP INDEX documents_project_folder_slug;
CREATE UNIQUE INDEX documents_category_folder_slug ON documents (project_id, folder, slug) WHERE archived_at IS NULL;
DROP INDEX documents_project_title;
CREATE INDEX documents_category_title ON documents (project_id, title COLLATE NOCASE, id) WHERE archived_at IS NULL;
DROP INDEX documents_project_id;
CREATE INDEX documents_category_id ON documents (project_id, updated_at);
DROP INDEX project_permissions_project_id;
CREATE INDEX category_permissions_category_id ON project_permissions (project_id);

ALTER TABLE document_versions RENAME COLUMN project_id TO category_id;
ALTER TABLE attachments RENAME COLUMN project_id TO category_id;
ALTER TABLE documents RENAME COLUMN project_id TO category_id;
ALTER TABLE project_permissions RENAME COLUMN project_id TO category_id;

ALTER TABLE project_permissions RENAME TO category_permissions;
ALTER TABLE projects RENAME TO categories;
