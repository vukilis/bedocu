-- Blacklist rule hits (v6.0.0, decided 2026-12-18). Forward-only.
--
--   * blacklist_rules.hit_count: how often the rule blocked a sign-up,
--     rejected a save or flagged a note; last_hit_at the last time (unix ms,
--     NULL = never). Bumped asynchronously in batches (internal/blacklist).

-- +goose Up

ALTER TABLE blacklist_rules ADD COLUMN hit_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE blacklist_rules ADD COLUMN last_hit_at INTEGER;

-- +goose Down

ALTER TABLE blacklist_rules DROP COLUMN last_hit_at;
ALTER TABLE blacklist_rules DROP COLUMN hit_count;
