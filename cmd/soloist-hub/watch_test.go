package main

import (
	"strings"
	"testing"

	"soloist-hub/internal/bus"
	"soloist-hub/internal/state"
)

func TestRenderWatchPlaying(t *testing.T) {
	snap := state.Snapshot{
		Connected:  true,
		Playing:    true,
		PositionMS: 60_000,
		Playback: &bus.Playback{
			Status: "playing",
			Item: &bus.Track{
				Name: "Example Track", AlbumName: "Example Album", DurationMS: 125_000,
				Creators: []bus.Creator{{Name: "Example Artist"}},
			},
			Context: &bus.Track{Name: "Example Playlist"},
			Volume:  42,
			Options: bus.Options{Shuffle: true, Repeat: "off"},
		},
		Queue: bus.Queue{Upcoming: []bus.QueueEntry{
			{Item: &bus.Track{Name: "Next Song", Creators: []bus.Creator{{Name: "Next Artist"}}}},
		}},
	}
	var sb strings.Builder
	renderWatch(&sb, snap, false)
	out := sb.String()
	for _, want := range []string{"connected", "Example Track", "Example Artist", "01:00 / 02:05", "volume 42", "shuffle on", "Next Song"} {
		if !strings.Contains(out, want) {
			t.Fatalf("render missing %q:\n%s", want, out)
		}
	}
}

func TestRenderWatchEmpty(t *testing.T) {
	var sb strings.Builder
	renderWatch(&sb, state.Snapshot{}, false)
	if !strings.Contains(sb.String(), "Nothing playing") {
		t.Fatalf("empty render = %q", sb.String())
	}
}

func TestFmtDuration(t *testing.T) {
	cases := map[int64]string{-5: "00:00", 0: "00:00", 59_999: "00:59", 60_000: "01:00", 3_661_000: "61:01"}
	for in, want := range cases {
		if got := fmtDuration(in); got != want {
			t.Fatalf("fmtDuration(%d) = %s, want %s", in, got, want)
		}
	}
}
