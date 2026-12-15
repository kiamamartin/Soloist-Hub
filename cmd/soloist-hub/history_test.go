package main

import (
	"encoding/csv"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"soloist-hub/internal/bus"
	"soloist-hub/internal/clock"
	"soloist-hub/internal/store"
)

func seedDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hub.db")
	s, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	started := time.UnixMilli(1_700_000_000_000)
	err = s.RecordPlay(t.Context(), store.Play{
		Track: bus.Track{
			URI: "spotify:track:a", Name: "=Evil\x1b[31m", DurationMS: 125_000,
			Creators: []bus.Creator{{URI: "spotify:artist:x", Name: "Example Artist"}},
		},
		StartedAt: started, EndedAt: started.Add(time.Minute), ListenedMS: 60_000, Counted: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestHistoryAndStatsOutput(t *testing.T) {
	db := seedDB(t)
	clk := clock.NewFake(time.UnixMilli(1_700_000_000_000).Add(time.Hour))
	var history, tracks, artists strings.Builder
	if err := runHistory(&history, []string{"--db", db}); err != nil {
		t.Fatal(err)
	}
	if err := runStats(&tracks, clk, []string{"top", "--db", db}); err != nil {
		t.Fatal(err)
	}
	if err := runStats(&artists, clk, []string{"top", "--by", "artist", "--db", db}); err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{"history": history.String(), "tracks": tracks.String(), "artists": artists.String()} {
		if !strings.Contains(out, "Example Artist") || !strings.Contains(out, "01:00") {
			t.Errorf("%s output = %q", name, out)
		}
		if strings.Contains(out, "\x1b") {
			t.Errorf("%s output contains a terminal escape: %q", name, out)
		}
	}
}

func TestDataExport(t *testing.T) {
	db := seedDB(t)
	var out strings.Builder
	if err := runData(&out, []string{"export", "--db", db}); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(out.String())).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows = %v, err %v", rows, err)
	}
	if rows[0][4] != "track" || !strings.HasPrefix(rows[1][4], "'=") {
		t.Fatalf("formula not neutralised: %q", rows[1][4])
	}

	out.Reset()
	if err := runData(&out, []string{"export", "--format", "json", "--db", db}); err != nil {
		t.Fatal(err)
	}
	var got []exportRow
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Track != "=Evil\x1b[31m" || got[0].ListenedMS != 60_000 {
		t.Fatalf("json export = %+v", got)
	}
}

func TestDataPurgeNeedsConfirmation(t *testing.T) {
	db := seedDB(t)
	var out strings.Builder
	if err := runData(&out, []string{"purge", "--db", db}); err == nil {
		t.Fatal("purge without --yes succeeded")
	}
	if err := runData(&out, []string{"purge", "--yes", "--db", db}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Deleted 1 plays") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestBadArguments(t *testing.T) {
	db := filepath.Join(t.TempDir(), "hub.db")
	for _, args := range [][]string{
		{"history", "--limit", "0", "--db", db},
		{"stats"},
		{"stats", "top", "--by", "album", "--db", db},
		{"stats", "top", "--days", "0", "--db", db},
		{"data"},
		{"data", "export", "--format", "xml", "--db", db},
		{"serve", "--ws", "192.168.1.10:9090", "--db", db},
		{"nope"},
	} {
		if err := run(args); err == nil {
			t.Errorf("run(%v) succeeded", args)
		}
	}
}

func TestLockFileExcludesSecondHub(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.db.lock")
	unlock, err := lockFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockFile(path); err == nil {
		t.Fatal("second lock succeeded")
	}
	unlock()
	again, err := lockFile(path)
	if err != nil {
		t.Fatalf("lock after unlock: %v", err)
	}
	again()
}
