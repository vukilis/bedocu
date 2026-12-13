-- Personal branding (decided 2026-12-13, v4.0.0); same as the SQLite
-- migration 00024_personal_branding.sql, see there.

-- +goose Up

ALTER TABLE user_preferences
    ADD COLUMN brand_name        TEXT COLLATE "C",
    ADD COLUMN brand_description TEXT COLLATE "C",
    ADD COLUMN brand_logo        TEXT COLLATE "C";

-- +goose Down

ALTER TABLE user_preferences
    DROP COLUMN brand_logo,
    DROP COLUMN brand_description,
    DROP COLUMN brand_name;
