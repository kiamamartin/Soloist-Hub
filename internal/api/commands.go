package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"time"

	"soloist-hub/internal/auth"
	"soloist-hub/internal/bus"
	"soloist-hub/internal/logx"
	"soloist-hub/internal/upstream"
)

const (
	confirmTimeout = 3 * time.Second
	maxVolumeStep  = 20
)

// confirmed reports whether an event proves a command took effect. It is also
// asked about the current state (an event without a Kind).
type confirmed func(bus.Event) bool

// command is one allowlist entry. build validates the client's arguments and
// constructs the Soloist command; client JSON is never forwarded.
type command struct {
	scope string
	class string
	build func(args json.RawMessage) (upstream.Command, confirmed, error)
}

// commands is the allowlist. Keep docs/architecture.md §3.6 in step.
var commands = map[string]command{
	"play":      {auth.ScopeControl, classControl, buildPlay},
	"pause":     {auth.ScopeControl, classControl, noArgs(upstream.Pause(), playback(func(p *bus.Playback) bool { return p.Status == "paused" }))},
	"skip_next": {auth.ScopeControl, classControl, noArgs(upstream.SkipNext(), kind(bus.KindTrackChanged))},
	// skip_prev restarts the track when it is already some way in.
	"skip_prev": {auth.ScopeControl, classControl, noArgs(upstream.SkipPrev(), kind(bus.KindTrackChanged, bus.KindPositionSync))},
	"seek":      {auth.ScopeControl, classControl, buildSeek},
	"set_shuffle": {auth.ScopeControl, classControl, toggle(upstream.SetShuffle, func(o bus.Options, on bool) bool {
		return o.Shuffle == on
	})},
	"set_repeat_context": {auth.ScopeControl, classControl, toggle(upstream.SetRepeatContext, func(o bus.Options, on bool) bool {
		return (o.Repeat == "context") == on
	})},
	"set_repeat_track": {auth.ScopeControl, classControl, toggle(upstream.SetRepeatTrack, func(o bus.Options, on bool) bool {
		return (o.Repeat == "track") == on
	})},
	"add_to_queue": {auth.ScopeControl, classControl, buildAddToQueue},
	"set_volume":   {auth.ScopeVolume, classVolume, buildSetVolume},
	"activate":     {auth.ScopeAdmin, classAdmin, noArgs(upstream.Activate(), active(true))},
	"deactivate":   {auth.ScopeAdmin, classAdmin, noArgs(upstream.Deactivate(), active(false))},
}

var (
	playableURI = regexp.MustCompile(`^spotify:(track|album|artist|playlist|episode|show):[A-Za-z0-9]{1,64}$`)
	trackURI    = regexp.MustCompile(`^spotify:track:[A-Za-z0-9]{1,64}$`)
)

func kind(kinds ...bus.Kind) confirmed {
	return func(ev bus.Event) bool {
		for _, k := range kinds {
			if ev.Kind == k {
				return true
			}
		}
		return false
	}
}

func playback(ok func(*bus.Playback) bool) confirmed {
	return func(ev bus.Event) bool { return ev.Playback != nil && ok(ev.Playback) }
}

func active(want bool) confirmed {
	return func(ev bus.Event) bool { return ev.Auth != nil && ev.Auth.IsActive == want }
}

// decodeArgs strictly decodes args; absent args decode as {}.
func decodeArgs(args json.RawMessage, v any) error {
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return badRequest("Invalid arguments for this command.")
	}
	return nil
}

func noArgs(cmd upstream.Command, done confirmed) func(json.RawMessage) (upstream.Command, confirmed, error) {
	return func(args json.RawMessage) (upstream.Command, confirmed, error) {
		return cmd, done, decodeArgs(args, &struct{}{})
	}
}

func toggle(cmd func(bool) upstream.Command, matches func(bus.Options, bool) bool) func(json.RawMessage) (upstream.Command, confirmed, error) {
	return func(args json.RawMessage) (upstream.Command, confirmed, error) {
		var a struct {
			Enabled *bool `json:"enabled"`
		}
		if err := decodeArgs(args, &a); err != nil {
			return upstream.Command{}, nil, err
		}
		if a.Enabled == nil {
			return upstream.Command{}, nil, badRequest("enabled is required.")
		}
		on := *a.Enabled
		return cmd(on), playback(func(p *bus.Playback) bool { return matches(p.Options, on) }), nil
	}
}

func buildPlay(args json.RawMessage) (upstream.Command, confirmed, error) {
	var a struct {
		URI string `json:"uri"`
	}
	if err := decodeArgs(args, &a); err != nil {
		return upstream.Command{}, nil, err
	}
	if a.URI != "" && !playableURI.MatchString(a.URI) {
		return upstream.Command{}, nil, badRequest("uri must be a Spotify URI.")
	}
	return upstream.Play(a.URI), playback(func(p *bus.Playback) bool {
		return p.Status == "playing" && (a.URI == "" ||
			(p.Item != nil && p.Item.URI == a.URI) || (p.Context != nil && p.Context.URI == a.URI))
	}), nil
}

func buildSeek(args json.RawMessage) (upstream.Command, confirmed, error) {
	var a struct {
		PositionMS *int64 `json:"position_ms"`
	}
	if err := decodeArgs(args, &a); err != nil {
		return upstream.Command{}, nil, err
	}
	if a.PositionMS == nil || *a.PositionMS < 0 {
		return upstream.Command{}, nil, badRequest("position_ms must be 0 or more.")
	}
	return upstream.Seek(*a.PositionMS), kind(bus.KindPositionSync), nil
}

