package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	"soloist-hub/internal/bus"
	"soloist-hub/internal/clock"
	"soloist-hub/internal/store"
)

func dbFlag(fs *flag.FlagSet) *string {
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "share")
	}
	return fs.String("db", filepath.Join(dir, "soloist-hub", "hub.db"), "database path")
}

func withStore(path string, fn func(context.Context, *store.Store) error) error {
	ctx := context.Background()
	st, err := store.Open(ctx, path)
	if err != nil {
		return err
	}
	return errors.Join(fn(ctx, st), st.Close())
}

// runHistory implements: history [--limit 20]
func runHistory(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("history", flag.ContinueOnError)
	limit := fs.Int("limit", 20, "number of plays to show")
	db := dbFlag(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *limit < 1 {
		return errors.New("history: --limit must be at least 1")
	}
	return withStore(*db, func(ctx context.Context, st *store.Store) error {
		plays, err := st.History(ctx, store.HistoryQuery{Limit: *limit})
		if err != nil {
			return err
		}
		if len(plays) == 0 {
			_, err := fmt.Fprintln(w, "No plays recorded yet.")
			return err
		}
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "STARTED\tLISTENED\tRESULT\tTRACK")
		for _, p := range plays {
			_, _ = fmt.Fprintf(tw, "%s\t%s / %s\t%s\t%s\n",
				p.StartedAt.Local().Format("2006-01-02 15:04"), fmtDuration(p.ListenedMS),
				fmtDuration(p.Track.DurationMS), result(p), trackLabel(p.Track.Name, p.Track.Creators))
		}
		return tw.Flush()
	})
}

func result(p store.Play) string {
	switch {
	case p.Skipped:
		return "skipped"
	case p.Completed:
		return "completed"
	case p.Counted:
		return "played"
	default:
		return "partial"
	}
}

// runStats implements: stats top [--days 30] [--by track|artist] [--limit 10]
func runStats(w io.Writer, clk clock.Clock, args []string) error {
	if len(args) == 0 || args[0] != "top" {
		return errors.New("usage: soloist-hub stats top [--days 30] [--by track|artist] [--limit 10]")
	}
	fs := flag.NewFlagSet("stats top", flag.ContinueOnError)
	days := fs.Int("days", 30, "look back this many days")
	by := fs.String("by", "track", "rank by track or artist")
	limit := fs.Int("limit", 10, "number of entries to show")
	db := dbFlag(fs)
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *days < 1 || *limit < 1 {
		return errors.New("stats top: --days and --limit must be at least 1")
	}
	if *by != "track" && *by != "artist" {
		return fmt.Errorf("stats top: --by must be track or artist, not %q", *by)
	}
	return withStore(*db, func(ctx context.Context, st *store.Store) error {
		query := st.TopTracks
		if *by == "artist" {
			query = st.TopArtists
		}
		top, err := query(ctx, clk.Now().AddDate(0, 0, -*days), *limit)
		if err != nil {
			return err
		}
		if len(top) == 0 {
			_, err := fmt.Fprintf(w, "No plays in the last %d days.\n", *days)
			return err
		}
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintf(tw, "#\tPLAYS\tLISTENED\t%s\n", strings.ToUpper(*by))
		for i, e := range top {
			_, _ = fmt.Fprintf(tw, "%d\t%d\t%s\t%s\n", i+1, e.Plays, fmtDuration(e.ListenedMS), trackLabel(e.Name, e.Creators))
		}
		return tw.Flush()
	})
}

