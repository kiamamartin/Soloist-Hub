-- Client certificates (M6). Times are Unix milliseconds, UTC; 0 = never.
-- A certificate counts only while its fingerprint is listed and not revoked.
CREATE TABLE client_certs (
    id          INTEGER PRIMARY KEY,
    name        TEXT NOT NULL,
    fingerprint BLOB NOT NULL UNIQUE, -- SHA-256 of the certificate
    created_at  INTEGER NOT NULL,
    not_after   INTEGER NOT NULL,
    revoked_at  INTEGER NOT NULL DEFAULT 0
) STRICT;
