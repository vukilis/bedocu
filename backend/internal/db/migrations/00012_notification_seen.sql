-- Seen vs. read notifications (decided 2026-12-09). Forward-only.
--
-- seen_at: the user opened the notification panel after it arrived. The bell
-- shows how many are not seen yet and clears when the panel opens; read_at
-- (the note was opened) still marks each entry. The two are independent:
-- opening the note does not clear the badge (changed 2026-12-09; the UPDATE
-- below only seeded rows that existed when this migration ran).

-- +goose Up

ALTER TABLE notifications ADD COLUMN seen_at INTEGER;
UPDATE notifications SET seen_at = read_at WHERE read_at IS NOT NULL;
CREATE INDEX notifications_unseen ON notifications (user_id) WHERE seen_at IS NULL;

-- +goose Down

DROP INDEX notifications_unseen;
ALTER TABLE notifications DROP COLUMN seen_at;
