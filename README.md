# soloist-hub

[![CI](https://github.com/kiamamartin/Soloist-Hub/actions/workflows/ci.yml/badge.svg)](https://github.com/kiamamartin/Soloist-Hub/actions/workflows/ci.yml)

A single static Go binary that is the **only intended client** of a local
[Spotify Soloist](https://developer.spotify.com) daemon's loopback WebSocket
(`ws://127.0.0.1:9090`). It turns Soloist's unauthenticated, loopback-only API
into a secure, observable, multi-client service: an authenticated HTTPS
gateway with scoped tokens, a command allowlist, rate limits and an audit
log; a personal listening history in SQLite; Spotify Web API search/intent;
and an embedded Svelte dashboard.

> **Status: M0 (Foundations) in progress.** Today the repository builds and
> runs a sandboxed `soloist.service`, and `./bin/soloist-hub` responds to
> `--version` / `--help`. The hub functionality itself (gateway, dashboard,
> logger, search) lands milestone by milestone — see
> [Current status & roadmap](#current-status--roadmap). Anything described
> below as _planned_ does **not** work yet and is labelled with the milestone
> that delivers it.
>
> Soloist itself is **not** redistributed here. Install it from
> [developer.spotify.com](https://developer.spotify.com) and verify it with
> `scripts/verify-soloist.sh` (see [Step 1](#step-1--install-and-run-soloist-m0)).

## Contents

- [What it is — and what it is not](#what-it-is--and-what-it-is-not)
- [Architecture at a glance](#architecture-at-a-glance)
- [Current status & roadmap](#current-status--roadmap)
- [Prerequisites](#prerequisites)
- [Quick start](#quick-start)
- [Build & development commands](#build--development-commands)
- [Running the hub](#running-the-hub)
- [API overview (planned, M3+)](#api-overview-planned-m3)
- [Security model](#security-model)
- [Configuration & filesystem layout (target, M3+)](#configuration--filesystem-layout-target-m3)
- [Deployment](#deployment)
- [Repository layout](#repository-layout)
- [Documentation](#documentation)
- [Contributing](#contributing)
- [Documentation maintenance — a requirement for every milestone](#documentation-maintenance--a-requirement-for-every-milestone)
- [Troubleshooting](#troubleshooting)
- [Licence & trademarks](#licence--trademarks)

## What it is — and what it is not

| soloist-hub is …                                                                                 | soloist-hub is not …                                              |
| ------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------- |
| The security boundary in front of Soloist (auth, scopes, allowlist, rate limits, audit)          | A proxy that forwards raw client frames to Soloist — ever         |
| A mirror of Soloist state (`internal/state`) plus a SQLite listening history (`internal/logger`) | A replacement for the Spotify apps (Connect still works)          |
| A static, cgo-free binary with an embedded dashboard (`go:embed`)                                | A multi-tenant / public hosted service (design target: 1–5 users) |
| A thin adapter over the Spotify Web API for search/intent (Soloist has neither)                  | An audio player — it never touches PCM/audio                      |

Design rationale, goals and non-goals: [`docs/architecture.md`](docs/architecture.md) §1.
Threat model and controls: [`docs/security.md`](docs/security.md).

## Architecture at a glance

```
                 ┌────────────────── Fedora host ───────────────────┐
  Phone / laptop │                                                  │
  browser / CLI ─┼─HTTPS──► soloist-hub ──ws://127.0.0.1:9090──► soloist daemon ─┼──► Spotify cloud
  (LAN or VPN)   │            │   ▲                                  │            │
                 │            │   └── SQLite (hub.db)                └─► PipeWire ─► speakers/DAC
                 │            └──HTTPS──► api.spotify.com (Web API, OAuth PKCE)
                 └──────────────────────────────────────────────────────────────┘
  Spotify mobile/desktop apps ──Spotify Connect──► soloist daemon (unchanged)
```

| Component             | Package                                | Responsibility                                                                                  |
| --------------------- | -------------------------------------- | ----------------------------------------------------------------------------------------------- |
| CLI entry point       | `cmd/soloist-hub`                      | `serve`, `token`, `pair`, `cert`, `doctor`, `stats`, `history`, `data`, `watch` (per milestone) |
| Soloist WS client     | `internal/upstream`                    | Single connection, reconnect/backoff, resync, typed event decode (+ fake server for tests)      |
| Event bus             | `internal/bus`                         | Typed pub/sub with bounded per-subscriber buffers                                               |
| State mirror          | `internal/state`                       | Materialised snapshot + position interpolation                                                  |
| Listening logger      | `internal/logger`, `internal/store`    | Play sessioniser → SQLite (tracks, plays, tokens, sessions, audit)                              |
| Auth                  | `internal/auth`                        | Hashed tokens, scopes, session cookies + CSRF, mTLS identity                                    |
| Rate limiting / audit | `internal/ratelimit`, `internal/audit` | Token buckets per identity/class; append-only audit writer                                      |
| Gateway API           | `internal/api`                         | HTTPS router, middleware chain, SSE stream, command allowlist                                   |
| Web API / intent      | `internal/webapi`, `internal/intent`   | Spotify Web API (PKCE) search; deterministic text→command grammar                               |
| Health                | `internal/health`                      | Soloist reachability, build-expiry countdown (90-day builds, exit code 10)                      |
| Dashboard             | `web/`                                 | Svelte 5 + Vite + TypeScript, built to `web/dist`, embedded via `go:embed`                      |

Full component design: [`docs/architecture.md`](docs/architecture.md) §3.
UI design: [`docs/ui.md`](docs/ui.md).

## Current status & roadmap

| Milestone | Scope                                                              | Status          |
| --------- | ------------------------------------------------------------------ | --------------- |
| **M0**    | Foundations: sandboxed Soloist service, repo/CI/security tooling   | **In progress** |
| M1        | Upstream core & state mirror, `watch` CLI, fake Soloist            | Planned         |
| M2        | Listening logger, SQLite store, `stats` / `history` / `data` CLI   | Planned         |
| M3        | Authenticated HTTPS gateway, tokens/scopes, `soloist-hub.service`  | Planned         |
| M4        | Embedded Svelte dashboard, Playwright e2e                          | Planned         |
| M5        | Spotify Web API search + text intent (`/search`, `/intent`)        | Planned         |
| M6        | Hardening & release: mTLS, `doctor`, signed/SBOM release artefacts | Planned         |

Milestone order is `M0 → M1 → M2 → M3 → M4 → M5 → M6` (M4 may start
mock-driven during M3). Deliverables and exit criteria per milestone, plus
the mandatory README-update rule applied at every closure, are defined in
[`docs/milestones.md`](docs/milestones.md). Progress notes live in
[`CHANGELOG.md`](CHANGELOG.md).

**Today (M0)** the following works:

- `make build` — builds the web skeleton and the Go binary stub.
- `./bin/soloist-hub --version` / `--help` — the only hub commands so far.
- `deploy/systemd/soloist.service` — Soloist as a sandboxed user service on
  `127.0.0.1:9090` (verified live; see `CHANGELOG.md`).

## Prerequisites

| Requirement          | Version / notes                                                                                                                                                                                                                                                                                                                    |
| -------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Operating system     | Linux with systemd user units (developed on Fedora). Soloist itself is x86-64.                                                                                                                                                                                                                                                     |
| Go                   | **1.27.x** — pinned by `go.mod` (`go 1.27`, `toolchain go1.27.5`). `GOTOOLCHAIN=auto` (set by the `Makefile`) downloads the pinned toolchain automatically; no separate install matters as long as `go` is on `PATH`.                                                                                                              |
| Bun                  | **1.4.5** (pinned in `tools/versions.env`) — package manager/script runner for `web/` only. Install the checksum-verified release zip from github.com/oven-sh/bun/releases onto `PATH` (`~/.local/bin`); never pipe an install script into a shell. See [`docs/dependencies_and_plugins.md`](docs/dependencies_and_plugins.md) §1. |
| Node.js              | Current **LTS** — not needed for build/test today; reserved for Playwright (M4).                                                                                                                                                                                                                                                   |
| Soloist daemon       | Downloaded manually from [developer.spotify.com](https://developer.spotify.com) (never scripted, never redistributed) plus a Spotify Premium account / Soloist API key (`spak_…`). Verified via Step 1 below.                                                                                                                      |
| Dev tools (lint/sec) | `gofumpt`, `staticcheck`, `govulncheck`, `gosec`, `osv-scanner`, `gitleaks`, `golangci-lint` — installed at pinned versions by `make tools` into `~/go/bin`.                                                                                                                                                                       |

## Quick start

### Step 0 — Clone and install tools

```bash
git clone https://github.com/kiamamartin/Soloist-Hub.git
cd Soloist-Hub            # or your local checkout name

make tools                # pinned Go dev tools → ~/go/bin (ensure it is on PATH)
```

### Step 1 — Install and run Soloist (M0)

Soloist is a closed-source binary from Spotify. Fetch
`soloist_release_x86_64.tar.gz` from developer.spotify.com **in a browser**,
then verify and (optionally) install it — the script never downloads anything
itself:

```bash
scripts/verify-soloist.sh --install ~/soloist-dl/soloist_release_x86_64.tar.gz

# API key file (0600; never commit it, never paste it into shell history):
install -d -m 700 ~/.config/soloist
read -rs SOLOIST_API_KEY; echo
printf 'SOLOIST_API_KEY=%s\n' "$SOLOIST_API_KEY" > ~/.config/soloist/soloist.env
chmod 600 ~/.config/soloist/soloist.env
unset SOLOIST_API_KEY
```

Then set your device name (`-n`) in the unit and enable the service:

```bash
install -D -m 644 deploy/systemd/soloist.service ~/.config/systemd/user/soloist.service
systemctl --user daemon-reload
systemctl --user enable --now soloist
systemctl --user status soloist
systemd-analyze --user security soloist      # sandbox score baseline

# Smoke test — should print live playback JSON:
soloist ctl -w 127.0.0.1:9090 now --json
```

Full walkthrough, including download verification and the hash log:
[`deploy/systemd/README.md`](deploy/systemd/README.md) and
[`docs/security.md`](docs/security.md) §6.

> Soloist builds expire after 90 days (exit code `10`). The unit sets
> `RestartPreventExitStatus=10` so an expired build stops instead of
> restart-looping — re-download and re-verify when that happens.

### Step 2 — Build the hub

```bash
make build                # bun install (frozen lockfile) + web build + go build
./bin/soloist-hub --version
./bin/soloist-hub --help
```

`make build` produces a single static binary at `./bin/soloist-hub`
(`CGO_ENABLED=0`, `-trimpath`, stripped). Override the embedded version with
`make build VERSION=1.2.3`.

### Step 3 — Run

**Today (M0):** there is no server to run yet — `soloist-hub` is a build/CI
skeleton (`--version` / `--help` only), and `make dev`, `make e2e` and
`make fake-soloist` are stubs that exit non-zero with the milestone that
delivers them. The runnable thing today is the Soloist service from Step 1.

**Planned run modes** (see [Running the hub](#running-the-hub) for detail):
`serve` + `make dev` in M3, `watch` + `make fake-soloist` in M1,
`make e2e` in M4.

## Build & development commands

All tasks are driven by the [`Makefile`](Makefile). A change is **not done**
until `make lint test sec` passes.

| Command             | What it does                                                                                                            | Available                   |
| ------------------- | ----------------------------------------------------------------------------------------------------------------------- | --------------------------- |
| `make build`        | Web build (`bun install --frozen-lockfile` + Vite) + static Go binary → `./bin/soloist-hub`                             | ✅ now                      |
| `make web-build`    | Build only the Svelte frontend into `web/dist`                                                                          | ✅ now                      |
| `make test`         | `go test -race ./...` (host-only `CGO_ENABLED=1`; the shipped binary stays `CGO_ENABLED=0`) + web unit tests (`vitest`) | ✅ now                      |
| `make lint`         | `gofumpt -l -d`, `go vet`, `staticcheck`, `golangci-lint`, ESLint, `svelte-check`, Prettier repo check                  | ✅ now (needs `make tools`) |
| `make sec`          | `govulncheck`, `gosec`, `osv-scanner`, `gitleaks`, `bun audit --audit-level=high`                                       | ✅ now (needs `make tools`) |
| `make tools`        | Install pinned dev tools from `tools/versions.env` into `~/go/bin`                                                      | ✅ now                      |
| `make deps-update`  | Bump Go + web deps & toolchain to latest, then `lint + test + sec` (see `docs/dependencies_and_plugins.md` §5)          | ✅ now                      |
| `make clean`        | Remove `bin/` and `web/dist/*`                                                                                          | ✅ now                      |
| `make all`          | Alias for `make build`                                                                                                  | ✅ now                      |
| `make fake-soloist` | Start the fake Soloist WebSocket for local work without Spotify                                                         | ⏳ M1 (stub today)          |
| `make dev`          | Hub against local Soloist + Vite dev server with API proxy                                                              | ⏳ M3 (stub today)          |
| `make e2e`          | Playwright end-to-end tests against a fake Soloist                                                                      | ⏳ M4 (stub today)          |

Frontend-only shortcuts (from `web/`): `bun run dev`, `bun run build`,
`bun run test`, `bun run lint`, `bun run check`, `bun run format`.

## Running the hub

| Mode                                                                         | Milestone | Status                        |
| ---------------------------------------------------------------------------- | --------- | ----------------------------- |
| `./bin/soloist-hub --version/--help`                                         | M0        | ✅ works today                |
| `soloist-hub watch` (live terminal view)                                     | M1        | Planned                       |
| `soloist-hub stats                                                           | history   | data` (listening history CLI) | M2    | Planned |
| `soloist-hub serve` (HTTPS gateway + embedded dashboard on `127.0.0.1:8443`) | M3        | Planned                       |
| `make dev` (hub + Vite dev server with proxy to `https://127.0.0.1:8443`)    | M3        | Planned                       |
| `soloist-hub token create                                                    | list      | revoke`, `pair`, `cert init   | issue | revoke` | M3 (certs M6) | Planned |
| `make fake-soloist`, `make e2e`                                              | M1 / M4   | Planned                       |
| `soloist-hub doctor` (hash log, expiry, sandbox score, port exposure)        | M6        | Planned                       |

Until M3 there is nothing to serve: control playback with the Spotify apps
(Soloist still registers as a Spotify Connect device) and inspect Soloist
with `soloist ctl -w 127.0.0.1:9090 now --json`.

## API overview (planned, M3+)

The gateway binds `127.0.0.1:8443` (TLS 1.3) by default; LAN/VPN exposure is
opt-in. Clients never talk to Soloist directly — they send **allowlisted
commands** and the hub constructs the frame.

| Method | Path                      | Scope       | Purpose                                      |
| ------ | ------------------------- | ----------- | -------------------------------------------- |
| GET    | `/api/v1/health`          | none        | Liveness only (no details)                   |
| GET    | `/api/v1/status`          | `read`      | Hub + upstream + Soloist build expiry        |
| GET    | `/api/v1/state`           | `read`      | Current playback snapshot                    |
| GET    | `/api/v1/queue?limit=`    | `read`      | Queue (≤ 80 entries)                         |
| GET    | `/api/v1/events`          | `read`      | SSE stream (snapshot first, then deltas)     |
| POST   | `/api/v1/commands`        | per command | `{ "command": "skip_next", "args": {…} }`    |
| GET    | `/api/v1/history`         | `read`      | Paged listening history                      |
| GET    | `/api/v1/stats/*`         | `read`      | Top tracks/artists, hours, skip rate         |
| GET    | `/api/v1/search?q=&type=` | `search`    | Spotify Web API search proxy (M5)            |
| POST   | `/api/v1/intent`          | `control`   | `{ "text": "play lofi beats" }` (M5)         |
| POST   | `/api/v1/session`         | —           | Exchange token/pairing code → session cookie |
| \*     | `/api/v1/admin/*`         | `admin`     | Tokens, certs, audit read                    |

Command scopes: `play`, `pause`, `skip_next`, `skip_prev`, `seek`,
`set_shuffle`, `set_repeat_*`, `add_to_queue` → `control`; `set_volume` →
`volume` (separate scope, hub-enforced ceiling); `activate`/`deactivate` →
`admin`; anything else is rejected and audited. Authoritative table:
[`docs/architecture.md`](docs/architecture.md) §3.6.

## Security model

Security is the reason this project exists: Soloist's WebSocket has **no**
authentication, authorization, TLS, Origin validation or CSRF protection.
soloist-hub adds them. Highlights (full threat model: [`docs/security.md`](docs/security.md)):

- **Loopback always:** Soloist stays on `127.0.0.1:9090`; the hub is its only
  intended client. No code path proxies raw client frames to Soloist.
- **Authenticated HTTPS gateway:** TLS 1.3, `Host` allowlist (DNS-rebinding
  defence), strict CSP, `Secure; HttpOnly; SameSite=Strict` session cookies
  - CSRF token + Origin checks, scoped opaque tokens (`shub_…`, stored
    hashed), optional mTLS for `admin` over LAN.
- **Safety rails:** per-identity token-bucket rate limits, configurable
  volume ceiling, audit log for every command/auth/admin action.
- **Secrets hygiene:** `spak_…` keys, `shub_…` tokens, cookies, CSRF tokens
  and OAuth codes are never logged, printed, returned in errors or committed
  (`gitleaks` pre-commit + CI, redaction helpers in `internal/logx`).
- **Supply chain:** pinned versions everywhere (Go toolchain, `bun.lock`,
  SHA-pinned Actions), `make sec` gate, empty `trustedDependencies`,
  Renovate with release cool-downs. See
  [`docs/dependencies_and_plugins.md`](docs/dependencies_and_plugins.md).
- **Residual risks are documented, not hidden** (`docs/security.md` §10) —
  chiefly that any local process can still reach Soloist's loopback socket
  directly on a shared host (accepted single-user assumption).

Every new endpoint requires a scope check, a rate-limit class, an audit
entry, and tests for 401/403/429 (`AGENTS.md` hard rule 3).

## Configuration & filesystem layout (target, M3+)

Design targets from [`docs/architecture.md`](docs/architecture.md) §5 — not
all of these exist yet (`soloist-hub serve` lands in M3):

| Path                                            | Contents                                           | Exists today |
| ----------------------------------------------- | -------------------------------------------------- | ------------ |
| `~/.config/soloist/soloist.env` (0600)          | `SOLOIST_API_KEY=spak_…` for `soloist.service`     | ✅ M0        |
| `~/.local/share/soloist-hub/soloist-hashes.log` | TOFU SHA-256 log of Soloist downloads              | ✅ M0        |
| `~/.config/soloist-hub/config.toml`             | Hub config (TOML + env overrides)                  | ⏳ M3        |
| `~/.local/share/soloist-hub/hub.db`             | SQLite: tracks, plays, tokens, sessions, audit_log | ⏳ M2/M3     |
| `~/.local/share/soloist-hub/tls/` (0700/0600)   | Private CA, server/client certs and keys           | ⏳ M3/M6     |

## Deployment

| Unit                  | Purpose                                                | Status                                 |
| --------------------- | ------------------------------------------------------ | -------------------------------------- |
| `soloist.service`     | Soloist daemon, fixed `--ws 127.0.0.1:9090`, sandboxed | ✅ M0 — see `deploy/systemd/README.md` |
| `soloist-hub.service` | The hub (`After=`/`Wants=` soloist)                    | ⏳ M3                                  |

Soloist sandboxing (from `docs/security.md` §6): `NoNewPrivileges`,
`PrivateTmp`, `ProtectSystem=strict`, `ProtectHome=read-only`,
`UMask=0077`, restricted address families, `RestartPreventExitStatus=10`.
Verify yours with `systemd-analyze --user security soloist`.

Network exposure, when the gateway exists: default loopback only. Prefer
reaching the host over Tailscale/WireGuard; on LAN bind `0.0.0.0:8443` and
open `8443/tcp` only in firewalld's `home`/`trusted` zone — never port-forward
to the internet, and never bind Soloist's WebSocket beyond `127.0.0.1`
(`docs/security.md` §5).

## Repository layout

```
cmd/soloist-hub/      CLI entry (serve, token, pair, cert, doctor, stats, history, data, watch)
internal/upstream/    Soloist WS client (+ fakesoloist/ test server, fixtures/)
internal/bus/         typed pub/sub
internal/state/       snapshot + position interpolation
internal/logger/      play sessioniser
internal/store/       SQLite + migrations/*.sql (append-only once applied)
internal/auth/        tokens, sessions, CSRF, mTLS identity
internal/ratelimit/   token buckets
internal/audit/       audit writer
internal/api/         router, middleware, handlers, SSE, command allowlist
internal/webapi/      Spotify Web API (PKCE)
internal/intent/      text → command grammar
internal/health/      Soloist health & build expiry
internal/config/      TOML config + env overrides
internal/clock/       injected clock (no direct time.Now() in logger/state/ratelimit)
internal/logx/        log redaction helpers
web/                  Svelte 5 dashboard (built to web/dist, embedded via go:embed)
deploy/systemd/       user units (soloist.service today; soloist-hub.service in M3)
docs/                 architecture, security, ui, milestones, dependencies_and_plugins
scripts/              verify-soloist.sh, install-tools.sh
tools/versions.env    pinned dev-tool versions
```

## Documentation

| Document                                                               | What it covers                                                                         |
| ---------------------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| [`docs/architecture.md`](docs/architecture.md)                         | Goals, components, API/allowlist tables, key flows, Soloist constraints                |
| [`docs/security.md`](docs/security.md)                                 | Threat model (STRIDE), auth design, rate limits, residual risks, per-release checklist |
| [`docs/milestones.md`](docs/milestones.md)                             | M0–M6 deliverables/exit criteria + milestone-closure rules                             |
| [`docs/ui.md`](docs/ui.md)                                             | Dashboard principles, design tokens, layout                                            |
| [`docs/dependencies_and_plugins.md`](docs/dependencies_and_plugins.md) | Pinned toolchain/deps policy, security tooling, update pipeline                        |
| [`deploy/systemd/README.md`](deploy/systemd/README.md)                 | Installing/verifying Soloist and the systemd unit                                      |
| [`CHANGELOG.md`](CHANGELOG.md)                                         | Per-milestone release notes                                                            |
| [`AGENTS.md`](AGENTS.md)                                               | Contributor/agent rules, coding conventions, hard rules                                |

## Contributing

Read `AGENTS.md` before changing anything non-trivial — it is the shortest
accurate description of how to work in this repo and contains the hard
rules (loopback-only Soloist, secret redaction, scope/rate-limit/audit for
every endpoint, append-only migrations, no new dependency without
justification + a clean `make sec`).

Practical checklist:

1. Branch/PR per logical change (< ~400 lines of non-generated diff where possible).
2. Conventional Commit subject (`feat(api): …`, `fix(logger): …`, `docs: …`), lowercase, ≤ 72 chars; add a `Security:` body line whenever auth/API/upstream/deps/deployment changed.
3. `make lint test sec` green before requesting review — CI mirrors these locally-defined gates (`.github/workflows/ci.yml`).
4. New endpoint ⇒ scope + rate-limit class + audit entry + 401/403/429 tests. New Soloist command ⇒ `internal/api/commands.go` allowlist **and** `docs/architecture.md` §3.6.
5. If your change closes (or advances) a milestone, update this README — see the requirement below.

## Documentation maintenance — a requirement for every milestone

**Updating this README is a mandatory milestone-closure requirement for
every milestone (M0, M1, …, M6, and any future milestone) — not a
nice-to-have, and not deferred to a later cleanup pass.**

A milestone is **not closed** until all of the following are done, in the
same PR/series that closes it (enforced via
[`docs/milestones.md`](docs/milestones.md), which defines the
milestone-closure rule and repeats this checklist under every milestone's
exit criteria):

- [ ] This README's **status banner**, **status/roadmap table**, **quick
      start**, **command tables** and **repository layout** are reviewed
      against the finished milestone and edited where anything changed.
- [ ] Every newly working command/endpoint/config path is documented with a
      runnable example; every not-yet-implemented one is still clearly
      labelled with its target milestone (no planned feature may be written
      up as if it works).
- [ ] Prerequisites and version pins are re-checked against the sources of
      truth (`go.mod`, `tools/versions.env`, `web/package.json`, `Makefile`)
      and corrected if they moved.
- [ ] The documented build/run/verify commands are **actually executed**
      (at minimum: `make build`, the documented run/smoke commands, and
      `make lint test sec`) and the README example output matches reality.
- [ ] `CHANGELOG.md` gains the milestone's demo/release note, as already
      required by `docs/milestones.md`.
- [ ] Links to `docs/*`, `deploy/*` and internal anchors resolve, and the
      changed docs pass formatting (`bun run --cwd web check:repo`, part of
      `make lint`).

Reviewers must treat a milestone PR that closes a milestone without the
README updates above as **incomplete** and request changes. Between
milestones, fix README inaccuracies whenever a command, version or path
changes — the README must never drift from the `Makefile`, the CLI
(`cmd/soloist-hub`) or `docs/milestones.md`.

## Troubleshooting

| Symptom                                                      | Likely cause / fix                                                                                                                                   |
| ------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| `make dev` / `make e2e` / `make fake-soloist` exits non-zero | Expected today — stubs until M3 / M4 / M1 respectively. Check the message for the target milestone.                                                  |
| `soloist` service exits with code `10`                       | Expired Soloist build (90-day lifetime). Re-download from developer.spotify.com, re-run `scripts/verify-soloist.sh --install`, restart the unit.     |
| `soloist` exits with code `1`                                | Bad arguments or data dir locked (another instance running). Check `systemctl --user status soloist` / `journalctl --user -u soloist`.               |
| Device not visible in Spotify apps                           | Confirm `systemctl --user status soloist` is active and `soloist ctl -w 127.0.0.1:9090 now --json` succeeds; check the `-n` device name in the unit. |
| `gofumpt missing — run: make tools` (or similar)             | Dev tools not installed / `~/go/bin` not on `PATH`. Run `make tools`.                                                                                |
| Go toolchain errors / wrong Go version                       | `go.mod` pins `toolchain go1.27.5`; ensure `GOTOOLCHAIN=auto` (the `Makefile` sets it) and that `go` is on `PATH`.                                   |
| `bun install` lockfile errors                                | Installs use `--frozen-lockfile` (`web/bun.lock` is committed). Don't edit `package.json` versions by hand — use Bun and commit the lockfile.        |
| Something looks stale in this README                         | Please open an issue/PR — per the maintenance rule above, a stale README is a bug, and milestone closure is blocked on fixing it.                    |

## Licence & trademarks

No licence file has been added yet — please treat this repository as
all-rights-reserved until a `LICENSE` is committed (adding one is part of
the M6 release milestone). Spotify, Soloist and Spotify Connect are
trademarks of Spotify AB; this project is not affiliated with or endorsed
by Spotify, does not redistribute the Soloist binary, and does not use
Spotify logos/wordmarks as project branding. Cover art is displayed
unaltered, per Spotify's developer guidelines.
