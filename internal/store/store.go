// Package store is SQLite access (modernc.org/sqlite, WAL) with embedded
// migrations. See docs/architecture.md §3.5.
package store

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver

	"soloist-hub/internal/bus"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Play is one listening-history entry. Counted, Completed and Skipped are
// decided by the logger (docs/architecture.md §3.4).
type Play struct {
	Track      bus.Track
	StartedAt  time.Time
	EndedAt    time.Time
	ListenedMS int64
	Counted    bool
	Completed  bool
	Skipped    bool
	Seeks      int
	Source     string
	ContextURI string
	DeviceName string
}

// TopEntry is one row of a ranking.
type TopEntry struct {
	URI        string
	Name       string
	Creators   []bus.Creator // tracks only
	Covers     []bus.Cover   // tracks and albums
	Plays      int
	ListenedMS int64
}

// Store is the hub database. Safe for concurrent use.
type Store struct{ db *sql.DB }

// Open opens (creating if needed) the database at path and applies pending
// migrations. The directory is created 0700 and the file 0600.
func Open(ctx context.Context, path string) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("store: resolve path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		return nil, fmt.Errorf("store: create data dir: %w", err)
	}
	// Create the file ourselves so it is never briefly group/world readable;
	// SQLite gives the -wal and -shm files the same mode.
	f, err := os.OpenFile(abs, os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- operator-chosen path
	if err != nil {
		return nil, fmt.Errorf("store: create database: %w", err)
	}
	if err := errors.Join(f.Chmod(0o600), f.Close()); err != nil {
		return nil, fmt.Errorf("store: secure database file: %w", err)
	}

	dsn := url.URL{Scheme: "file", Path: abs, RawQuery: url.Values{
		"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", "foreign_keys(1)", "secure_delete(1)"},
		"_txlock": {"immediate"},
	}.Encode()}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, fmt.Errorf("store: open: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := migrate(ctx, db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func migrate(ctx context.Context, db *sql.DB) error {
	files, err := fs.Glob(migrations, "migrations/*.sql") // lexical order
	if err != nil {
		return fmt.Errorf("store: list migrations: %w", err)
	}
	return inTx(ctx, db, func(tx *sql.Tx) error {
		var applied int
		if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&applied); err != nil {
			return fmt.Errorf("store: read schema version: %w", err)
		}
		if applied > len(files) {
			return fmt.Errorf("store: database schema %d is newer than this build (%d)", applied, len(files))
		}
		for i, name := range files[applied:] {
			stmt, err := migrations.ReadFile(name)
			if err != nil {
				return fmt.Errorf("store: read %s: %w", name, err)
			}
			if _, err := tx.ExecContext(ctx, string(stmt)); err != nil {
				return fmt.Errorf("store: apply %s: %w", name, err)
			}
			// PRAGMA takes no bind parameters; the value is our own counter.
			if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", applied+i+1)); err != nil {
				return fmt.Errorf("store: set schema version: %w", err)
			}
		}
		return nil
	})
}

func inTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	if err := fn(tx); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit: %w", err)
	}
	return nil
}

// RecordPlay saves p and its track metadata. Recording the same track and
// start time again is a no-op, so retries cannot create duplicates.
func (s *Store) RecordPlay(ctx context.Context, p Play) error {
	creators, err := json.Marshal(p.Track.Creators)
	if err != nil {
		return fmt.Errorf("store: encode creators: %w", err)
	}
	covers, err := json.Marshal(p.Track.Covers)
	if err != nil {
		return fmt.Errorf("store: encode covers: %w", err)
	}
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		t := p.Track
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO tracks (uri, entity_type, name, album_uri, album_name, creators_json,
				cover_json, duration_ms, explicit, first_seen_at, last_seen_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (uri) DO UPDATE SET
				entity_type = excluded.entity_type, name = excluded.name,
				album_uri = excluded.album_uri, album_name = excluded.album_name,
				creators_json = excluded.creators_json, cover_json = excluded.cover_json,
				duration_ms = excluded.duration_ms, explicit = excluded.explicit,
				last_seen_at = excluded.last_seen_at`,
			t.URI, t.EntityType, t.Name, t.AlbumURI, t.AlbumName, string(creators), string(covers),
			t.DurationMS, t.Explicit, p.StartedAt.UnixMilli(), p.EndedAt.UnixMilli()); err != nil {
			return fmt.Errorf("store: save track: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO plays (track_uri, started_at, ended_at, listened_ms, counted, completed,
				skipped, seeks, source, context_uri, device_name)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (track_uri, started_at) DO NOTHING`,
			t.URI, p.StartedAt.UnixMilli(), p.EndedAt.UnixMilli(), p.ListenedMS, p.Counted,
			p.Completed, p.Skipped, p.Seeks, p.Source, p.ContextURI, p.DeviceName); err != nil {
			return fmt.Errorf("store: save play: %w", err)
		}
		return nil
	})
}

// HistoryQuery selects plays. The zero value selects all of them.
type HistoryQuery struct {
	Limit   int       // 0 means no limit
	Before  time.Time // only plays started earlier, for paging
	Text    string    // part of a track or creator name
	Skipped bool      // only skipped plays
}

