-- Viewer insights (decided 2026-12-08): who read a note and when.
-- Forward-only.
--
-- One row per (document, user): first and last time the user opened the
-- note's read view and how many times. Opens within insights.ViewGap of the
-- previous one only move last_viewed_at, so reloads don't inflate the count.
-- Rows go with the document (purge) or the user (account delete).
--
-- user_preferences.viewer_insights: NULL = server default
-- (defaults.viewer_insights). Off means the user's views are not recorded,
-- their past views are left out of every insights list, and they don't see
-- insights themselves.

-- +goose Up

CREATE TABLE document_views (
    document_id     INTEGER NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    user_id         INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    first_viewed_at INTEGER NOT NULL,
    last_viewed_at  INTEGER NOT NULL,
    view_count      INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (document_id, user_id)
) STRICT, WITHOUT ROWID;
-- The viewer list is sorted by last view, newest first.
CREATE INDEX document_views_last ON document_views (document_id, last_viewed_at);
-- Deleting a user cascades through this index.
CREATE INDEX document_views_user ON document_views (user_id);

ALTER TABLE user_preferences ADD COLUMN viewer_insights INTEGER CHECK (viewer_insights IN (0, 1));

-- +goose Down

ALTER TABLE user_preferences DROP COLUMN viewer_insights;
DROP INDEX document_views_user;
DROP INDEX document_views_last;
DROP TABLE document_views;
