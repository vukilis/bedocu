-- Public read-only links (Phase 9). Forward-only.
--
--   * token: 32 random bytes, base64url (43 chars). Stored in clear so the
--     people allowed to manage the link can copy it again; it grants read
--     access to one document only.
--   * A link works while revoked_at IS NULL, expires_at is NULL or in the
--     future, and the document is active (not archived). Archiving a
--     document revokes its links (a restore does not bring them back);
--     deleting it removes them (ON DELETE CASCADE).
--   * Expired links are swept periodically: revoked_at is set to expires_at
--     and the expiry is audit-logged once.
--   * created_by NULL = deleted user.

-- +goose Up

CREATE TABLE document_shares (
    id          INTEGER PRIMARY KEY,
    document_id INTEGER NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    token       TEXT    NOT NULL UNIQUE,
    created_by  INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at  INTEGER NOT NULL,
    expires_at  INTEGER,  -- NULL = never
    revoked_at  INTEGER   -- NULL = not revoked
) STRICT;

CREATE INDEX document_shares_document_id ON document_shares (document_id, created_at);
-- Admin list of live links (newest first) and the expiry sweep.
CREATE INDEX document_shares_live ON document_shares (created_at, id) WHERE revoked_at IS NULL;
CREATE INDEX document_shares_expires_at ON document_shares (expires_at) WHERE revoked_at IS NULL AND expires_at IS NOT NULL;

-- +goose Down

DROP TABLE document_shares;
