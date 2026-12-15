package upstream

// Command is a typed Soloist command. The hub constructs the wire frame;
// nothing here ever proxies raw client-supplied frames (AGENTS.md rule 1).
// The gateway's allowlist (internal/api, later) decides which commands and
// scopes are reachable; these constructors are the building blocks.
type Command struct {
	Name string
	Args map[string]any
}

// GetState asks Soloist for a full playback_state snapshot.
func GetState() Command { return Command{Name: "get_state"} }

// GetQueue asks for previous+upcoming queue entries (limit capped at 80
// by New; Soloist broadcasts at most 10 unsolicited).
func GetQueue(limit int) Command {
	if limit <= 0 {
		limit = defaultQueueLimit
	}
	return Command{Name: "get_queue", Args: map[string]any{"limit": limit}}
}

// Play resumes playback, or plays uri when non-empty.
func Play(uri string) Command {
	cmd := Command{Name: "play"}
	if uri != "" {
		cmd.Args = map[string]any{"uri": uri}
	}
	return cmd
}

// Pause pauses playback.
func Pause() Command { return Command{Name: "pause"} }

// SkipNext skips to the next track.
func SkipNext() Command { return Command{Name: "skip_next"} }

// SkipPrev skips to the previous track.
func SkipPrev() Command { return Command{Name: "skip_prev"} }

// Seek seeks to an absolute position in milliseconds.
func Seek(positionMS int64) Command {
	return Command{Name: "seek", Args: map[string]any{"position_ms": positionMS}}
}

// SetVolume sets volume 0..100 (validated at encode time).
func SetVolume(volume int) Command {
	return Command{Name: "set_volume", Args: map[string]any{"volume": volume}}
}

// SetShuffle enables or disables shuffle.
func SetShuffle(enabled bool) Command {
	return Command{Name: "set_shuffle", Args: map[string]any{"enabled": enabled}}
}

// SetRepeatContext turns repeating the whole context on or off.
func SetRepeatContext(enabled bool) Command {
	return Command{Name: "set_repeat_context", Args: map[string]any{"enabled": enabled}}
}

// SetRepeatTrack turns repeating the current track on or off.
func SetRepeatTrack(enabled bool) Command {
	return Command{Name: "set_repeat_track", Args: map[string]any{"enabled": enabled}}
}

// AddToQueue queues a track URI (Soloist accepts track URIs only).
func AddToQueue(uri string) Command {
	return Command{Name: "add_to_queue", Args: map[string]any{"uri": uri}}
}

// Activate makes Soloist the active Spotify Connect device.
func Activate() Command { return Command{Name: "activate"} }

// Deactivate gives up active-device status.
func Deactivate() Command { return Command{Name: "deactivate"} }
