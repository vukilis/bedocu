-- Blacklist rule hits (v6.0.0); same as the SQLite migration
-- 00036_blacklist_hits.sql, see there.

-- +goose Up

ALTER TABLE blacklist_rules ADD COLUMN hit_count BIGINT NOT NULL DEFAULT 0;
ALTER TABLE blacklist_rules ADD COLUMN last_hit_at BIGINT NULL;

-- +goose Down

ALTER TABLE blacklist_rules DROP COLUMN last_hit_at;
ALTER TABLE blacklist_rules DROP COLUMN hit_count;
