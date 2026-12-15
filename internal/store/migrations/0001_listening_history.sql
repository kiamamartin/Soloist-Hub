-- Listening history (M2). Times are Unix milliseconds, UTC.
CREATE TABLE tracks (
    uri           TEXT PRIMARY KEY,
    entity_type   TEXT NOT NULL,
    name          TEXT NOT NULL,
    album_uri     TEXT NOT NULL,
    album_name    TEXT NOT NULL,
    creators_json TEXT NOT NULL,
    cover_json    TEXT NOT NULL,
    duration_ms   INTEGER NOT NULL,
    explicit      INTEGER NOT NULL,
    first_seen_at INTEGER NOT NULL,
    last_seen_at  INTEGER NOT NULL
) STRICT;

CREATE TABLE plays (
    id          INTEGER PRIMARY KEY,
    track_uri   TEXT NOT NULL REFERENCES tracks (uri),
    started_at  INTEGER NOT NULL,
    ended_at    INTEGER NOT NULL,
    listened_ms INTEGER NOT NULL,
    counted     INTEGER NOT NULL, -- met the play threshold
    completed   INTEGER NOT NULL, -- reached the end of the track
    skipped     INTEGER NOT NULL, -- track changed before the threshold
    seeks       INTEGER NOT NULL,
    source      TEXT NOT NULL,    -- context | queue | autoplay | '' (unknown)
    context_uri TEXT NOT NULL,
    device_name TEXT NOT NULL,
    UNIQUE (track_uri, started_at)
) STRICT;

CREATE INDEX plays_started_at ON plays (started_at);

CREATE TABLE kv (
    key   TEXT PRIMARY KEY,
    value BLOB NOT NULL
) STRICT;
