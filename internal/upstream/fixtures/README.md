# Soloist event fixtures

Raw Soloist WebSocket frames, one JSON object per line (`*.jsonl`),
recorded with `soloist ctl trace` / a raw WS probe and then **scrubbed**:
device names replaced with `scrubbed-device`, track/album/artist/playlist
names and Spotify URIs replaced with `Example …` placeholders, cover URLs
and queue UIDs replaced, and position timestamps normalised. No personal
data, device names or credentials remain.

| File           | Contents                                                                 |
| -------------- | ------------------------------------------------------------------------ |
| `session.jsonl` | Connect greeting: `auth_state`, then a paused `playback_state`          |
| `playing.jsonl` | `playback_state` (playing), `volume_changed`, `command_result`, paused `playback_state` |
| `queue.jsonl`   | One `queue_changed` frame (previous + upcoming entries, truncated)      |

Re-record with `soloist ctl -w 127.0.0.1:9090 trace` (lines are prefixed
with a millisecond timestamp — strip it), scrub with the same rules, and
never commit unscrubbed captures (`AGENTS.md` hard rule 2 / conventions).
