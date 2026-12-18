-- Blacklists (v5.1.0, decided 2026-12-18). Forward-only.
--
--   * blacklist_rules: kind email | username | ip (sign-up, action block)
--     or content (action reject | flag). pattern is plain text (email: an
--     address or a domain; username: exact; ip: an address or CIDR;
--     content: a substring) or, with is_regex, a Go RE2 regex matched
--     case-insensitively. Validated in Go; cached in memory.
--   * blacklist_flags: a save matched a content rule with action flag. One
--     open flag (resolved_at NULL) per document and rule, enforced in Go
--     under the single writer. rule_id / user_id go NULL when the rule or
--     user is deleted; match_text is the matched text (at most 64 runes).
--   * notifications.kind gains 'flagged' (admins are told about a flag).
--     SQLite cannot alter a CHECK constraint, so the table is rebuilt
--     (nothing references it).

-- +goose Up

CREATE TABLE blacklist_rules (
    id         INTEGER PRIMARY KEY,
    kind       TEXT    NOT NULL CHECK (kind IN ('email', 'username', 'ip', 'content')),
    pattern    TEXT    NOT NULL,
    is_regex   INTEGER NOT NULL DEFAULT 0 CHECK (is_regex IN (0, 1)),
    action     TEXT    NOT NULL CHECK (action IN ('block', 'reject', 'flag')),
    note       TEXT    NOT NULL DEFAULT '',
    created_by INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;
CREATE INDEX blacklist_rules_created_by ON blacklist_rules (created_by);

CREATE TABLE blacklist_flags (
    id          INTEGER PRIMARY KEY,
    document_id INTEGER NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    rule_id     INTEGER REFERENCES blacklist_rules (id) ON DELETE SET NULL,
    user_id     INTEGER REFERENCES users (id) ON DELETE SET NULL,
    match_text  TEXT    NOT NULL,
    created_at  INTEGER NOT NULL,
    resolved_at INTEGER,
    resolved_by INTEGER REFERENCES users (id) ON DELETE SET NULL
) STRICT;
-- The open / resolved lists (newest first) and the open-flag check per note.
CREATE INDEX blacklist_flags_status ON blacklist_flags (resolved_at, id);
CREATE INDEX blacklist_flags_document ON blacklist_flags (document_id, rule_id);
CREATE INDEX blacklist_flags_rule ON blacklist_flags (rule_id);
CREATE INDEX blacklist_flags_user ON blacklist_flags (user_id);
CREATE INDEX blacklist_flags_resolved_by ON blacklist_flags (resolved_by);

CREATE TABLE notifications_new (
    id          INTEGER PRIMARY KEY,
    user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind        TEXT    NOT NULL CHECK (kind IN ('mention', 'change', 'flagged')),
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

DELETE FROM notifications WHERE kind = 'flagged';
CREATE TABLE notifications_old (
    id          INTEGER PRIMARY KEY,
    user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind        TEXT    NOT NULL CHECK (kind IN ('mention', 'change')),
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
DROP TABLE blacklist_flags;
DROP TABLE blacklist_rules;