// History returns the matching plays, newest first.
func (s *Store) History(ctx context.Context, q HistoryQuery) ([]Play, error) {
	limit, before, text := q.Limit, toMS(q.Before), strings.ToLower(q.Text)
	if limit <= 0 {
		limit = -1 // SQLite: no limit
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT t.uri, t.entity_type, t.name, t.album_uri, t.album_name, t.creators_json,
			t.cover_json, t.duration_ms, t.explicit, p.started_at, p.ended_at, p.listened_ms,
			p.counted, p.completed, p.skipped, p.seeks, p.source, p.context_uri, p.device_name
		FROM plays p JOIN tracks t ON t.uri = p.track_uri
		WHERE (? = 0 OR p.started_at < ?) AND (NOT ? OR p.skipped)
			AND (? = '' OR instr(lower(t.name), ?) OR EXISTS (
				SELECT 1 FROM json_each(t.creators_json) c WHERE instr(lower(c.value ->> 'Name'), ?)))
		ORDER BY p.started_at DESC, p.id DESC LIMIT ?`,
		before, before, q.Skipped, text, text, text, limit)
	if err != nil {
		return nil, fmt.Errorf("store: query history: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Play
	for rows.Next() {
		var p Play
		var creators, covers []byte
		var started, ended int64
		t := &p.Track
		if err := rows.Scan(&t.URI, &t.EntityType, &t.Name, &t.AlbumURI, &t.AlbumName, &creators,
			&covers, &t.DurationMS, &t.Explicit, &started, &ended, &p.ListenedMS, &p.Counted,
			&p.Completed, &p.Skipped, &p.Seeks, &p.Source, &p.ContextURI, &p.DeviceName); err != nil {
			return nil, fmt.Errorf("store: scan play: %w", err)
		}
		if err := errors.Join(json.Unmarshal(creators, &t.Creators), json.Unmarshal(covers, &t.Covers)); err != nil {
			return nil, fmt.Errorf("store: decode track metadata: %w", err)
		}
		p.StartedAt, p.EndedAt = time.UnixMilli(started).UTC(), time.UnixMilli(ended).UTC()
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read history: %w", err)
	}
	return out, nil
}

// TopTracks ranks tracks by counted plays started at or after since.
func (s *Store) TopTracks(ctx context.Context, since time.Time, limit int) ([]TopEntry, error) {
	return s.top(ctx, `
		SELECT t.uri, t.name, t.creators_json, t.cover_json, count(*) AS n, sum(p.listened_ms) AS ms
		FROM plays p JOIN tracks t ON t.uri = p.track_uri
		WHERE p.counted AND p.started_at >= ?
		GROUP BY t.uri ORDER BY n DESC, ms DESC, t.uri LIMIT ?`, since, limit)
}

// TopArtists ranks creators by counted plays; a play counts for each creator.
func (s *Store) TopArtists(ctx context.Context, since time.Time, limit int) ([]TopEntry, error) {
	return s.top(ctx, `
		SELECT c.value ->> 'URI', c.value ->> 'Name', 'null', 'null', count(*) AS n, sum(p.listened_ms) AS ms
		FROM plays p JOIN tracks t ON t.uri = p.track_uri, json_each(t.creators_json) c
		WHERE p.counted AND p.started_at >= ? AND c.value ->> 'Name' IS NOT NULL
		GROUP BY c.value ->> 'URI' ORDER BY n DESC, ms DESC, c.value ->> 'URI' LIMIT ?`, since, limit)
}

// TopAlbums ranks albums by counted plays.
func (s *Store) TopAlbums(ctx context.Context, since time.Time, limit int) ([]TopEntry, error) {
	return s.top(ctx, `
		SELECT t.album_uri, t.album_name, 'null', t.cover_json, count(*) AS n, sum(p.listened_ms) AS ms
		FROM plays p JOIN tracks t ON t.uri = p.track_uri
		WHERE p.counted AND p.started_at >= ? AND t.album_uri != ''
		GROUP BY t.album_uri ORDER BY n DESC, ms DESC, t.album_uri LIMIT ?`, since, limit)
}

func (s *Store) top(ctx context.Context, query string, since time.Time, limit int) ([]TopEntry, error) {
	rows, err := s.db.QueryContext(ctx, query, since.UnixMilli(), limit)
	if err != nil {
		return nil, fmt.Errorf("store: query top: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []TopEntry
	for rows.Next() {
		var e TopEntry
		var creators, covers []byte
		if err := rows.Scan(&e.URI, &e.Name, &creators, &covers, &e.Plays, &e.ListenedMS); err != nil {
			return nil, fmt.Errorf("store: scan top: %w", err)
		}
		if err := errors.Join(json.Unmarshal(creators, &e.Creators), json.Unmarshal(covers, &e.Covers)); err != nil {
			return nil, fmt.Errorf("store: decode track metadata: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read top: %w", err)
	}
	return out, nil
}

// Summary totals the plays in a period.
type Summary struct {
	Plays      int
	Counted    int
	Completed  int
	Skipped    int
	ListenedMS int64
}

// Summarise totals plays started at or after since.
func (s *Store) Summarise(ctx context.Context, since time.Time) (Summary, error) {
	var out Summary
	err := s.db.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(counted), 0), coalesce(sum(completed), 0),
		coalesce(sum(skipped), 0), coalesce(sum(listened_ms), 0) FROM plays WHERE started_at >= ?`, since.UnixMilli()).
		Scan(&out.Plays, &out.Counted, &out.Completed, &out.Skipped, &out.ListenedMS)
	if err != nil {
		return Summary{}, fmt.Errorf("store: summarise: %w", err)
	}
	return out, nil
}

