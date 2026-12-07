-- Phase 8: indexes for the Archive and Attachments pages. Forward-only.
--
--   * documents_archived: the archive list, newest archived first, keyset
--     paginated by (archived_at, id). Partial: only archived rows, so it stays
--     small and costs active-document writes nothing.
--   * attachments_created: the attachments list across categories, newest
--     first, keyset paginated by (created_at, id). (A list filtered to one
--     category uses attachments_category_created.)

-- +goose Up

CREATE INDEX documents_archived ON documents (archived_at, id) WHERE archived_at IS NOT NULL;
CREATE INDEX attachments_created ON attachments (created_at, id);

-- +goose Down

DROP INDEX attachments_created;
DROP INDEX documents_archived;
