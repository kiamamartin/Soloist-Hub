package fakesoloist

import (
	"encoding/json"
	"sync"
	"time"
)

// Soloist never broadcasts more queue entries than this.
const broadcastQueue = 10

type command struct {
	Type       string `json:"type"`
	Command    string `json:"command"`
	Volume     int    `json:"volume"`
	PositionMS int64  `json:"position_ms"`
	Enabled    bool   `json:"enabled"`
	URI        string `json:"uri"`
	Limit      int    `json:"limit"`
}

type object = map[string]any

// player is the fake daemon's state, kept as raw JSON objects so fixture
// fields the hub doesn't read survive a round trip.
type player struct {
	mu                 sync.Mutex
	playback           object
	auth               object
	previous, upcoming []any // queue entries
	position           int64 // at anchor
	anchor             time.Time
}

func newPlayer(playback, queue, auth []byte) *player {
	p := &player{playback: object{}, auth: object{"type": "auth_state", "logged_in": true, "is_active": true, "device_name": "fake-soloist"}}
	_ = json.Unmarshal(playback, &p.playback)
	_ = json.Unmarshal(auth, &p.auth)
	var q struct{ Previous, Upcoming []any }
	_ = json.Unmarshal(queue, &q)
	p.previous, p.upcoming = q.Previous, q.Upcoming
	var at struct {
		Position struct {
			PositionMS  int64 `json:"position_ms"`
			TimestampMS int64 `json:"timestamp_ms"`
		}
	}
	_ = json.Unmarshal(playback, &at)
	p.position, p.anchor = at.Position.PositionMS, time.UnixMilli(at.Position.TimestampMS)
	return p
}

// apply runs one command and returns the frames it causes.
func (p *player) apply(cmd command, now time.Time) [][]byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch cmd.Command {
	case "get_state":
		return frames(p.playback)
	case "get_queue":
		return frames(p.queue(cmd.Limit))
	case "set_volume":
		p.playback["volume"] = cmd.Volume
		return frames(object{"type": "volume_changed", "volume": cmd.Volume})
	case "play", "pause":
		p.seek(p.at(now), now)
		p.playback["status"] = map[string]string{"play": "playing", "pause": "paused"}[cmd.Command]
		return frames(object{"type": "playback_changed", "status": p.playback["status"]}, p.seek(p.position, now))
	case "seek":
		return frames(p.seek(cmd.PositionMS, now))
	case "skip_next":
		return p.skip(&p.upcoming, &p.previous, 0, now)
	case "skip_prev":
		if p.at(now) > 3000 {
			return frames(p.seek(0, now))
		}
		return p.skip(&p.previous, &p.upcoming, len(p.previous)-1, now)
	case "set_shuffle":
		return p.option("shuffle", cmd.Enabled)
	case "set_repeat_context", "set_repeat_track":
		mode := "off"
		if cmd.Enabled {
			mode = cmd.Command[len("set_repeat_"):]
		}
		return p.option("repeat", mode)
	case "add_to_queue":
		item := object{"uri": cmd.URI, "entity_type": "track", "decorations": object{"identity": object{"name": "Queued track"}}}
		p.upcoming = append([]any{object{"source": "queue", "item": item}}, p.upcoming...)
		return frames(p.queue(broadcastQueue))
	case "activate", "deactivate":
		p.auth["is_active"] = cmd.Command == "activate"
		return frames(object{"type": "device_changed", "is_active": p.auth["is_active"], "device_name": p.auth["device_name"]})
	}
	return nil
}

func (p *player) playing() bool { return p.playback["status"] == "playing" }

func (p *player) at(now time.Time) int64 {
	if !p.playing() {
		return p.position
	}
	return p.position + now.Sub(p.anchor).Milliseconds()
}

func (p *player) seek(position int64, now time.Time) object {
	p.position, p.anchor = position, now
	speed := 0
	if p.playing() {
		speed = 1
	}
	pos := object{"position_ms": position, "timestamp_ms": now.UnixMilli(), "speed": speed}
	p.playback["position"] = pos
	return object{"type": "position_sync", "position": pos}
}

// skip moves entry i of from into the player, and the current item to the
// near end of to. With nothing to skip to, the track starts over.
func (p *player) skip(from, to *[]any, i int, now time.Time) [][]byte {
	if len(*from) == 0 {
		return frames(p.seek(0, now))
	}
	current := object{"source": "context", "item": p.playback["item"]}
	if i == 0 && from == &p.upcoming {
		*to = append(*to, current)
	} else {
		*to = append([]any{current}, *to...)
	}
	next, _ := (*from)[i].(object)
	*from = append(append([]any{}, (*from)[:i]...), (*from)[i+1:]...)
	p.playback["item"] = next["item"]
	return frames(object{"type": "track_changed", "item": next["item"]}, p.seek(0, now), p.queue(broadcastQueue))
}

func (p *player) option(name string, value any) [][]byte {
	options, _ := p.playback["options"].(object)
	if options == nil {
		options = object{}
	}
	options[name] = value
	p.playback["options"] = options
	return frames(object{"type": "options_changed", "options": options})
}

func (p *player) queue(limit int) object {
	return object{
		"type":     "queue_changed",
		"previous": append([]any{}, p.previous[max(0, len(p.previous)-limit):]...),
		"upcoming": append([]any{}, p.upcoming[:min(len(p.upcoming), limit)]...),
	}
}

func frames(objects ...object) [][]byte {
	out := make([][]byte, 0, len(objects))
	for _, o := range objects {
		b, _ := json.Marshal(o)
		out = append(out, b)
	}
	return out
}
