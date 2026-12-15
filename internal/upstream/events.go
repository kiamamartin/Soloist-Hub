package upstream

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"soloist-hub/internal/bus"
	"soloist-hub/internal/state"
)

// Wire event types sent by Soloist. Unknown types are counted and logged,
// never fatal: Spotify may add fields and event kinds at any time
// (AGENTS.md: DisallowUnknownFields stays off).
const (
	wireAuthState       = "auth_state"
	wirePlaybackState   = "playback_state"
	wireTrackChanged    = "track_changed"
	wirePlaybackChanged = "playback_changed"
	wirePositionSync    = "position_sync"
	wireContextChanged  = "context_changed"
	wireOptionsChanged  = "options_changed"
	wireDeviceChanged   = "device_changed"
	wireQueueChanged    = "queue_changed"
	wireVolumeChanged   = "volume_changed"
	wireCommandResult   = "command_result"
	wireError           = "error"
)

// decodeFrame converts one raw Soloist frame into the bus events it implies.
// It returns nil events for unknown types (the caller counts those) and an
// error only for malformed frames of a known type.
func decodeFrame(data []byte, cur *connState, at int64) (kind string, events []bus.Event, err error) {
	var head struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return "", nil, fmt.Errorf("upstream: decode frame head: %w", err)
	}
	mk := func(k bus.Kind) bus.Event {
		return bus.Event{Kind: k, At: unixMilli(at)}
	}
	switch head.Type {
	case wireAuthState, wireDeviceChanged:
		// device_changed is auth_state without logged_in.
		w := struct {
			LoggedIn   bool   `json:"logged_in"`
			IsActive   bool   `json:"is_active"`
			DeviceName string `json:"device_name"`
		}{LoggedIn: cur.auth != nil && cur.auth.LoggedIn}
		if err := decode(data, &w); err != nil {
			return head.Type, nil, err
		}
		auth := &bus.AuthState{LoggedIn: w.LoggedIn, IsActive: w.IsActive, DeviceName: w.DeviceName}
		changed := cur.auth != nil && *cur.auth != *auth
		cur.auth = auth
		if head.Type == wireAuthState {
			ev := mk(bus.KindAuthState)
			ev.Auth = auth
			events = append(events, ev)
		}
		if changed || head.Type == wireDeviceChanged {
			ev := mk(bus.KindDeviceChanged)
			ev.Auth = auth
			if cur.playback != nil {
				ev.Playback = cur.patch(func(pb *bus.Playback) { pb.IsActive = auth.IsActive })
			}
			events = append(events, ev)
		}
	case wirePlaybackState:
		var w wirePlayback
		if err := decode(data, &w); err != nil {
			return head.Type, nil, err
		}
		pb := w.toBus()
		events = append(events, derivePlayback(cur.playback, pb, at)...)
		st := mk(bus.KindPlaybackState)
		st.Playback = pb
		events = append(events, st)
		cur.playback = pb
	case wireTrackChanged, wirePlaybackChanged, wirePositionSync, wireContextChanged, wireOptionsChanged:
		ev, err := cur.applyGranular(head.Type, data, at)
		if err != nil {
			return head.Type, nil, err
		}
		events = append(events, ev)
	case wireQueueChanged:
		var w wireQueue
		if err := decode(data, &w); err != nil {
			return head.Type, nil, err
		}
		ev := mk(bus.KindQueueChanged)
		ev.Queue = w.toBus()
		events = append(events, ev)
	case wireVolumeChanged:
		var w struct {
			Volume int `json:"volume"`
		}
		if err := decode(data, &w); err != nil {
			return head.Type, nil, err
		}
		ev := mk(bus.KindVolumeChanged)
		ev.Volume = w.Volume
		if cur.playback != nil {
			cur.patch(func(pb *bus.Playback) { pb.Volume = w.Volume })
		}
		events = append(events, ev)
	case wireCommandResult:
		var w struct {
			Command string `json:"command"`
		}
		if err := decode(data, &w); err != nil {
			return head.Type, nil, err
		}
		ev := mk(bus.KindCommandResult)
		ev.Command = w.Command
		events = append(events, ev)
	case wireError:
		var w struct {
			Message string `json:"message"`
		}
		if err := decode(data, &w); err != nil {
			return head.Type, nil, err
		}
		ev := mk(bus.KindError)
		ev.Message = w.Message
		events = append(events, ev)
	default:
		return head.Type, nil, nil
	}
	return head.Type, events, nil
}

