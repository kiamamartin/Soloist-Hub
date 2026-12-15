package store

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"soloist-hub/internal/bus"
)

var start = time.UnixMilli(1_700_000_000_000).UTC()

func open(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func play(id string, offset time.Duration, listened int64, counted bool, artists ...string) Play {
	p := Play{
		Track: bus.Track{
			URI: "spotify:track:" + id, EntityType: "track", Name: id, AlbumName: "Album",
			AlbumURI: "spotify:album:x", DurationMS: 200_000, Explicit: true,
			Covers: []bus.Cover{{URL: "https://i.scdn.co/image/x", Size: "small"}},
		},
		StartedAt: start.Add(offset), EndedAt: start.Add(offset + time.Minute),
		ListenedMS: listened, Counted: counted, Skipped: !counted, Seeks: 2,
		Source: "context", ContextURI: "spotify:playlist:x", DeviceName: "scrubbed-device",
	}
	for _, a := range artists {
		p.Track.Creators = append(p.Track.Creators, bus.Creator{URI: "spotify:artist:" + a, Name: a})
	}
	return p
}

func record(t *testing.T, s *Store, plays ...Play) {
	t.Helper()
	for _, p := range plays {
		if err := s.RecordPlay(t.Context(), p); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHistoryRoundTripAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub dir?#", "hub.db") // needs URL escaping
	s := open(t, path)
	a, b := play("a", 0, 60_000, true, "X", "Y"), play("b", time.Hour, 5_000, false, "X")
	record(t, s, a, b, a) // the second a is a retry
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s = open(t, path) // migrations must not run twice
	got, err := s.History(t.Context(), HistoryQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []Play{b, a}; !reflect.DeepEqual(got, want) {
		t.Fatalf("history:\n got %+v\nwant %+v", got, want)
	}
	if got, _ := s.History(t.Context(), HistoryQuery{Limit: 1}); len(got) != 1 {
		t.Fatalf("limit 1 returned %d plays", len(got))
	}
}

func TestFilesArePrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s := open(t, filepath.Join(dir, "hub.db"))
	record(t, s, play("a", 0, 60_000, true))
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v, err %v", fi.Mode(), err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "hub.db*"))
	if len(files) < 2 {
		t.Fatalf("files = %v, want the database and its WAL", files)
	}
	for _, f := range files {
		if fi, err := os.Stat(f); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v, err %v", filepath.Base(f), fi.Mode(), err)
		}
	}
}

func TestTop(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "hub.db"))
	record(t, s,
		play("old", -48*time.Hour, 60_000, true, "Z"),
		play("a", 0, 60_000, true, "X", "Y"),
		play("a", time.Hour, 70_000, true, "X", "Y"),
		play("b", 2*time.Hour, 190_000, true, "X"),
		play("c", 3*time.Hour, 5_000, false, "X"), // skipped: not ranked
		play("d", 4*time.Hour, 40_000, true),      // podcasts can have no creators
	)
	tracks, err := s.TopTracks(t.Context(), start, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 3 || tracks[0].Name != "a" || tracks[0].Plays != 2 ||
		tracks[0].ListenedMS != 130_000 || len(tracks[0].Creators) != 2 {
		t.Fatalf("top tracks = %+v", tracks)
	}
	artists, err := s.TopArtists(t.Context(), start, 10)
	if err != nil {
		t.Fatal(err)
	}
	if want := []TopEntry{
		{URI: "spotify:artist:X", Name: "X", Plays: 3, ListenedMS: 320_000},
		{URI: "spotify:artist:Y", Name: "Y", Plays: 2, ListenedMS: 130_000},
	}; !reflect.DeepEqual(artists, want) {
		t.Fatalf("top artists = %+v, want %+v", artists, want)
	}
	albums, err := s.TopAlbums(t.Context(), start, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(albums) != 1 || albums[0].Name != "Album" || albums[0].Plays != 4 || len(albums[0].Covers) != 1 {
		t.Fatalf("top albums = %+v", albums)
	}
}

func TestHistoryFilters(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "hub.db"))
	record(t, s, play("Alpha", 0, 60_000, true, "Xeno"), play("Beta", time.Hour, 5_000, false, "Yara"), play("50%", 2*time.Hour, 60_000, true))
	for _, tc := range []struct {
		q    HistoryQuery
		want string
	}{
		{HistoryQuery{}, "50%,Beta,Alpha"},
		{HistoryQuery{Text: "alPH"}, "Alpha"},
		{HistoryQuery{Text: "yar"}, "Beta"},
		{HistoryQuery{Text: "%"}, "50%"},           // not a wildcard
		{HistoryQuery{Text: "spotify:artist"}, ""}, // names only
		{HistoryQuery{Skipped: true}, "Beta"},
		{HistoryQuery{Before: start.Add(time.Hour)}, "Alpha"},
		{HistoryQuery{Limit: 2}, "50%,Beta"},
	} {
		got, err := s.History(t.Context(), tc.q)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, p := range got {
			names = append(names, p.Track.Name)
		}
		if strings.Join(names, ",") != tc.want {
			t.Errorf("%+v: got %v, want %s", tc.q, names, tc.want)
		}
	}
}

func TestDailyFillsGapsInLocalTime(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "hub.db"))
	zone := time.FixedZone("", 3*3600)
	at := func(day, hour int) time.Duration { return time.Date(2026, 3, day, hour, 30, 0, 0, zone).Sub(start) }
	record(t, s,
		play("before", at(1, 23), 1, true),
		play("a", at(2, 0), 10, true), // still 1 March in UTC
		play("b", at(4, 23), 20, true),
		play("c", at(4, 1), 5, false))
	got, err := s.Daily(t.Context(), time.Date(2026, 3, 2, 22, 0, 0, 0, zone), time.Date(2026, 3, 4, 9, 0, 0, 0, zone))
	if err != nil {
		t.Fatal(err)
	}
	if want := []Day{{"2026-03-02", 10}, {"2026-03-03", 0}, {"2026-03-04", 25}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("daily = %+v, want %+v", got, want)
	}
}

func TestPurgeLeavesNothingBehind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.db")
	s := open(t, path)
	record(t, s, play("purgemarker", 0, 60_000, true, "X"))
	if err := s.SaveOpenPlay(t.Context(), []byte("purgemarker")); err != nil {
		t.Fatal(err)
	}
	if n, err := s.PurgeHistory(t.Context()); err != nil || n != 1 {
		t.Fatalf("purge = %d, %v", n, err)
	}
	if got, err := s.History(t.Context(), HistoryQuery{}); err != nil || len(got) != 0 {
		t.Fatalf("history after purge = %v, %v", got, err)
	}
	for _, f := range []string{path, path + "-wal"} {
		data, err := os.ReadFile(f)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "purgemarker") {
			t.Errorf("%s still contains purged data", filepath.Base(f))
		}
	}
}

func TestOpenPlayRoundTrip(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "hub.db"))
	for _, want := range []string{"", "one", "two", ""} {
		var data []byte
		if want != "" {
			data = []byte(want)
		}
		if err := s.SaveOpenPlay(t.Context(), data); err != nil {
			t.Fatal(err)
		}
		if got, err := s.LoadOpenPlay(t.Context()); err != nil || string(got) != want {
			t.Fatalf("open play = %q, %v; want %q", got, err, want)
		}
	}
}

func TestOpenRejectsNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.db")
	s := open(t, path)
	if _, err := s.db.ExecContext(t.Context(), "PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if s, err := Open(context.Background(), path); err == nil {
		_ = s.Close()
		t.Fatal("opened a database from a newer build")
	}
}
