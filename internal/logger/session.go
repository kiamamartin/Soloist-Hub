package logger

import (
	"time"

	"soloist-hub/internal/bus"
	"soloist-hub/internal/state"
	"soloist-hub/internal/store"
)

// Sessioniser rules (docs/architecture.md §3.4).
const (
	playThresholdMS = 30_000 // or half the track, whichever comes first
	endToleranceMS  = 5_000  // this close to the end (or start) counts as there
	seekToleranceMS = 2_000  // smaller position jumps are clock drift
	minListenedMS   = 1_000  // shorter blips are not recorded
)

// openPlay is the play in progress. It is persisted as JSON so a hub restart
// resumes the same play instead of logging it twice.
type openPlay struct {
	Track      bus.Track
	StartedAt  time.Time
	EndedAt    time.Time // last moment audio was heard
	ListenedMS int64
	Seeks      int
	Source     string
	ContextURI string
	DeviceName string
	Joined     bool // first seen mid-track, so never judged a skip

	// Anchor: the position was PosMS at At, advancing at Speed (0 = paused).
	At    time.Time
	PosMS int64
	Speed float64
	// Lost means observation stopped at At (upstream drop, hub restart,
	// system sleep); nothing is credited until the position is seen again.
	Lost bool
}

// advance moves the anchor to at and credits listened time. The credit is
// capped at the rest of the track, so a missed event can't inflate it.
func (o *openPlay) advance(at time.Time) {
	elapsed := at.Sub(o.At).Milliseconds()
	if o.Lost || elapsed <= 0 {
		return
	}
	if o.Speed > 0 {
		o.credit(elapsed)
		o.PosMS += int64(float64(elapsed) * o.Speed)
		if o.Track.DurationMS > 0 {
			o.PosMS = min(o.PosMS, o.Track.DurationMS)
		}
	}
	o.At = at
}

// credit adds up to ms of listening following the anchor.
func (o *openPlay) credit(ms int64) {
	if o.Track.DurationMS > 0 {
		ms = min(ms, int64(float64(o.Track.DurationMS-o.PosMS)/o.Speed))
	}
	if ms > 0 {
		o.ListenedMS += ms
		o.EndedAt = o.At.Add(time.Duration(ms) * time.Millisecond)
	}
}

// observe folds in a reported position for the same track. It returns false
// if the track ended and started over (repeat), i.e. this play is finished.
func (o *openPlay) observe(at time.Time, posMS int64, speed float64) bool {
	elapsed := at.Sub(o.At).Milliseconds()
	// Where playback would be by now, and how far past the end that is.
	expected := o.PosMS + int64(float64(elapsed)*o.Speed)
	overrun := expected - o.Track.DurationMS
	if o.Lost {
		expected = o.PosMS // it may not have kept playing
	}
	if o.Speed > 0 && o.Track.DurationMS > 0 && overrun >= -endToleranceMS &&
		posMS < expected-seekToleranceMS && posMS <= max(overrun, 0)+endToleranceMS {
		if !o.Lost {
			o.advance(at)
		}
		return false
	}

	if o.Lost {
		// The position is the only evidence of what played meanwhile.
		if moved := posMS - o.PosMS; moved > 0 && o.Speed > 0 {
			o.credit(min(int64(float64(moved)/o.Speed), elapsed))
		}
		o.Lost = false
	} else {
		wasSpeed := o.Speed
		o.advance(at)
		switch diff := posMS - o.PosMS; {
		case max(diff, -diff) > seekToleranceMS:
			o.Seeks++
		case wasSpeed > 0:
			o.ListenedMS = max(0, o.ListenedMS+int64(float64(diff)/wasSpeed))
		}
	}
	o.At, o.PosMS, o.Speed = at, posMS, speed
	return true
}

// finish classifies the play. replaced means another track took over while
// this one was being observed. It returns false for blips too short to log.
func (o *openPlay) finish(replaced bool) (store.Play, bool) {
	dur := o.Track.DurationMS
	p := store.Play{
		Track: o.Track, StartedAt: o.StartedAt, EndedAt: o.EndedAt, ListenedMS: o.ListenedMS,
		Seeks: o.Seeks, Source: o.Source, ContextURI: o.ContextURI, DeviceName: o.DeviceName,
		Counted:   o.ListenedMS >= playThresholdMS || (dur > 0 && o.ListenedMS*2 >= dur),
		Completed: dur > 0 && dur-o.PosMS <= endToleranceMS,
	}
	p.Skipped = replaced && !o.Joined && !p.Counted && !p.Completed
	return p, o.ListenedMS >= minListenedMS
}

// sessioniser turns bus events into plays. Pure: time comes from events.
type sessioniser struct {
	open   *openPlay
	device string
	// The last two queue snapshots: a starting track has usually already
	// left the newest one.
	queues [2][]bus.QueueEntry
}

// apply folds in ev and returns the play it finished, if any.
func (s *sessioniser) apply(ev bus.Event) (store.Play, bool) {
	switch ev.Kind {
	case bus.KindQueueChanged:
		if ev.Queue != nil {
			s.queues = [2][]bus.QueueEntry{ev.Queue.Upcoming, s.queues[0]}
		}
	case bus.KindUpstreamDown:
		s.interrupt(ev.At)
	}
	if ev.Auth != nil {
		s.device = ev.Auth.DeviceName
	}
	if ev.Playback != nil {
		return s.playback(ev.At, ev.Playback)
	}
	return store.Play{}, false
}

// interrupt marks the open play as unobserved from at on.
func (s *sessioniser) interrupt(at time.Time) {
	if s.open != nil {
		s.open.advance(at)
		s.open.Lost = true
	}
}

func (s *sessioniser) playback(at time.Time, pb *bus.Playback) (done store.Play, ok bool) {
	var track bus.Track
	if pb.Item != nil {
		track = *pb.Item
	}
	// Audio only comes out of this device while it is the active one.
	var speed float64
	if pb.IsActive && pb.Status == "playing" {
		speed = pb.Position.Speed
	}
	pos := state.Interpolate(pb.Position, track.DurationMS, at)

	if o := s.open; o != nil {
		if o.Track.URI != track.URI {
			replaced := track.URI != "" && pb.IsActive && !o.Lost
			o.advance(at)
			done, ok = o.finish(replaced)
			s.open = nil
		} else if !o.observe(at, pos, speed) {
			done, ok = o.finish(false)
			s.open = nil
		}
	}
	if s.open == nil && track.URI != "" && speed > 0 {
		s.open = &openPlay{
			Track: track, StartedAt: at, EndedAt: at, Source: s.source(track.URI),
			DeviceName: s.device, Joined: pos > endToleranceMS, At: at, PosMS: pos, Speed: speed,
		}
		if pb.Context != nil {
			s.open.ContextURI = pb.Context.URI
		}
	}
	return done, ok
}

// source reports why a track is playing, or "" if it was never seen queued.
func (s *sessioniser) source(uri string) string {
	for _, q := range s.queues {
		for _, e := range q {
			if e.Item != nil && e.Item.URI == uri {
				return e.Source
			}
		}
	}
	return ""
}