// decode unmarshals one frame. Unknown fields are ignored on purpose.
func decode(data []byte, v any) error {
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("upstream: decode frame: %w", err)
	}
	return nil
}

// connState is what this connection has reported so far. Soloist sends a
// full playback_state only on connect, on request and on broad changes;
// everything else arrives as granular events that patch it.
type connState struct {
	playback *bus.Playback
	auth     *bus.AuthState
}

// patch applies fn to a copy of the current playback and stores it. Published
// events share the old value with other goroutines, so it is never mutated.
func (c *connState) patch(fn func(*bus.Playback)) *bus.Playback {
	var next bus.Playback
	if c.playback != nil {
		next = *c.playback
	} else if c.auth != nil {
		next.IsActive = c.auth.IsActive
	}
	fn(&next)
	c.playback = &next
	return c.playback
}

// applyGranular folds one granular event into the playback and returns the
// matching bus event, which always carries the full patched playback.
func (c *connState) applyGranular(wireType string, data []byte, at int64) (bus.Event, error) {
	var w struct {
		Item     *wireItem    `json:"item"`
		Context  *wireItem    `json:"context"`
		Status   string       `json:"status"`
		Position wirePosition `json:"position"`
		Options  wireOptions  `json:"options"`
	}
	if err := decode(data, &w); err != nil {
		return bus.Event{}, err
	}
	var kind bus.Kind
	pb := c.patch(func(pb *bus.Playback) {
		switch wireType {
		case wireTrackChanged:
			kind = bus.KindTrackChanged
			pb.Item = nil
			if w.Item != nil {
				pb.Item = w.Item.toBus()
			}
			// The old anchor belongs to the old track.
			pb.Position = bus.Position{TimestampMS: at, Speed: pb.Position.Speed}
		case wirePlaybackChanged:
			kind = bus.KindPlaybackChanged
			pb.Status = w.Status
			// Re-anchor here: the clock must stop on pause and restart on
			// resume even before the next position_sync.
			var dur int64
			if pb.Item != nil {
				dur = pb.Item.DurationMS
			}
			pb.Position.PositionMS = state.Interpolate(pb.Position, dur, unixMilli(at))
			pb.Position.TimestampMS = at
			if w.Status != "playing" {
				pb.Position.Speed = 0
			} else if pb.Position.Speed == 0 {
				pb.Position.Speed = cmp.Or(pb.Options.PlaybackSpeed, 1)
			}
		case wirePositionSync:
			kind = bus.KindPositionSync
			pb.Position = w.Position.toBus()
		case wireContextChanged:
			kind = bus.KindContextChanged
			pb.Context = nil
			if w.Context != nil {
				pb.Context = w.Context.toBus()
			}
		case wireOptionsChanged:
			kind = bus.KindOptionsChanged
			pb.Options = w.Options.toBus()
		}
	})
	return bus.Event{Kind: kind, At: unixMilli(at), Playback: pb}, nil
}

// derivePlayback emits track/context/options change events by diffing a full
// snapshot against the previous playback on this connection.
func derivePlayback(prev, pb *bus.Playback, at int64) []bus.Event {
	if prev == nil {
		return nil
	}
	var out []bus.Event
	add := func(k bus.Kind) {
		out = append(out, bus.Event{Kind: k, At: unixMilli(at), Playback: pb})
	}
	if uriOf(pb.Item) != uriOf(prev.Item) {
		add(bus.KindTrackChanged)
	}
	if uriOf(pb.Context) != uriOf(prev.Context) {
		add(bus.KindContextChanged)
	}
	if pb.Options.Shuffle != prev.Options.Shuffle || pb.Options.Repeat != prev.Options.Repeat {
		add(bus.KindOptionsChanged)
	}
	return out
}

func uriOf(t *bus.Track) string {
	if t == nil {
		return ""
	}
	return t.URI
}

type wirePlayback struct {
	Status    string         `json:"status"`
	Item      *wireItem      `json:"item"`
	Context   *wireItem      `json:"context"`
	Position  wirePosition   `json:"position"`
	Volume    int            `json:"volume"`
	IsActive  bool           `json:"is_active"`
	Options   wireOptions    `json:"options"`
	Available map[string]any `json:"available_actions"`
}

