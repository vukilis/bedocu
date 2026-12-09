-- Silent notifications (decided 2026-12-09). Forward-only.
--
-- user_preferences.silent_notifications: NULL = server default
-- (defaults.silent_notifications). On means notifications are still recorded
-- and listed in the panel (with their unread dot), but the bell shows no
-- badge: GET /api/v1/me/notifications/unread answers unseen = 0. Changing the
-- preference marks everything seen, so what arrived while silent stays quiet.

-- +goose Up

ALTER TABLE user_preferences ADD COLUMN silent_notifications INTEGER CHECK (silent_notifications IN (0, 1));

-- +goose Down

ALTER TABLE user_preferences DROP COLUMN silent_notifications;
