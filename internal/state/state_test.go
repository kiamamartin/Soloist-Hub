package state

import (
	"context"
	"testing"
	"time"

	"soloist-hub/internal/bus"
	"soloist-hub/internal/clock"
)

var base = time.UnixMilli(1_700_000_000_000).UTC()

func playback(status string, posMS int64, speed float64, uri string) *bus.Playback {
	return &bus.Playback{
		Status: status,
		Item: &bus.Track{
			URI: uri, Name: "Example Track", DurationMS: 200_000,
			Creators: []bus.Creator{{URI: "spotify:artist:x", Name: "Example Artist"}},
		},
		Position: bus.Position{PositionMS: posMS, TimestampMS: base.UnixMilli(), Speed: speed},
		Volume:   50,
	}
}

func TestInterpolate(t *testing.T) {
	tests := []struct {
		name string
		pos  bus.Position
		dur  int64
		now  time.Time
		want int64
	}{
		{"paused speed 0", bus.Position{PositionMS: 1_000, TimestampMS: base.UnixMilli(), Speed: 0}, 200_000, base.Add(time.Minute), 1_000},
		{"playing speed 1", bus.Position{PositionMS: 1_000, TimestampMS: base.UnixMilli(), Speed: 1}, 200_000, base.Add(30 * time.Second), 31_000},
		{"half speed", bus.Position{PositionMS: 0, TimestampMS: base.UnixMilli(), Speed: 0.5}, 200_000, base.Add(10 * time.Second), 5_000},
		{"clamped to duration", bus.Position{PositionMS: 199_000, TimestampMS: base.UnixMilli(), Speed: 1}, 200_000, base.Add(time.Hour), 200_000},
		{"clock before anchor clamps to 0", bus.Position{PositionMS: 100, TimestampMS: base.UnixMilli(), Speed: 1}, 200_000, base.Add(-time.Minute), 0},
		{"zero duration no upper clamp", bus.Position{PositionMS: 0, TimestampMS: base.UnixMilli(), Speed: 1}, 0, base.Add(2 * time.Hour), 7_200_000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Interpolate(tt.pos, tt.dur, tt.now); got != tt.want {
				t.Fatalf("Interpolate = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestSnapshotLifecycle(t *testing.T) {
	fc := clock.NewFake(base.Add(30 * time.Second))
	s := New(fc)

	snap := s.Snapshot()
	if snap.Connected || snap.Playback != nil || snap.PositionMS != 0 {
		t.Fatalf("empty snapshot = %+v", snap)
	}

	s.Apply(bus.Event{Kind: bus.KindUpstreamUp})
	s.Apply(bus.Event{Kind: bus.KindAuthState, Auth: &bus.AuthState{LoggedIn: true, IsActive: true, DeviceName: "dev"}})
	s.Apply(bus.Event{Kind: bus.KindPlaybackState, Playback: playback("playing", 10_000, 1, "spotify:track:a")})
	s.Apply(bus.Event{Kind: bus.KindQueueChanged, Queue: &bus.Queue{
		Upcoming: []bus.QueueEntry{{UID: "u1", Source: "queue", Item: &bus.Track{URI: "spotify:track:b", Name: "Next"}}},
	}})
	s.Apply(bus.Event{Kind: bus.KindVolumeChanged, Volume: 77})

	snap = s.Snapshot()
	if !snap.Connected || !snap.Playing {
		t.Fatalf("snapshot connected=%v playing=%v", snap.Connected, snap.Playing)
	}
	if snap.Auth == nil || snap.Auth.DeviceName != "dev" {
		t.Fatalf("auth = %+v", snap.Auth)
	}
	if snap.Playback.Volume != 77 {
		t.Fatalf("volume = %d, want 77", snap.Playback.Volume)
	}
	if snap.PositionMS != 40_000 { // 10s + 30s elapsed at speed 1
		t.Fatalf("PositionMS = %d, want 40000", snap.PositionMS)
	}
	if len(snap.Queue.Upcoming) != 1 || snap.Queue.Upcoming[0].Item.Name != "Next" {
		t.Fatalf("queue = %+v", snap.Queue)
	}

	// Returned snapshot is a copy: mutating it must not corrupt the store.
	snap.Playback.Item.Name = "mutated"
	snap.Queue.Upcoming[0].Item.Name = "mutated"
	if again := s.Snapshot(); again.Playback.Item.Name == "mutated" || again.Queue.Upcoming[0].Item.Name == "mutated" {
		t.Fatal("Snapshot leaked internal state")
	}

	s.Apply(bus.Event{Kind: bus.KindUpstreamDown})
	if s.Snapshot().Connected {
		t.Fatal("still connected after KindUpstreamDown")
	}
	// command_result / error events change nothing but must not panic.
	s.Apply(bus.Event{Kind: bus.KindCommandResult, Command: "pause"})
	s.Apply(bus.Event{Kind: bus.KindError, Message: "boom"})
}

func TestRunAppliesBusEvents(t *testing.T) {
	fc := clock.NewFake(base)
	s := New(fc)
	b := bus.New()
	defer b.Close()
	s.Attach(b)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = s.Run(ctx) }()

	if err := b.Publish(ctx, bus.Event{Kind: bus.KindPlaybackState, Playback: playback("paused", 5_000, 0, "spotify:track:a")}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if s.Snapshot().Playback != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("Run did not apply playback event")
}