func (w *wirePlayback) toBus() *bus.Playback {
	pb := &bus.Playback{
		Status:   w.Status,
		Position: w.Position.toBus(),
		Volume:   w.Volume,
		IsActive: w.IsActive,
		Options:  w.Options.toBus(),
	}
	if w.Item != nil {
		pb.Item = w.Item.toBus()
	}
	if w.Context != nil {
		pb.Context = w.Context.toBus()
	}
	for k := range w.Available {
		pb.Available = append(pb.Available, k)
	}
	sort.Strings(pb.Available)
	return pb
}

type wirePosition struct {
	PositionMS  int64   `json:"position_ms"`
	TimestampMS int64   `json:"timestamp_ms"`
	Speed       float64 `json:"speed"`
}

func (w wirePosition) toBus() bus.Position {
	return bus.Position{PositionMS: w.PositionMS, TimestampMS: w.TimestampMS, Speed: w.Speed}
}

type wireOptions struct {
	Shuffle       bool    `json:"shuffle"`
	Repeat        string  `json:"repeat"`
	PlaybackSpeed float64 `json:"playback_speed"`
	Modes         struct {
		ContextEnhancement string `json:"context_enhancement"`
	} `json:"modes"`
}

func (w wireOptions) toBus() bus.Options {
	return bus.Options{
		Shuffle: w.Shuffle, Repeat: w.Repeat,
		PlaybackSpeed: w.PlaybackSpeed, ContextEnhance: w.Modes.ContextEnhancement,
	}
}

type wireItem struct {
	URI         string `json:"uri"`
	EntityType  string `json:"entity_type"`
	Decorations struct {
		Identity struct {
			Name string `json:"name"`
		} `json:"identity"`
		VisualIdentity struct {
			Cover []struct {
				URL  string `json:"url"`
				Size string `json:"size"`
			} `json:"cover"`
		} `json:"visual_identity"`
		Parent struct {
			Entity *wireItem `json:"entity"`
		} `json:"parent"`
		Creators []struct {
			Entity *wireItem `json:"entity"`
		} `json:"creators"`
		Playback struct {
			DurationMS     int64    `json:"duration_ms"`
			ContentRatings []string `json:"content_ratings"`
		} `json:"playback"`
	} `json:"decorations"`
}

func (w *wireItem) toBus() *bus.Track {
	t := &bus.Track{
		URI:        strings.TrimSpace(w.URI),
		EntityType: w.EntityType,
		Name:       w.Decorations.Identity.Name,
		DurationMS: w.Decorations.Playback.DurationMS,
		Explicit:   slices.Contains(w.Decorations.Playback.ContentRatings, "explicit"),
	}
	for _, c := range w.Decorations.VisualIdentity.Cover {
		t.Covers = append(t.Covers, bus.Cover{URL: c.URL, Size: c.Size})
	}
	if parent := w.Decorations.Parent.Entity; parent != nil {
		t.AlbumURI = parent.URI
		t.AlbumName = parent.Decorations.Identity.Name
	}
	for _, cr := range w.Decorations.Creators {
		if cr.Entity != nil {
			t.Creators = append(t.Creators, bus.Creator{URI: cr.Entity.URI, Name: cr.Entity.Decorations.Identity.Name})
		}
	}
	return t
}

type wireQueue struct {
	Previous []wireQueueEntry `json:"previous"`
	Upcoming []wireQueueEntry `json:"upcoming"`
}

func (w *wireQueue) toBus() *bus.Queue {
	conv := func(entries []wireQueueEntry) []bus.QueueEntry {
		out := make([]bus.QueueEntry, 0, len(entries))
		for _, e := range entries {
			en := bus.QueueEntry{UID: e.UID, Source: e.Source}
			if e.Item != nil {
				en.Item = e.Item.toBus()
			}
			out = append(out, en)
		}
		return out
	}
	return &bus.Queue{Previous: conv(w.Previous), Upcoming: conv(w.Upcoming)}
}

type wireQueueEntry struct {
	UID    string    `json:"uid"`
	Source string    `json:"source"`
	Item   *wireItem `json:"item"`
}