// Heatmap returns listened milliseconds by [weekday][hour] in loc, with
// Sunday first. A play counts towards the hour it started in.
func (s *Store) Heatmap(ctx context.Context, since time.Time, loc *time.Location) ([7][24]int64, error) {
	var out [7][24]int64
	err := s.eachPlay(ctx, since, func(started time.Time, listenedMS int64) {
		t := started.In(loc)
		out[t.Weekday()][t.Hour()] += listenedMS
	})
	return out, err
}

// Day is the listening on one calendar day.
type Day struct {
	Date       string // YYYY-MM-DD
	ListenedMS int64
}

// Daily returns one entry per calendar day from first to last in their time
// zone, silent days included. A play counts towards the day it started on.
func (s *Store) Daily(ctx context.Context, first, last time.Time) ([]Day, error) {
	y, m, d := first.Date()
	var out []Day
	index := map[string]int{}
	for i := 0; ; i++ {
		day := time.Date(y, m, d+i, 12, 0, 0, 0, first.Location()).Format(time.DateOnly)
		if day > last.Format(time.DateOnly) {
			break
		}
		index[day] = len(out)
		out = append(out, Day{Date: day})
	}
	err := s.eachPlay(ctx, time.Date(y, m, d, 0, 0, 0, 0, first.Location()), func(started time.Time, listenedMS int64) {
		if i, ok := index[started.In(first.Location()).Format(time.DateOnly)]; ok {
			out[i].ListenedMS += listenedMS
		}
	})
	return out, err
}

func (s *Store) eachPlay(ctx context.Context, since time.Time, fn func(started time.Time, listenedMS int64)) error {
	rows, err := s.db.QueryContext(ctx, "SELECT started_at, listened_ms FROM plays WHERE started_at >= ?", since.UnixMilli())
	if err != nil {
		return fmt.Errorf("store: query plays: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var started, listened int64
		if err := rows.Scan(&started, &listened); err != nil {
			return fmt.Errorf("store: scan play: %w", err)
		}
		fn(time.UnixMilli(started), listened)
	}
	return rows.Err()
}

// PurgeHistory irreversibly deletes all plays, tracks and the saved
// in-progress play, and returns how many plays were removed.
func (s *Store) PurgeHistory(ctx context.Context) (int64, error) {
	var n int64
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM plays")
		if err != nil {
			return fmt.Errorf("store: purge plays: %w", err)
		}
		if n, err = res.RowsAffected(); err != nil {
			return fmt.Errorf("store: purge plays: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM tracks"); err != nil {
			return fmt.Errorf("store: purge tracks: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM kv WHERE key = ?", openPlayKey); err != nil {
			return fmt.Errorf("store: purge open play: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	// Drop the old pages from the WAL too, not just the main file.
	if _, err := s.db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return n, fmt.Errorf("store: checkpoint after purge: %w", err)
	}
	return n, nil
}

const (
	openPlayKey     = "open_play"
	spotifyLoginKey = "spotify_login"
)

// SaveOpenPlay stores the logger's in-progress play; nil clears it.
func (s *Store) SaveOpenPlay(ctx context.Context, data []byte) error {
	return s.put(ctx, openPlayKey, data)
}

// LoadOpenPlay returns the saved in-progress play, or nil if there is none.
func (s *Store) LoadOpenPlay(ctx context.Context) ([]byte, error) { return s.get(ctx, openPlayKey) }

// SaveSpotifyLogin stores the Web API login, which the caller has encrypted;
// nil deletes it.
func (s *Store) SaveSpotifyLogin(ctx context.Context, data []byte) error {
	return s.put(ctx, spotifyLoginKey, data)
}

// LoadSpotifyLogin returns the encrypted Web API login, or nil.
func (s *Store) LoadSpotifyLogin(ctx context.Context) ([]byte, error) {
	return s.get(ctx, spotifyLoginKey)
}

func (s *Store) put(ctx context.Context, key string, data []byte) error {
	var err error
	if data == nil {
		_, err = s.db.ExecContext(ctx, "DELETE FROM kv WHERE key = ?", key)
	} else {
		_, err = s.db.ExecContext(ctx, `INSERT INTO kv (key, value) VALUES (?, ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, data)
	}
	if err != nil {
		return fmt.Errorf("store: save %s: %w", key, err)
	}
	return nil
}

func (s *Store) get(ctx context.Context, key string) ([]byte, error) {
	var data []byte
	err := s.db.QueryRowContext(ctx, "SELECT value FROM kv WHERE key = ?", key).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: load %s: %w", key, err)
	}
	return data, nil
}
