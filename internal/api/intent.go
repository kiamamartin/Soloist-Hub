package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"soloist-hub/internal/auth"
	"soloist-hub/internal/intent"
)

// postIntent runs a line of text. Commands go through runCommand, so text can
// do nothing the same credential couldn't do at /commands.
func (s *Server) postIntent(c *call) (any, error) {
	var req struct {
		Text string `json:"text"`
	}
	if err := c.readJSON(&req); err != nil {
		return nil, errors.Join(s.charge(c, classControl), err)
	}
	in, ok := intent.Parse(req.Text)
	if !ok || len(req.Text) > maxQuery {
		return nil, errors.Join(s.charge(c, classControl), badRequest("text must be 1 to 200 bytes."))
	}
	out := &intentDTO{Action: in.Action}
	c.target = in.Action

	switch in.Action {
	case intent.Now:
		if err := s.charge(c, classRead); err != nil {
			return nil, err
		}
		if !c.id.Has(auth.ScopeRead) {
			return nil, errForbidden
		}
		if pb := s.cfg.State.Snapshot().Playback; pb != nil {
			out.Item = toTrackDTO(pb.Item)
		}
		return out, nil
	case intent.Search, intent.Play, intent.Queue:
		if err := s.charge(c, classSearch); err != nil {
			return nil, err
		}
		if !c.id.Has(auth.ScopeSearch) || (in.Action != intent.Search && !c.id.Has(auth.ScopeControl)) {
			return nil, errForbidden
		}
		types := []string{"track", "album", "artist", "playlist"}
		if in.Type != "" {
			types = []string{in.Type}
		}
		if in.Action == intent.Search {
			found, err := s.search(c, in.Query, types, 5)
			if err != nil {
				return nil, err
			}
			out.Results = found
			return out, nil
		}
		found, err := s.cfg.Spotify.Search(c.r.Context(), in.Query, types, 3)
		if err != nil {
			return nil, s.spotifyError(err)
		}
		pick := found.Pick()
		if pick == nil {
			return nil, fail(http.StatusNotFound, "no_match", "Spotify found nothing for that.")
		}
		out.Item = toTrackDTO(pick)
	}

	name, args, err := s.intentCommand(in, out)
	if err != nil {
		return nil, errors.Join(s.charge(c, classControl), err)
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, fmt.Errorf("api: encode intent: %w", err)
	}
	if out.Command, err = s.runCommand(c, name, raw); err != nil {
		return nil, err
	}
	return out, nil
}

// intentCommand names the allowlist entry and arguments for in.
func (s *Server) intentCommand(in intent.Intent, out *intentDTO) (string, map[string]any, error) {
	switch in.Action {
	case intent.Play:
		return "play", map[string]any{"uri": out.Item.URI}, nil
	case intent.Queue:
		return "add_to_queue", map[string]any{"uri": out.Item.URI}, nil
	case intent.Resume:
		return "play", nil, nil
	case intent.Pause:
		return "pause", nil, nil
	case intent.Next:
		return "skip_next", nil, nil
	case intent.Back:
		return "skip_prev", nil, nil
	case intent.Shuffle:
		return "set_shuffle", map[string]any{"enabled": in.On}, nil
	}
	pb := s.cfg.State.Snapshot().Playback
	if in.Action == intent.Repeat {
		if in.Value != "off" {
			return "set_repeat_" + in.Value, map[string]any{"enabled": true}, nil
		}
		mode := "context"
		if pb != nil && pb.Options.Repeat == "track" {
			mode = "track"
		}
		return "set_repeat_" + mode, map[string]any{"enabled": false}, nil
	}
	volume := in.Volume
	if in.Step != 0 {
		if pb == nil {
			return "", nil, errVolumeUnknown
		}
		volume = max(0, pb.Volume+in.Step)
		if in.Step > 0 { // the last step may be shorter
			volume = min(volume, max(pb.Volume, s.cfg.MaxVolume))
		}
	}
	return "set_volume", map[string]any{"volume": volume}, nil
}
