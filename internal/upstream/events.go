package upstream

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"soloist-hub/internal/bus"
)

// Wire event types sent by Soloist. Unknown types are counted and logged,
// never fatal: Spotify may add fields and event kinds at any time
// (AGENTS.md: DisallowUnknownFields stays off).
const (
	wireAuthState     = "auth_state"
	wirePlaybackState = "playback_state"
	wireQueueChanged  = "queue_changed"
	wireVolumeChanged = "volume_changed"
	wireCommandResult = "command_result"
	wireError         = "error"
)

// decodeFrame converts one raw Soloist frame into the bus events it implies.
// It returns nil events for unknown types (the caller counts those) and an
// error only for malformed frames of a known type.
func decodeFrame(data []byte, prev *prevPlayback, at int64) (kind string, events []bus.Event, err error) {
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
	case wireAuthState:
		var w struct {
			LoggedIn   bool   `json:"logged_in"`
			IsActive   bool   `json:"is_active"`
			DeviceName string `json:"device_name"`
		}
		if err := decode(data, &w); err != nil {
			return head.Type, nil, err
		}
		auth := &bus.AuthState{LoggedIn: w.LoggedIn, IsActive: w.IsActive, DeviceName: w.DeviceName}
		ev := mk(bus.KindAuthState)
		ev.Auth = auth
		events = append(events, ev)
		if prev.hasAuth && (prev.auth.IsActive != auth.IsActive ||
			prev.auth.LoggedIn != auth.LoggedIn || prev.auth.DeviceName != auth.DeviceName) {
			d := mk(bus.KindDeviceChanged)
			d.Auth = auth
			events = append(events, d)
		}
		prev.auth, prev.hasAuth = *auth, true
	case wirePlaybackState:
		var w wirePlayback
		if err := decode(data, &w); err != nil {
			return head.Type, nil, err
		}
		pb := w.toBus()
		events = append(events, derivePlayback(prev, pb, at)...)
		st := mk(bus.KindPlaybackState)
		st.Playback = pb
		events = append(events, st)
		prev.fromPlayback(pb)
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
		if prev.hasPlayback {
			prev.volume = w.Volume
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

// prevPlayback is the derived-event baseline: the last playback/auth state
// seen on the current connection.
type prevPlayback struct {
	hasPlayback bool
	trackURI    string
	contextURI  string
	shuffle     bool
	repeat      string
	volume      int
	isActive    bool

	hasAuth bool
	auth    bus.AuthState
}

func (p *prevPlayback) fromPlayback(pb *bus.Playback) {
	p.hasPlayback = true
	p.trackURI, p.contextURI = "", ""
	if pb.Item != nil {
		p.trackURI = pb.Item.URI
	}
	if pb.Context != nil {
		p.contextURI = pb.Context.URI
	}
	p.shuffle, p.repeat = pb.Options.Shuffle, pb.Options.Repeat
	p.volume, p.isActive = pb.Volume, pb.IsActive
}

// derivePlayback emits track/context/options change events by diffing pb
// against the previous snapshot on this connection.
func derivePlayback(prev *prevPlayback, pb *bus.Playback, at int64) []bus.Event {
	if !prev.hasPlayback {
		return nil
	}
	mk := func(k bus.Kind, p *bus.Playback) bus.Event {
		return bus.Event{Kind: k, At: unixMilli(at), Playback: p}
	}
	var out []bus.Event
	trackURI, contextURI := "", ""
	if pb.Item != nil {
		trackURI = pb.Item.URI
	}
	if pb.Context != nil {
		contextURI = pb.Context.URI
	}
	if trackURI != prev.trackURI {
		out = append(out, mk(bus.KindTrackChanged, pb))
	}
	if contextURI != prev.contextURI {
		out = append(out, mk(bus.KindContextChanged, pb))
	}
	if pb.Options.Shuffle != prev.shuffle || pb.Options.Repeat != prev.repeat {
		out = append(out, mk(bus.KindOptionsChanged, pb))
	}
	return out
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
		Position: bus.Position{PositionMS: w.Position.PositionMS, TimestampMS: w.Position.TimestampMS, Speed: w.Position.Speed},
		Volume:   w.Volume,
		IsActive: w.IsActive,
		Options: bus.Options{
			Shuffle:        w.Options.Shuffle,
			Repeat:         w.Options.Repeat,
			PlaybackSpeed:  w.Options.PlaybackSpeed,
			ContextEnhance: w.Options.Modes.ContextEnhancement,
		},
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

type wireOptions struct {
	Shuffle       bool    `json:"shuffle"`
	Repeat        string  `json:"repeat"`
	PlaybackSpeed float64 `json:"playback_speed"`
	Modes         struct {
		ContextEnhancement string `json:"context_enhancement"`
	} `json:"modes"`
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
			Parent struct {
				Entity *wireItem `json:"entity"`
			} `json:"parent"`
		} `json:"visual_identity"`
		Creators []struct {
			Entity *wireItem `json:"entity"`
		} `json:"creators"`
		Playback struct {
			DurationMS int64 `json:"duration_ms"`
		} `json:"playback"`
	} `json:"decorations"`
}

func (w *wireItem) toBus() *bus.Track {
	t := &bus.Track{
		URI:        strings.TrimSpace(w.URI),
		EntityType: w.EntityType,
		Name:       w.Decorations.Identity.Name,
		DurationMS: w.Decorations.Playback.DurationMS,
	}
	for _, c := range w.Decorations.VisualIdentity.Cover {
		t.Covers = append(t.Covers, bus.Cover{URL: c.URL, Size: c.Size})
	}
	if parent := w.Decorations.VisualIdentity.Parent.Entity; parent != nil {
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
