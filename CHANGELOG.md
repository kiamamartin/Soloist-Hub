# Changelog

## Unreleased

- The hub can run in Docker: `docker compose up -d --build`. Soloist itself still
  runs on the host. See `deploy/docker/README.md`.

## 1.0.0 — 2026-12-15

First release, listed by milestone, newest first.

### M6 Hardening and release

- `admin` now works from other devices that have a client certificate:
  `cert issue`, `cert list`, `cert revoke`, and a list under **Access**.
- `soloist-hub doctor` checks the installation. A daily timer can notify you,
  for example before the Soloist build expires.
- Releases are reproducible, scanned, signed with cosign, and come with SBOMs,
  SLSA provenance and the licences of everything inside.
- `verify-soloist.sh --install` also logs the installed binary's hash.
- Licensed under MIT.
- `cert issue` needs `openssl`. No new Go or web dependencies.

### M5 Search and text commands

- Type `play album kid a`, `queue …`, `volume 30` or `next` in the dashboard
  (`/` or `Ctrl+K`), or send it to `/api/v1/intent`. Anything else searches.
- `/api/v1/search`, and the `search` scope, now work.
- Search needs your own Spotify app: `spotify_client_id` in the config, then
  **Settings → Connect Spotify**. See the README.
- OAuth codes and tokens are redacted from logs.
- No new dependencies.

### M4 Dashboard

- Web dashboard at `https://localhost:8443`, built into the binary: Stage,
  Queue, Stats, History, Device, Access and Settings, for desktop and phone.
- Pair a phone by scanning a QR code on the Access page.
- API: `stats/daily`, `stats/top?by=album`, and `q` and `skipped` for `history`.
  Top entries now include `uri` and `covers`.
- Fixed: `stats top --by artist` and its endpoint failed once the history held
  an item without creators, such as some podcast episodes.
- `make e2e` and CI run browser tests against a fake Soloist that now obeys
  commands. `make dev` starts the dashboard with hot reload.
- Dependencies: `uplot` and `bits-ui` removed, `axe-core` added (tests only).

### M3 Authenticated gateway

- `serve` now also runs an HTTPS gateway on `127.0.0.1:8443`, once
  `soloist-hub cert init` has created its certificate. TLS 1.3 only.
- API for state, queue, live events (SSE), history, statistics, commands and
  administration; see `docs/architecture.md` §3.6.
- `token create|list|revoke` and `pair` for access, with the scopes `read`,
  `control`, `volume`, `search` and `admin`.
- Volume ceiling (default 80), rate limits, lockout and an audit log.
- Optional `~/.config/soloist-hub/config.toml`.
- `soloist-hub.service` gives the hub its config and TLS files, but not the CA key.
- New dependency: `github.com/BurntSushi/toml` v1.6.0 (already listed in
  `docs/dependencies_and_plugins.md` §2). `make sec` and CI now run Semgrep.

### M2 Listening logger

- `soloist-hub serve` records listening history to
  `~/.local/share/soloist-hub/hub.db` (SQLite, files `0600`). It opens no
  network port; the gateway arrives in M3.
- `deploy/systemd/soloist-hub.service` runs it in the background, sandboxed
  (`systemd-analyze security` score 1.6).
- `history`, `stats top`, `data export` (CSV or JSON) and `data purge`.
- Plays survive hub restarts, Soloist drops and system sleep without
  duplicates or inflated listening time (rules: `docs/architecture.md` §3.4).
- New dependency: `modernc.org/sqlite` v1.64.0 (already listed in
  `docs/dependencies_and_plugins.md` §2).
- README rewritten to cover only what works today.

Fixed in the Soloist client (M1):

- Pause, seek, track, device and option changes are sent as granular events
  that the hub ignored, so `watch` could show stale state. They are now decoded.
- Album names were always empty.
- `set_repeat_context` and `set_repeat_track` lacked their `enabled` argument.
- Reconnect backoff never reset, and the first disconnect could go unreported.

### M1 Upstream core & state

