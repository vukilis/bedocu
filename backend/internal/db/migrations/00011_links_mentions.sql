-- Links between notes, @mentions and mention notifications (decided
-- 2026-12-08). Forward-only.
--
--   * document_links: every relative link from a note to another note's .md
--     file, as the notes/-relative path it resolves to ("ideas/api/plan.md").
--     Backlinks join it with documents.path, so a link to a note that does not
--     exist yet starts counting once it does. Writers replace a note's rows in
--     the transaction that saves it; renames and moves retarget the rows of
--     the notes that link to the moved ones (and rewrite those files).
--   * document_mentions: the users a note's current content @mentions. A save
--     compares against it to notify only newly mentioned users.
--   * notifications: one row per event for a user (kind 'mention' for now).
--     Rows go with the user, the document (purge) and lose their actor when
--     the actor's account is deleted.
--   * document_refs_pending: notes whose links and mentions are not indexed
--     yet (every existing note on the first start after this migration);
--     reconcile indexes and removes them, without notifying anyone.

-- +goose Up

CREATE TABLE document_links (
    source_id   INTEGER NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    target_path TEXT    NOT NULL,
    PRIMARY KEY (source_id, target_path)
) STRICT, WITHOUT ROWID;
CREATE INDEX document_links_target ON document_links (target_path);

CREATE TABLE document_mentions (
    document_id INTEGER NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    PRIMARY KEY (document_id, user_id)
) STRICT, WITHOUT ROWID;
-- Deleting a user cascades through this index.
CREATE INDEX document_mentions_user ON document_mentions (user_id);

CREATE TABLE notifications (
    id          INTEGER PRIMARY KEY,
    user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind        TEXT    NOT NULL CHECK (kind IN ('mention')),
    document_id INTEGER NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    actor_id    INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at  INTEGER NOT NULL,
    read_at     INTEGER
) STRICT;
-- The list is newest first per user; the unread badge counts a partial index.
CREATE INDEX notifications_user ON notifications (user_id, id);
CREATE INDEX notifications_unread ON notifications (user_id, document_id) WHERE read_at IS NULL;
-- Purge, account delete and retention go through these.
CREATE INDEX notifications_document ON notifications (document_id);
CREATE INDEX notifications_actor ON notifications (actor_id);
CREATE INDEX notifications_created ON notifications (created_at);

CREATE TABLE document_refs_pending (
    document_id INTEGER PRIMARY KEY REFERENCES documents (id) ON DELETE CASCADE
) STRICT;
INSERT INTO document_refs_pending (document_id) SELECT id FROM documents;

-- +goose Down

DROP TABLE document_refs_pending;
DROP INDEX notifications_created;
DROP INDEX notifications_actor;
DROP INDEX notifications_document;
DROP INDEX notifications_unread;
DROP INDEX notifications_user;
DROP TABLE notifications;
DROP INDEX document_mentions_user;
DROP TABLE document_mentions;
DROP INDEX document_links_target;
DROP TABLE document_links;
