-- Custom emojis (decided 2026-12-11, v2.3.0). Forward-only.
--
--   * custom_emojis: images admins upload; `:name:` renders them in notes
--     (outside code), the public share page included. The uploaded bytes are
--     never stored: the image is decoded, scaled to fit 128x128 and
--     re-encoded as PNG into data/emojis/<file> (a random name per upload).
--   * name is [a-z0-9_+-]{1,32} (checked in Go), unique; it also serves the
--     list, which is ordered by name.

-- +goose Up

CREATE TABLE custom_emojis (
    id         INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL UNIQUE,
    file       TEXT    NOT NULL, -- relative to data/emojis/
    created_by INTEGER REFERENCES users (id) ON DELETE SET NULL, -- NULL = deleted user
    created_at INTEGER NOT NULL
) STRICT;

-- +goose Down

DROP TABLE custom_emojis;
