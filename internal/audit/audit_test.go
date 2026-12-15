package audit

import (
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"soloist-hub/internal/clock"
	"soloist-hub/internal/store"
)

func TestRepeatsCoalesceAndOldEntriesArePruned(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	clk := clock.NewFake(time.UnixMilli(1_700_000_000_000))
	l := New(st, clk, slog.New(slog.DiscardHandler))
	count := func() int {
		entries, err := st.Audit(t.Context(), 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		return len(entries)
	}

	poll, act := store.AuditEntry{Action: "state"}, store.AuditEntry{Action: "command", ArgsJSON: "shub_" + "secretsecret"}
	for range 5 {
		l.Write(t.Context(), poll, time.Hour)
		l.Write(t.Context(), act, 0)
	}
	if got := count(); got != 6 { // one read, five commands
		t.Fatalf("%d entries, want 6", got)
	}
	clk.Advance(time.Hour)
	l.Write(t.Context(), poll, time.Hour)
	if got := count(); got != 7 {
		t.Fatalf("%d entries after an hour, want 7", got)
	}
	entries, _ := st.Audit(t.Context(), 0, 2)
	if entries[1].ArgsJSON != "…redacted…" {
		t.Fatalf("args = %q", entries[1].ArgsJSON)
	}
	now := clk.Now()
	if err := st.Prune(t.Context(), now, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := count(); got != 1 {
		t.Fatalf("%d entries after pruning, want 1", got)
	}
}
