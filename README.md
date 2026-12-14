# soloist-hub

A single Go binary that is the only intended client of a local Spotify
Soloist daemon's loopback WebSocket (`ws://127.0.0.1:9090`) — adding an
authenticated HTTPS gateway, listening history in SQLite, Spotify Web API
search/intent, and an embedded Svelte dashboard.

Status: **M0 (foundations) in progress** — see `docs/milestones.md`.
Design: `docs/architecture.md` · Security: `docs/security.md` ·
Contributing/agent rules: `AGENTS.md`.

Soloist itself is **not** redistributed here; install it from
developer.spotify.com and verify it with `scripts/verify-soloist.sh`
(see `deploy/systemd/README.md`).
