-- Note subscriptions (decided 2026-12-09). Forward-only.
--
--   * document_subscriptions: a user follows a note. A save that changes its
--     content or title notifies every subscriber other than the author who
--     can still read the note (kind 'change'). Rows go with the user and the
--     document (purge); archiving keeps them, so a restore keeps followers.
--   * notifications.kind gains 'change'. SQLite cannot alter a CHECK
--     constraint, so the table is rebuilt (nothing references it).

-- +goose Up

CREATE TABLE document_subscriptions (
    user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    document_id INTEGER NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    created_at  INTEGER NOT NULL,
    PRIMARY KEY (document_id, user_id)
) STRICT, WITHOUT ROWID;
-- Deleting a user cascades through this index.
CREATE INDEX document_subscriptions_user ON document_subscriptions (user_id);

CREATE TABLE notifications_new (
    id          INTEGER PRIMARY KEY,
    user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind        TEXT    NOT NULL CHECK (kind IN ('mention', 'change')),
    document_id INTEGER NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    actor_id    INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at  INTEGER NOT NULL,
    read_at     INTEGER,
    seen_at     INTEGER
) STRICT;
INSERT INTO notifications_new (id, user_id, kind, document_id, actor_id, created_at, read_at, seen_at)
SELECT id, user_id, kind, document_id, actor_id, created_at, read_at, seen_at FROM notifications;
DROP TABLE notifications;
ALTER TABLE notifications_new RENAME TO notifications;
CREATE INDEX notifications_user ON notifications (user_id, id);
CREATE INDEX notifications_unread ON notifications (user_id, document_id) WHERE read_at IS NULL;
CREATE INDEX notifications_unseen ON notifications (user_id) WHERE seen_at IS NULL;
CREATE INDEX notifications_document ON notifications (document_id);
CREATE INDEX notifications_actor ON notifications (actor_id);
CREATE INDEX notifications_created ON notifications (created_at);

-- +goose Down

DELETE FROM notifications WHERE kind = 'change';
CREATE TABLE notifications_old (
    id          INTEGER PRIMARY KEY,
    user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind        TEXT    NOT NULL CHECK (kind IN ('mention')),
    document_id INTEGER NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    actor_id    INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at  INTEGER NOT NULL,
    read_at     INTEGER,
    seen_at     INTEGER
) STRICT;
INSERT INTO notifications_old SELECT id, user_id, kind, document_id, actor_id, created_at, read_at, seen_at FROM notifications;
DROP TABLE notifications;
ALTER TABLE notifications_old RENAME TO notifications;
CREATE INDEX notifications_user ON notifications (user_id, id);
CREATE INDEX notifications_unread ON notifications (user_id, document_id) WHERE read_at IS NULL;
CREATE INDEX notifications_unseen ON notifications (user_id) WHERE seen_at IS NULL;
CREATE INDEX notifications_document ON notifications (document_id);
CREATE INDEX notifications_actor ON notifications (actor_id);
CREATE INDEX notifications_created ON notifications (created_at);
DROP INDEX document_subscriptions_user;
DROP TABLE document_subscriptions;
