-- Authenticated gateway (M3). Times are Unix milliseconds, UTC; 0 = never.
-- Secrets are stored only as SHA-256 hashes of high-entropy values.
CREATE TABLE tokens (
    id           INTEGER PRIMARY KEY,
    name         TEXT NOT NULL,
    hash         BLOB NOT NULL UNIQUE,
    scopes       TEXT NOT NULL,    -- space separated
    created_at   INTEGER NOT NULL,
    last_used_at INTEGER NOT NULL DEFAULT 0,
    expires_at   INTEGER NOT NULL,
    revoked_at   INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE TABLE sessions (
    id           INTEGER PRIMARY KEY,
    token_id     INTEGER NOT NULL REFERENCES tokens (id),
    hash         BLOB NOT NULL UNIQUE,
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL,
    ua           TEXT NOT NULL,
    ip           TEXT NOT NULL
) STRICT;

-- Single use: redeeming a code deletes it and creates its token.
CREATE TABLE pairing_codes (
    hash       BLOB PRIMARY KEY,
    name       TEXT NOT NULL,
    scopes     TEXT NOT NULL,
    expires_at INTEGER NOT NULL
) STRICT;

CREATE TABLE audit_log (
    id         INTEGER PRIMARY KEY,
    at         INTEGER NOT NULL,
    actor      TEXT NOT NULL,
    actor_kind TEXT NOT NULL, -- token | session | cli | anonymous
    action     TEXT NOT NULL,
    target     TEXT NOT NULL,
    args_json  TEXT NOT NULL,
    result     TEXT NOT NULL,
    ip         TEXT NOT NULL
) STRICT;

CREATE INDEX audit_log_at ON audit_log (at);
