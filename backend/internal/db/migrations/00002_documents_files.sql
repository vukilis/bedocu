-- Phase 4: filesystem bookkeeping for documents. Forward-only.
--
--   * missing_at: set by startup reconcile when a document's file is gone
--     (NULL = file present). Cleared when the file reappears or is rewritten.
--   * file_size / file_mtime: what the file looked like after bedocu last
--     wrote or indexed it (bytes, unix nanoseconds). Reconcile compares them
--     with os.Stat and only reads + hashes files whose size or mtime changed,
--     so a restart with thousands of unchanged notes costs one stat per file.
--     -1 / 0 = unknown, which forces a hash on the next reconcile.
--   * documents_category_title: the sidebar list is per category, active
--     only, sorted by title (case-insensitive) with id as the tie-breaker for
--     the keyset cursor.

-- +goose Up

ALTER TABLE documents ADD COLUMN missing_at INTEGER;
ALTER TABLE documents ADD COLUMN file_size  INTEGER NOT NULL DEFAULT -1;
ALTER TABLE documents ADD COLUMN file_mtime INTEGER NOT NULL DEFAULT 0;

CREATE INDEX documents_category_title ON documents (category_id, title COLLATE NOCASE, id) WHERE archived_at IS NULL;

-- +goose Down

DROP INDEX documents_category_title;
ALTER TABLE documents DROP COLUMN file_mtime;
ALTER TABLE documents DROP COLUMN file_size;
ALTER TABLE documents DROP COLUMN missing_at;
