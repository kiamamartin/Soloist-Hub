package logger

import (
	"testing"
	"time"

	"soloist-hub/internal/bus"
	"soloist-hub/internal/store"
)

var t0 = time.Date(2026, 12, 15, 23, 58, 0, 0, time.UTC)

const trackMS = 200_000

// at builds an event the given number of seconds after t0.
func at(sec float64, ev bus.Event) bus.Event {
	ev.At = t0.Add(time.Duration(sec * float64(time.Second)))
	if ev.Playback != nil {
		ev.Playback.Position.TimestampMS = ev.At.UnixMilli()
	}
	return ev
}

func frame(uri, status string, posSec, speed float64) bus.Event {
	return bus.Event{Kind: bus.KindPlaybackState, Playback: &bus.Playback{
		Status: status, IsActive: true,
		Item:     &bus.Track{URI: uri, EntityType: "track", Name: uri, DurationMS: trackMS},
		Context:  &bus.Track{URI: "ctx"},
		Position: bus.Position{PositionMS: int64(posSec * 1000), Speed: speed},
	}}
}

func playing(uri string, posSec float64) bus.Event { return frame(uri, "playing", posSec, 1) }
func paused(uri string, posSec float64) bus.Event  { return frame(uri, "paused", posSec, 0) }

func inactive(ev bus.Event) bus.Event {
	ev.Playback.IsActive = false
	return ev
}

func withDuration(ms int64, ev bus.Event) bus.Event {
	ev.Playback.Item.DurationMS = ms
	return ev
}

func queued(uri, source string) bus.Event {
	return bus.Event{Kind: bus.KindQueueChanged, Queue: &bus.Queue{
		Upcoming: []bus.QueueEntry{{Source: source, Item: &bus.Track{URI: uri}}},
	}}
}

var down = bus.Event{Kind: bus.KindUpstreamDown}

