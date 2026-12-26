-- Webhooks (v9.0.0, decided 2026-12-25). Forward-only.
--
--   * webhooks.user_id NULL = instance-wide (managed by admins).
--   * secret: the signing secret sealed with BEDOCU_SECRET_KEY (secretbox).
--   * event_types: space-separated events.Type names.
--   * project_limited: only events of project_id. Deleting that project sets
--     project_id NULL but keeps the flag, so the webhook matches nothing
--     instead of silently widening to every project.
--   * disabled_reason: '' (on, or switched off by hand) | 'failures' |
--     'gone'; validated in Go. failure_count: failed deliveries in a row.
--   * webhook_deliveries: the queue and the log. next_attempt_at NULL = no
--     further attempt; delivered_at is set on success.
--   * AUTOINCREMENT: ids are never reused, so the answer to a request still on
--     its way can't count for a webhook made after its own was deleted.
--   * notifications: kind 'webhook_disabled' is about a webhook, not a note,
--     so document_id becomes nullable and exactly one of document_id and
--     webhook_id is set. SQLite can't alter a CHECK or NOT NULL, so the
--     table is rebuilt (nothing references it).

-- +goose Up

CREATE TABLE webhooks (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id         INTEGER REFERENCES users (id) ON DELETE CASCADE,
    name            TEXT    NOT NULL,
    url             TEXT    NOT NULL,
    secret          TEXT    NOT NULL,
    event_types     TEXT    NOT NULL,
    project_id      INTEGER REFERENCES projects (id) ON DELETE SET NULL,
    project_limited INTEGER NOT NULL DEFAULT 0 CHECK (project_limited IN (0, 1)),
    enabled         INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    failure_count   INTEGER NOT NULL DEFAULT 0,
    disabled_reason TEXT    NOT NULL DEFAULT '',
    created_by      INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL
) STRICT;
CREATE INDEX webhooks_user ON webhooks (user_id, id);
CREATE INDEX webhooks_project ON webhooks (project_id);
CREATE INDEX webhooks_created_by ON webhooks (created_by);

CREATE TABLE webhook_deliveries (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    webhook_id       INTEGER NOT NULL REFERENCES webhooks (id) ON DELETE CASCADE,
    event_seq        INTEGER NOT NULL,
    event_type       TEXT    NOT NULL,
    payload          TEXT    NOT NULL,
    status           TEXT    NOT NULL CHECK (status IN ('pending', 'ok', 'failed')),
    attempts         INTEGER NOT NULL DEFAULT 0,
    next_attempt_at  INTEGER,
    last_status_code INTEGER,
    last_error       TEXT    NOT NULL DEFAULT '',
    created_at       INTEGER NOT NULL,
    delivered_at     INTEGER
) STRICT;
-- The queue is read per webhook, so one with a long backlog can't hide the others.
CREATE INDEX webhook_deliveries_queue ON webhook_deliveries (status, webhook_id, next_attempt_at);
CREATE INDEX webhook_deliveries_webhook ON webhook_deliveries (webhook_id, id);
CREATE INDEX webhook_deliveries_created ON webhook_deliveries (created_at);

CREATE TABLE notifications_new (
    id          INTEGER PRIMARY KEY,
    user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind        TEXT    NOT NULL CHECK (kind IN ('mention', 'change', 'flagged', 'webhook_disabled')),
    document_id INTEGER REFERENCES documents (id) ON DELETE CASCADE,
    webhook_id  INTEGER REFERENCES webhooks (id) ON DELETE CASCADE,
    actor_id    INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at  INTEGER NOT NULL,
    read_at     INTEGER,
    seen_at     INTEGER,
    CHECK ((document_id IS NULL) <> (webhook_id IS NULL))
) STRICT;
INSERT INTO notifications_new (id, user_id, kind, document_id, actor_id, created_at, read_at, seen_at)
SELECT id, user_id, kind, document_id, actor_id, created_at, read_at, seen_at FROM notifications;
DROP TABLE notifications;
ALTER TABLE notifications_new RENAME TO notifications;
CREATE INDEX notifications_user ON notifications (user_id, id);
CREATE INDEX notifications_unread ON notifications (user_id, document_id) WHERE read_at IS NULL;
CREATE INDEX notifications_unseen ON notifications (user_id) WHERE seen_at IS NULL;
CREATE INDEX notifications_document ON notifications (document_id);
CREATE INDEX notifications_webhook ON notifications (webhook_id);
CREATE INDEX notifications_actor ON notifications (actor_id);
CREATE INDEX notifications_created ON notifications (created_at);

-- +goose Down

DELETE FROM notifications WHERE document_id IS NULL;
CREATE TABLE notifications_old (
    id          INTEGER PRIMARY KEY,
    user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind        TEXT    NOT NULL CHECK (kind IN ('mention', 'change', 'flagged')),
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
DROP TABLE webhook_deliveries;
DROP TABLE webhooks;