func buildAddToQueue(args json.RawMessage) (upstream.Command, confirmed, error) {
	var a struct {
		URI string `json:"uri"`
	}
	if err := decodeArgs(args, &a); err != nil {
		return upstream.Command{}, nil, err
	}
	if !trackURI.MatchString(a.URI) {
		return upstream.Command{}, nil, badRequest("uri must be a Spotify track URI.")
	}
	return upstream.AddToQueue(a.URI), kind(bus.KindQueueChanged), nil
}

func buildSetVolume(args json.RawMessage) (upstream.Command, confirmed, error) {
	var a struct {
		Volume *int `json:"volume"`
	}
	if err := decodeArgs(args, &a); err != nil {
		return upstream.Command{}, nil, err
	}
	if a.Volume == nil || *a.Volume < 0 || *a.Volume > 100 {
		return upstream.Command{}, nil, badRequest("volume must be 0 to 100.")
	}
	v := *a.Volume
	return upstream.SetVolume(v), func(ev bus.Event) bool {
		return (ev.Kind == bus.KindVolumeChanged && ev.Volume == v) || (ev.Playback != nil && ev.Playback.Volume == v)
	}, nil
}

func (s *Server) postCommand(c *call) (any, error) {
	var req struct {
		Command string          `json:"command"`
		Args    json.RawMessage `json:"args"`
	}
	if err := c.readJSON(&req); err != nil {
		return nil, errors.Join(s.charge(c, classControl), err)
	}
	result, err := s.runCommand(c, req.Command, req.Args)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// runCommand checks name and args against the allowlist, the credential and
// its limits, and then runs the command.
func (s *Server) runCommand(c *call, name string, args json.RawMessage) (*commandResult, error) {
	c.target = name[:min(len(name), 64)]
	spec, ok := commands[name]
	if !ok {
		if err := s.charge(c, classControl); err != nil {
			return nil, err
		}
		return nil, fail(http.StatusBadRequest, "unknown_command", "Unknown command.")
	}
	if err := s.charge(c, spec.class); err != nil {
		return nil, err
	}
	if !c.id.Has(spec.scope) {
		return nil, errForbidden
	}
	cmd, done, err := spec.build(args)
	if err != nil {
		return nil, err
	}
	if len(cmd.Args) > 0 {
		c.args = cmd.Args
	}
	if cmd.Name == "set_volume" {
		if err := s.checkVolume(c, cmd.Args["volume"].(int)); err != nil { //nolint:errcheck // set by buildSetVolume
			return nil, err
		}
	}
	by, err := s.execute(c.r.Context(), cmd, done)
	if err != nil {
		return nil, err
	}
	c.status = http.StatusAccepted
	return &commandResult{Command: cmd.Name, Confirmed: by != "", ConfirmedBy: by}, nil
}

var errVolumeUnknown = fail(http.StatusServiceUnavailable, "volume_unknown", "The current volume isn't known yet.")

// checkVolume enforces the ceiling for everyone, and the step limit for
// everyone but admins. Turning it down is never limited.
func (s *Server) checkVolume(c *call, volume int) error {
	if volume > s.cfg.MaxVolume {
		return fail(http.StatusForbidden, "volume_limit", "That is above the volume ceiling.")
	}
	if c.id.Has(auth.ScopeAdmin) {
		return nil
	}
	pb := s.cfg.State.Snapshot().Playback
	if pb == nil {
		return errVolumeUnknown
	}
	if volume-pb.Volume > maxVolumeStep {
		return fail(http.StatusForbidden, "volume_step", "Raise the volume by at most 20 at a time.")
	}
	return nil
}

// execute sends cmd and waits for an event that proves it worked, returning
// that event's kind, or "" if none came in time. Soloist's replies carry no
// request ID, so commands run one at a time to keep them attributable.
func (s *Server) execute(ctx context.Context, cmd upstream.Command, done confirmed) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*confirmTimeout)
	defer cancel()
	unavailable := fail(http.StatusServiceUnavailable, "soloist_unavailable", "Soloist isn't reachable.")
	select {
	case s.commandSlot <- struct{}{}:
		defer func() { <-s.commandSlot }()
	case <-ctx.Done():
		return "", unavailable
	}
	snap := s.cfg.State.Snapshot()
	if !snap.Connected {
		return "", unavailable
	}
	sub := s.cfg.Bus.Subscribe(bus.SubscribeOptions{Buffer: 64})
	defer s.cfg.Bus.Unsubscribe(sub)
	already := done(bus.Event{Playback: snap.Playback, Auth: snap.Auth})

	ctx, cancel = context.WithTimeout(ctx, confirmTimeout)
	defer cancel()
	if err := s.cfg.Soloist.Send(ctx, cmd); err != nil {
		s.cfg.Logger.Warn("api: send command", "command", cmd.Name, "err", logx.RedactValue(err))
		return "", unavailable
	}
	for {
		select {
		case <-ctx.Done():
			return "", nil
		case ev := <-sub.C:
			switch {
			case ev.Kind == bus.KindError:
				s.cfg.Logger.Warn("api: Soloist refused a command", "command", cmd.Name, "err", logx.Redact(ev.Message))
				return "", fail(http.StatusBadGateway, "soloist_refused", "Soloist refused the command.")
			case ev.Kind == bus.KindUpstreamDown:
				return "", unavailable
			case already && ev.Kind == bus.KindCommandResult && ev.Command == cmd.Name, !already && done(ev):
				return string(ev.Kind), nil
			}
		}
	}
}