func TestSessioniser(t *testing.T) {
	type want struct {
		uri                         string
		listenedSec                 float64
		counted, completed, skipped bool
		seeks                       int
		source                      string
	}
	tests := []struct {
		name   string
		events []bus.Event
		want   []want
	}{
		{
			"skip at 29 s",
			[]bus.Event{at(0, playing("a", 0)), at(29, playing("b", 0))},
			[]want{{uri: "a", listenedSec: 29, skipped: true}},
		},
		{
			"play at 31 s",
			[]bus.Event{at(0, playing("a", 0)), at(31, playing("b", 0))},
			[]want{{uri: "a", listenedSec: 31, counted: true}},
		},
		{
			"half of a short track counts",
			[]bus.Event{at(0, withDuration(40_000, playing("a", 0))), at(20, playing("b", 0))},
			[]want{{uri: "a", listenedSec: 20, counted: true}},
		},
		{
			"played to the end",
			[]bus.Event{at(0, playing("a", 0)), at(200, playing("b", 0))},
			[]want{{uri: "a", listenedSec: 200, counted: true, completed: true}},
		},
		{
			"late track change can't inflate listening",
			[]bus.Event{at(0, playing("a", 0)), at(9000, playing("b", 0))},
			[]want{{uri: "a", listenedSec: 200, counted: true, completed: true}},
		},
		{
			"pause across midnight is one play",
			[]bus.Event{
				at(0, playing("a", 0)), at(20, paused("a", 20)), at(30_000, playing("a", 20)),
				at(30_020, playing("b", 0)),
			},
			[]want{{uri: "a", listenedSec: 40, counted: true}},
		},
		{
			"seek back re-listens without splitting",
			[]bus.Event{at(0, playing("a", 0)), at(60, playing("a", 10)), at(80, playing("b", 0))},
			[]want{{uri: "a", listenedSec: 80, counted: true, seeks: 1}},
		},
		{
			"seek forward earns no listened time",
			[]bus.Event{at(0, playing("a", 0)), at(10, playing("a", 150)), at(20, playing("b", 0))},
			[]want{{uri: "a", listenedSec: 20, skipped: true, seeks: 1}},
		},
		{
			"seek to the last seconds is not a skip",
			[]bus.Event{at(0, playing("a", 0)), at(5, playing("a", 190)), at(15, playing("b", 0))},
			[]want{{uri: "a", listenedSec: 15, completed: true, seeks: 1}},
		},
		{
			"position drift corrects listened time",
			[]bus.Event{at(0, playing("a", 0)), at(60, playing("a", 59)), at(100, playing("b", 0))},
			[]want{{uri: "a", listenedSec: 99, counted: true}},
		},
		{
			"repeat one logs each round",
			[]bus.Event{at(0, playing("a", 0)), at(200, playing("a", 0)), at(240, playing("b", 0))},
			[]want{
				{uri: "a", listenedSec: 200, counted: true, completed: true},
				{uri: "a", listenedSec: 40, counted: true},
			},
		},
		{
			"duplicate snapshots change nothing",
			[]bus.Event{at(0, playing("a", 0)), at(0, playing("a", 0)), at(10, playing("a", 10)), at(40, playing("b", 0))},
			[]want{{uri: "a", listenedSec: 40, counted: true}},
		},
		{
			"paused track never started is not logged",
			[]bus.Event{at(0, paused("a", 50)), at(100, playing("b", 0)), at(140, paused("b", 40)), at(150, playing("c", 0))},
			[]want{{uri: "b", listenedSec: 40, counted: true}},
		},
		{
			"sub-second blip is not logged",
			[]bus.Event{at(0, playing("a", 0)), at(0.5, playing("b", 0))},
			nil,
		},
		{
			"source survives the queue moving on first",
			[]bus.Event{
				at(0, queued("a", "autoplay")), at(1, queued("z", "context")), at(1, playing("a", 0)),
				at(41, playing("b", 0)),
			},
			[]want{{uri: "a", listenedSec: 40, counted: true, source: "autoplay"}},
		},
		{
			"upstream drop mid-track credits what the position proves",
			[]bus.Event{at(0, playing("a", 0)), at(10, down), at(30, playing("a", 30)), at(50, playing("b", 0))},
			[]want{{uri: "a", listenedSec: 50, counted: true}},
		},
		{
			"upstream drop with the daemon stopped credits nothing",
			[]bus.Event{at(0, playing("a", 0)), at(10, down), at(500, paused("a", 10)), at(510, playing("b", 0))},
			[]want{{uri: "a", listenedSec: 10, skipped: true}},
		},
		{
			"track changed during a drop is not a skip",
			[]bus.Event{at(0, playing("a", 0)), at(10, down), at(60, playing("b", 5))},
			[]want{{uri: "a", listenedSec: 10}},
		},
		{
			"moving to another device stops the count",
			[]bus.Event{at(0, playing("a", 0)), at(10, inactive(playing("a", 10))), at(60, inactive(playing("b", 0)))},
			[]want{{uri: "a", listenedSec: 10}},
		},
		{
			"podcast at 2x counts wall-clock time",
			[]bus.Event{
				at(0, withDuration(3_600_000, frame("ep", "playing", 0, 2))),
				at(600, withDuration(3_600_000, paused("ep", 1200))), at(700, playing("b", 0)),
			},
			[]want{{uri: "ep", listenedSec: 600, counted: true}},
		},
		{
			"joining mid-track is not a skip",
			[]bus.Event{at(0, playing("a", 120)), at(20, playing("b", 0))},
			[]want{{uri: "a", listenedSec: 20}},
		},
		{
			"playback stopping is not a skip",
			[]bus.Event{at(0, playing("a", 0)), at(10, bus.Event{Kind: bus.KindPlaybackState, Playback: &bus.Playback{IsActive: true}})},
			[]want{{uri: "a", listenedSec: 10}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var s sessioniser
			var got []store.Play
			for _, ev := range tt.events {
				if p, ok := s.apply(ev); ok {
					got = append(got, p)
				}
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %d plays %+v, want %d", len(got), got, len(tt.want))
			}
			for i, w := range tt.want {
				p := got[i]
				g := want{p.Track.URI, float64(p.ListenedMS) / 1000, p.Counted, p.Completed, p.Skipped, p.Seeks, p.Source}
				if g != w {
					t.Errorf("play %d:\n got %+v\nwant %+v", i, g, w)
				}
				if p.ContextURI != "ctx" || p.EndedAt.Before(p.StartedAt) {
					t.Errorf("play %d: context %q, %v..%v", i, p.ContextURI, p.StartedAt, p.EndedAt)
				}
			}
		})
	}
}