// runData implements: data export [--format csv|json] and data purge --yes
func runData(w io.Writer, args []string) error {
	const usage = "usage: soloist-hub data export [--format csv|json] | data purge --yes"
	if len(args) == 0 {
		return errors.New(usage)
	}
	fs := flag.NewFlagSet("data "+args[0], flag.ContinueOnError)
	db := dbFlag(fs)
	switch args[0] {
	case "export":
		format := fs.String("format", "csv", "csv or json")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		write := writeCSV
		switch *format {
		case "csv":
		case "json":
			write = writeJSON
		default:
			return fmt.Errorf("data export: --format must be csv or json, not %q", *format)
		}
		return withStore(*db, func(ctx context.Context, st *store.Store) error {
			plays, err := st.History(ctx, store.HistoryQuery{})
			if err != nil {
				return err
			}
			return write(w, plays)
		})
	case "purge":
		yes := fs.Bool("yes", false, "confirm deleting all listening history")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if !*yes {
			return errors.New("data purge deletes all listening history and can't be undone; re-run with --yes to confirm")
		}
		return withStore(*db, func(ctx context.Context, st *store.Store) error {
			n, err := st.PurgeHistory(ctx)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(w, "Deleted %d plays.\n", n)
			return err
		})
	default:
		return errors.New(usage)
	}
}

// exportRow is the stable export format, shared by CSV and JSON.
type exportRow struct {
	StartedAt  time.Time `json:"started_at"`
	EndedAt    time.Time `json:"ended_at"`
	TrackURI   string    `json:"track_uri"`
	EntityType string    `json:"entity_type"`
	Track      string    `json:"track"`
	Creators   []string  `json:"creators"`
	Album      string    `json:"album"`
	DurationMS int64     `json:"duration_ms"`
	ListenedMS int64     `json:"listened_ms"`
	Explicit   bool      `json:"explicit"`
	Counted    bool      `json:"counted"`
	Completed  bool      `json:"completed"`
	Skipped    bool      `json:"skipped"`
	Seeks      int       `json:"seeks"`
	Source     string    `json:"source"`
	ContextURI string    `json:"context_uri"`
	DeviceName string    `json:"device_name"`
}

func toExportRow(p store.Play) exportRow {
	return exportRow{
		StartedAt: p.StartedAt, EndedAt: p.EndedAt, TrackURI: p.Track.URI, EntityType: p.Track.EntityType,
		Track: p.Track.Name, Creators: creatorNames(p.Track.Creators), Album: p.Track.AlbumName,
		DurationMS: p.Track.DurationMS, ListenedMS: p.ListenedMS, Explicit: p.Track.Explicit,
		Counted: p.Counted, Completed: p.Completed, Skipped: p.Skipped, Seeks: p.Seeks,
		Source: p.Source, ContextURI: p.ContextURI, DeviceName: p.DeviceName,
	}
}

func writeJSON(w io.Writer, plays []store.Play) error {
	rows := make([]exportRow, 0, len(plays))
	for _, p := range plays {
		rows = append(rows, toExportRow(p))
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(rows)
}

func writeCSV(w io.Writer, plays []store.Play) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{
		"started_at", "ended_at", "track_uri", "entity_type", "track", "creators", "album",
		"duration_ms", "listened_ms", "explicit", "counted", "completed", "skipped", "seeks",
		"source", "context_uri", "device_name",
	})
	for _, p := range plays {
		r := toExportRow(p)
		_ = cw.Write([]string{
			r.StartedAt.Format(time.RFC3339), r.EndedAt.Format(time.RFC3339), csvText(r.TrackURI),
			csvText(r.EntityType), csvText(r.Track), csvText(strings.Join(r.Creators, "; ")), csvText(r.Album),
			strconv.FormatInt(r.DurationMS, 10), strconv.FormatInt(r.ListenedMS, 10),
			strconv.FormatBool(r.Explicit), strconv.FormatBool(r.Counted), strconv.FormatBool(r.Completed),
			strconv.FormatBool(r.Skipped), strconv.Itoa(r.Seeks), csvText(r.Source),
			csvText(r.ContextURI), csvText(r.DeviceName),
		})
	}
	cw.Flush()
	return cw.Error()
}

// csvText stops spreadsheets from running third-party text as a formula.
func csvText(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func creatorNames(creators []bus.Creator) []string {
	names := make([]string, 0, len(creators))
	for _, c := range creators {
		names = append(names, c.Name)
	}
	return names
}

// trackLabel renders "Name — Artist, Artist" without control characters, so
// third-party metadata can't inject terminal escapes.
func trackLabel(name string, creators []bus.Creator) string {
	if len(creators) > 0 {
		name += " — " + strings.Join(creatorNames(creators), ", ")
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
}
