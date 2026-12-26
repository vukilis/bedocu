-- Webhooks (v9.0.0, decided 2026-12-25); same as the SQLite migration
-- 00047_webhooks.sql, see there.

-- +goose Up

CREATE TABLE webhooks (
    id              BIGINT        NOT NULL AUTO_INCREMENT PRIMARY KEY,
    user_id         BIGINT        NULL,
    name            VARCHAR(64)   NOT NULL,
    url             VARCHAR(2048) NOT NULL,
    secret          VARCHAR(255)  NOT NULL,
    event_types     VARCHAR(2048) NOT NULL,
    project_id      BIGINT        NULL,
    project_limited BOOLEAN       NOT NULL DEFAULT 0,
    enabled         BOOLEAN       NOT NULL DEFAULT 1,
    failure_count   BIGINT        NOT NULL DEFAULT 0,
    disabled_reason VARCHAR(32)   NOT NULL DEFAULT '',
    created_by      BIGINT        NULL,
    created_at      BIGINT        NOT NULL,
    updated_at      BIGINT        NOT NULL,
    KEY webhooks_user (user_id, id),
    KEY webhooks_project (project_id),
    KEY webhooks_created_by (created_by),
    CONSTRAINT webhooks_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
    CONSTRAINT webhooks_project_fk FOREIGN KEY (project_id) REFERENCES projects (id) ON DELETE SET NULL,
    CONSTRAINT webhooks_created_by_fk FOREIGN KEY (created_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

CREATE TABLE webhook_deliveries (
    id               BIGINT       NOT NULL AUTO_INCREMENT PRIMARY KEY,
    webhook_id       BIGINT       NOT NULL,
    event_seq        BIGINT       NOT NULL,
    event_type       VARCHAR(64)  NOT NULL,
    payload          TEXT         NOT NULL,
    status           VARCHAR(16)  NOT NULL CHECK (status IN ('pending', 'ok', 'failed')),
    attempts         BIGINT       NOT NULL DEFAULT 0,
    next_attempt_at  BIGINT       NULL,
    last_status_code BIGINT       NULL,
    last_error       VARCHAR(255) NOT NULL DEFAULT '',
    created_at       BIGINT       NOT NULL,
    delivered_at     BIGINT       NULL,
    KEY webhook_deliveries_queue (status, webhook_id, next_attempt_at),
    KEY webhook_deliveries_webhook (webhook_id, id),
    KEY webhook_deliveries_created (created_at),
    CONSTRAINT webhook_deliveries_webhook_fk FOREIGN KEY (webhook_id) REFERENCES webhooks (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 /*M! COLLATE=utf8mb4_nopad_bin */;

ALTER TABLE notifications MODIFY kind VARCHAR(16) NOT NULL CHECK (kind IN ('mention', 'change', 'flagged', 'webhook_disabled'));
ALTER TABLE notifications MODIFY document_id BIGINT NULL;
ALTER TABLE notifications ADD COLUMN webhook_id BIGINT NULL;
ALTER TABLE notifications ADD KEY notifications_webhook (webhook_id);
ALTER TABLE notifications ADD CONSTRAINT notifications_webhook_fk FOREIGN KEY (webhook_id) REFERENCES webhooks (id) ON DELETE CASCADE;
ALTER TABLE notifications ADD CONSTRAINT notifications_one_subject CHECK ((document_id IS NULL) <> (webhook_id IS NULL));

-- +goose Down

DELETE FROM notifications WHERE document_id IS NULL;
ALTER TABLE notifications DROP CONSTRAINT notifications_one_subject;
ALTER TABLE notifications DROP FOREIGN KEY notifications_webhook_fk;
ALTER TABLE notifications DROP KEY notifications_webhook;
ALTER TABLE notifications DROP COLUMN webhook_id;
ALTER TABLE notifications MODIFY document_id BIGINT NOT NULL;
ALTER TABLE notifications MODIFY kind VARCHAR(16) NOT NULL CHECK (kind IN ('mention', 'change', 'flagged'));
DROP TABLE webhook_deliveries;
DROP TABLE webhooks;
