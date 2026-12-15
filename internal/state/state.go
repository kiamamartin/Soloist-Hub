package state

import (
	"context"
	"errors"
	"sync"
	"time"

	"soloist-hub/internal/bus"
	"soloist-hub/internal/clock"
)

// Snapshot is a copy-on-read view of the materialised "now" model.
// PositionMS is interpolated to the store clock's now.
type Snapshot struct {
	Connected  bool
	Auth       *bus.AuthState
	Playback   *bus.Playback
	Queue      bus.Queue
	PositionMS int64
	Playing    bool
	UpdatedAt  time.Time
}

// Store holds the latest Soloist snapshot, patched by bus events. The Run
// goroutine is the only writer (one owner per mutable resource); Snapshot
// is safe for concurrent readers. Time comes from the injected clock —
// never time.Now directly (AGENTS.md conventions).
type Store struct {
	clock clock.Clock

	mu        sync.RWMutex
	sub       *bus.Subscription
	connected bool
	auth      *bus.AuthState
	playback  *bus.Playback
	queue     bus.Queue
	updated   time.Time
}

// New returns a Store using clk (clock.Real{} when nil).
func New(clk clock.Clock) *Store {
	if clk == nil {
		clk = clock.Real{}
	}
	return &Store{clock: clk}
}

// Attach subscribes the store to b. Call it before starting Run so no
// early event (e.g. the connect greeting) can be published before the
// subscription exists.
func (s *Store) Attach(b *bus.Bus) {
	s.sub = b.Subscribe(bus.SubscribeOptions{Buffer: 64, OnFull: bus.Drop})
}

// Run applies events from the attached subscription until ctx is cancelled.
// It is the store's single writer goroutine.
func (s *Store) Run(ctx context.Context) error {
	if s.sub == nil {
		return errors.New("state: Run without Attach")
	}
	sub := s.sub
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ev, ok := <-sub.C:
			if !ok {
				return nil
			}
			s.Apply(ev)
		}
	}
}

// Apply folds one bus event into the snapshot. Called only by Run (and by
// tests); all other goroutines use Snapshot.
func (s *Store) Apply(ev bus.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !ev.At.IsZero() {
		s.updated = ev.At
	} else {
		s.updated = s.clock.Now()
	}
	switch ev.Kind {
	case bus.KindUpstreamUp:
		s.connected = true
	case bus.KindUpstreamDown:
		s.connected = false
	case bus.KindAuthState, bus.KindDeviceChanged:
		if ev.Auth != nil {
			a := *ev.Auth
			s.auth = &a
		}
	case bus.KindPlaybackState, bus.KindTrackChanged, bus.KindContextChanged, bus.KindOptionsChanged:
		if ev.Playback != nil {
			s.playback = clonePlayback(ev.Playback)
		}
	case bus.KindQueueChanged:
		if ev.Queue != nil {
			s.queue = cloneQueue(*ev.Queue)
		}
	case bus.KindVolumeChanged:
		if s.playback != nil {
			s.playback.Volume = ev.Volume
		}
	case bus.KindCommandResult, bus.KindError:
		// No snapshot change: Soloist confirms effects via state events.
	}
}

// Snapshot returns an interpolated copy of the current model.
func (s *Store) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	snap := Snapshot{
		Connected: s.connected,
		Queue:     cloneQueue(s.queue),
		UpdatedAt: s.updated,
	}
	if s.auth != nil {
		a := *s.auth
		snap.Auth = &a
	}
	if s.playback != nil {
		snap.Playback = clonePlayback(s.playback)
		snap.Playing = s.playback.Status == "playing"
		var dur int64
		if s.playback.Item != nil {
			dur = s.playback.Item.DurationMS
		}
		snap.PositionMS = Interpolate(s.playback.Position, dur, s.clock.Now())
	}
	return snap
}

// Interpolate computes pos = position_ms + (now − timestamp_ms) × speed,
// clamped to [0, durationMS] (upper clamp only when durationMS > 0).
func Interpolate(pos bus.Position, durationMS int64, now time.Time) int64 {
	elapsed := now.Sub(time.UnixMilli(pos.TimestampMS).UTC()).Milliseconds()
	v := pos.PositionMS + int64(float64(elapsed)*pos.Speed)
	if v < 0 {
		return 0
	}
	if durationMS > 0 && v > durationMS {
		return durationMS
	}
	return v
}

func clonePlayback(pb *bus.Playback) *bus.Playback {
	if pb == nil {
		return nil
	}
	out := *pb
	out.Item = cloneTrack(pb.Item)
	out.Context = cloneTrack(pb.Context)
	out.Available = append([]string(nil), pb.Available...)
	return &out
}

func cloneTrack(t *bus.Track) *bus.Track {
	if t == nil {
		return nil
	}
	out := *t
	out.Covers = append([]bus.Cover(nil), t.Covers...)
	out.Creators = append([]bus.Creator(nil), t.Creators...)
	return &out
}

func cloneQueue(q bus.Queue) bus.Queue {
	out := bus.Queue{
		Previous: cloneEntries(q.Previous),
		Upcoming: cloneEntries(q.Upcoming),
	}
	return out
}

func cloneEntries(entries []bus.QueueEntry) []bus.QueueEntry {
	if entries == nil {
		return nil
	}
	out := make([]bus.QueueEntry, len(entries))
	for i, e := range entries {
		out[i] = bus.QueueEntry{UID: e.UID, Source: e.Source, Item: cloneTrack(e.Item)}
	}
	return out
}
