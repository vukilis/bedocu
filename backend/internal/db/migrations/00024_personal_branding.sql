-- Personal branding (decided 2026-12-13, v4.0.0). Forward-only.
--
--   * user_preferences: brand_name, brand_description and brand_logo (a
--     file name in <data>/branding) are the user's own branding, shown only
--     to them. NULL = the workspace's name, description or logo.

-- +goose Up

ALTER TABLE user_preferences ADD COLUMN brand_name TEXT;
ALTER TABLE user_preferences ADD COLUMN brand_description TEXT;
ALTER TABLE user_preferences ADD COLUMN brand_logo TEXT;

-- +goose Down

ALTER TABLE user_preferences DROP COLUMN brand_logo;
ALTER TABLE user_preferences DROP COLUMN brand_description;
ALTER TABLE user_preferences DROP COLUMN brand_name;