- `internal/upstream`: Soloist WebSocket client against the empirically
  verified wire protocol (`{"type":"command","command":…}` envelope with
  flat args; greeting `auth_state` + `playback_state`; `get_state` /
  `get_queue` resync on every (re)connect; 1 MiB frame cap; reconnect with
  exponential backoff + jitter, 250 ms → 30 s; loopback-only URL validation;
  outbound commands serialised through one writer goroutine). Unknown event
  types are counted/logged, never fatal.
- `internal/bus`: typed pub/sub with bounded per-subscriber buffers, drop
  counting, and a blocking policy reserved for the logger.
- `internal/state`: materialised snapshot with position interpolation
  (`position_ms + (now − timestamp_ms) × speed`, clamped), fed by a single
  writer goroutine via an injected clock (`internal/clock`).
- `soloist-hub watch [--ws 127.0.0.1:9090]`: live terminal view (track,
  interpolated progress, volume/options, queue). Verified live against
  Soloist 2.0.0.27 on `127.0.0.1:9090`.
- `internal/upstream/fakesoloist` + `cmd/fake-soloist` (`make fake-soloist`,
  default `127.0.0.1:19090`): test/dev server replaying scrubbed fixtures
  (`internal/upstream/fixtures/*.jsonl`, recorded via `soloist ctl trace`
  and a raw WS probe, device/user data scrubbed).
- New dependency: `github.com/coder/websocket` v1.8.16 (already listed in
  `docs/dependencies_and_plugins.md` §2).
- Tests: `go test -race` clean; coverage upstream 86 %, state 93 %
  (exit-criteria target ≥ 80 %). Kill/restart recovery verified both
  automatically (10 fake-daemon restarts, correct resync each time) and
  against the real daemon on 2026-12-15: `soloist.service` restarted 10×,
  `soloist-hub watch` reconnected and matched `soloist ctl now` after
  every restart (10/10; player paused for the check — daemon restarts
  reset the active-device session, track/position resync correctly).

### M0 Foundations

Repo scaffolded the secure way from commit 1 (docs/milestones.md):

- Vendored design docs moved to `docs/` (`architecture`, `security`, `ui`,
  `milestones`, `dependencies_and_plugins`); agent instructions at `AGENTS.md`.
- Go 1.27.5-pinned module skeleton: `cmd/soloist-hub` stub (`--version`/`--help`
  only) plus `doc.go` stubs for every `internal/` package — no hub logic yet.
- Full Svelte 5 + Vite + TypeScript skeleton in `web/` (exact-pinned deps,
  `bun.lock`, empty `trustedDependencies`, `tokens.css` from `docs/ui.md`),
  embedded later via `go:embed` (`web/web.go`). Bun 1.4.5 installed from the
  checksum-verified GitHub release zip.
- `deploy/systemd/soloist.service`: fixed `--ws 127.0.0.1:9090`,
  `RestartPreventExitStatus=10`, sandboxing per `docs/security.md` §6.
  `scripts/verify-soloist.sh` maintains the TOFU SHA-256 hash log
  (never downloads Soloist).
- CI skeleton (`.github/workflows/ci.yml`, SHA-pinned actions, minimal
  permissions), `renovate.json`, `.gitleaks.toml` (`spak_`/`shub_` rules),
  pre-commit hooks, pinned dev tools in `tools/versions.env`.

Notes/deviations:

- `typescript` pinned to 6.0.3 (not 7.0.2): TS 7 breaks `svelte-check` and
  `typescript-eslint` (verified locally). Renovate will re-propose 7.x when
  tooling supports it.
- Live M0 checks verified 2026-12-14: Soloist 2.0.0.27 (hash logged via
  `scripts/verify-soloist.sh`), `soloist.service` enabled + active on
  `127.0.0.1:9090`, `soloist ctl -w 127.0.0.1:9090 now --json` returns live
  playback state. Sandbox score baseline: 8.0 EXPOSED (user-unit limits;
  see `docs/security.md` §6). Remaining owner checks: device visible in
  the Spotify app, survival across reboot.
