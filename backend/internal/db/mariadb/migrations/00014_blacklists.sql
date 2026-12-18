-- Blacklists (v5.1.0, decided 2026-12-18); same as the SQLite migration
-- 00034_blacklists.sql, see there. notifications.kind's column CHECK is
-- replaced by redefining the column (MariaDB names a column constraint
-- after its column and drops it with the column definition).

-- +goose Up

CREATE TABLE blacklist_rules (
    id         BIGINT       NOT NULL AUTO_INCREMENT PRIMARY KEY,
    kind       VARCHAR(16)  NOT NULL CHECK (kind IN ('email', 'username', 'ip', 'content')),
    pattern    VARCHAR(512) NOT NULL,
    is_regex   BOOLEAN      NOT NULL DEFAULT 0,
    action     VARCHAR(16)  NOT NULL CHECK (action IN ('block', 'reject', 'flag')),
    note       VARCHAR(512) NOT NULL DEFAULT '',
    created_by BIGINT       NULL,
    created_at BIGINT       NOT NULL,
    updated_at BIGINT       NOT NULL,
    KEY blacklist_rules_created_by (created_by),
    CONSTRAINT blacklist_rules_created_by_fk FOREIGN KEY (created_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE blacklist_flags (
    id          BIGINT       NOT NULL AUTO_INCREMENT PRIMARY KEY,
    document_id BIGINT       NOT NULL,
    rule_id     BIGINT       NULL,
    user_id     BIGINT       NULL,
    match_text  VARCHAR(255) NOT NULL,
    created_at  BIGINT       NOT NULL,
    resolved_at BIGINT       NULL,
    resolved_by BIGINT       NULL,
    KEY blacklist_flags_status (resolved_at, id),
    KEY blacklist_flags_document (document_id, rule_id),
    KEY blacklist_flags_rule (rule_id),
    KEY blacklist_flags_user (user_id),
    KEY blacklist_flags_resolved_by (resolved_by),
    CONSTRAINT blacklist_flags_document_fk FOREIGN KEY (document_id) REFERENCES documents (id) ON DELETE CASCADE,
    CONSTRAINT blacklist_flags_rule_fk FOREIGN KEY (rule_id) REFERENCES blacklist_rules (id) ON DELETE SET NULL,
    CONSTRAINT blacklist_flags_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT blacklist_flags_resolved_by_fk FOREIGN KEY (resolved_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

ALTER TABLE notifications MODIFY kind VARCHAR(16) NOT NULL CHECK (kind IN ('mention', 'change', 'flagged'));

-- +goose Down

DELETE FROM notifications WHERE kind = 'flagged';
ALTER TABLE notifications MODIFY kind VARCHAR(16) NOT NULL CHECK (kind IN ('mention', 'change'));
DROP TABLE blacklist_flags;
DROP TABLE blacklist_rules;
