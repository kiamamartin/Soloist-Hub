# soloist-hub

[![CI](https://github.com/kiamamartin/Soloist-Hub/actions/workflows/ci.yml/badge.svg)](https://github.com/kiamamartin/Soloist-Hub/actions/workflows/ci.yml)

A single static Go binary that is the **only intended client** of a local
[Spotify Soloist](https://developer.spotify.com) daemon's loopback WebSocket
(`ws://127.0.0.1:9090`). It turns Soloist's unauthenticated, loopback-only API
into a secure, observable, multi-client service: an authenticated HTTPS
gateway with scoped tokens, a command allowlist, rate limits and an audit
log; a personal listening history in SQLite; Spotify Web API search/intent;
and an embedded Svelte dashboard.

> Soloist itself is **not** redistributed here. Install it from
> [developer.spotify.com](https://developer.spotify.com) and verify it with
> `scripts/verify-soloist.sh` (see [Step 1](#step-1--install-and-run-soloist)).

## Contents

- [What it is — and what it is not](#what-it-is--and-what-it-is-not)
- [Architecture at a glance](#architecture-at-a-glance)
- [Prerequisites](#prerequisites)
- [Quick start](#quick-start)
- [Build & development commands](#build--development-commands)
- [Security model](#security-model)
- [Configuration & files](#configuration--files)
- [Deployment](#deployment)
- [Repository layout](#repository-layout)
- [Documentation](#documentation)
- [Contributing](#contributing)
- [Troubleshooting](#troubleshooting)
- [Licence & trademarks](#licence--trademarks)

## What it is — and what it is not

| soloist-hub is …                                                                                 | soloist-hub is not …                                      |
| ------------------------------------------------------------------------------------------------ | --------------------------------------------------------- |
| The security boundary in front of Soloist (auth, scopes, allowlist, rate limits, audit)          | A proxy that forwards raw client frames to Soloist — ever |
| A mirror of Soloist state (`internal/state`) plus a SQLite listening history (`internal/logger`) | A replacement for the Spotify apps (Connect still works)  |
| A static, cgo-free binary with an embedded dashboard (`go:embed`)                                | A multi-tenant / public hosted service                    |
| A thin adapter over the Spotify Web API for search/intent (Soloist has neither)                  | An audio player — it never touches PCM/audio              |

Design rationale, goals and non-goals: [`docs/architecture.md`](docs/architecture.md) §1.
Threat model and controls: [`docs/security.md`](docs/security.md).
Implementation sequence and deliverables: [`docs/milestones.md`](docs/milestones.md).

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

| Component             | Package                                | Responsibility                                                                             |
| --------------------- | -------------------------------------- | ------------------------------------------------------------------------------------------ |
| CLI entry point       | `cmd/soloist-hub`                      | `serve`, `token`, `pair`, `cert`, `doctor`, `stats`, `history`, `data`, `watch`            |
| Soloist WS client     | `internal/upstream`                    | Single connection, reconnect/backoff, resync, typed event decode (+ fake server for tests) |
| Event bus             | `internal/bus`                         | Typed pub/sub with bounded per-subscriber buffers                                          |
| State mirror          | `internal/state`                       | Materialised snapshot + position interpolation                                             |
| Listening logger      | `internal/logger`, `internal/store`    | Play sessioniser → SQLite (tracks, plays, tokens, sessions, audit)                         |
| Auth                  | `internal/auth`                        | Hashed tokens, scopes, session cookies + CSRF, mTLS identity                               |
| Rate limiting / audit | `internal/ratelimit`, `internal/audit` | Token buckets per identity/class; append-only audit writer                                 |
| Gateway API           | `internal/api`                         | HTTPS router, middleware chain, SSE stream, command allowlist                              |
| Web API / intent      | `internal/webapi`, `internal/intent`   | Spotify Web API (PKCE) search; deterministic text→command grammar                          |
| Health                | `internal/health`                      | Soloist reachability, build-expiry countdown (90-day builds, exit code 10)                 |
| Dashboard             | `web/`                                 | Svelte 5 + Vite + TypeScript, built to `web/dist`, embedded via `go:embed`                 |

Full component design: [`docs/architecture.md`](docs/architecture.md) §3.
UI design: [`docs/ui.md`](docs/ui.md).

## Prerequisites

| Requirement          | Version / notes                                                                                                                                                                                                                                                                                                                    |
| -------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Operating system     | Linux with systemd user units (developed on Fedora). Soloist itself is x86-64.                                                                                                                                                                                                                                                     |
| Go                   | **1.27.x** — pinned by `go.mod` (`go 1.27`, `toolchain go1.27.5`). `GOTOOLCHAIN=auto` (set by the `Makefile`) downloads the pinned toolchain automatically; no separate install matters as long as `go` is on `PATH`.                                                                                                              |
| Bun                  | **1.4.5** (pinned in `tools/versions.env`) — package manager/script runner for `web/` only. Install the checksum-verified release zip from github.com/oven-sh/bun/releases onto `PATH` (`~/.local/bin`); never pipe an install script into a shell. See [`docs/dependencies_and_plugins.md`](docs/dependencies_and_plugins.md) §1. |
| Node.js              | Current **LTS** — needed only for the Playwright test runner; everything else runs under Bun.                                                                                                                                                                                                                                      |
| Soloist daemon       | Downloaded manually from [developer.spotify.com](https://developer.spotify.com) (never scripted, never redistributed) plus a Spotify Premium account / Soloist API key (`spak_…`). Verified via Step 1 below.                                                                                                                      |
| Dev tools (lint/sec) | `gofumpt`, `staticcheck`, `govulncheck`, `gosec`, `osv-scanner`, `gitleaks`, `golangci-lint` — installed at pinned versions by `make tools` into `~/go/bin`.                                                                                                                                                                       |

## Quick start

### Step 0 — Clone and install tools

```bash
git clone https://github.com/kiamamartin/Soloist-Hub.git
cd Soloist-Hub            # or your local checkout name

make tools                # pinned Go dev tools → ~/go/bin (ensure it is on PATH)
```

### Step 1 — Install and run Soloist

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
systemd-analyze --user security soloist      # sandbox score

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

```bash
./bin/soloist-hub --version   # print the embedded version
./bin/soloist-hub --help      # print usage
./bin/soloist-hub watch [--ws 127.0.0.1:9090]   # live terminal view of playback state
```

`watch` mirrors Soloist state in the terminal (track, interpolated
progress, volume/options, queue) and reconnects automatically. Without a
real Soloist nearby, `make fake-soloist` serves a fake daemon on
`127.0.0.1:19090` replaying recorded fixtures — point `watch` at it with
`--ws 127.0.0.1:19090`.

Playback is controlled from the Spotify apps (Soloist registers as a Spotify
Connect device) and inspected with
`soloist ctl -w 127.0.0.1:9090 now --json`. Additional hub commands and run
modes are specified in [`docs/milestones.md`](docs/milestones.md) and
[`docs/architecture.md`](docs/architecture.md) §3.6.

## Build & development commands

All tasks are driven by the [`Makefile`](Makefile). A change is **not done**
until `make lint test sec` passes.

| Command             | What it does                                                                                                            |
| ------------------- | ----------------------------------------------------------------------------------------------------------------------- |
| `make build`        | Web build (`bun install --frozen-lockfile` + Vite) + static Go binary → `./bin/soloist-hub`                             |
| `make web-build`    | Build only the Svelte frontend into `web/dist`                                                                          |
| `make test`         | `go test -race ./...` (host-only `CGO_ENABLED=1`; the shipped binary stays `CGO_ENABLED=0`) + web unit tests (`vitest`) |
| `make lint`         | `gofumpt -l -d`, `go vet`, `staticcheck`, `golangci-lint`, ESLint, `svelte-check`, Prettier repo check                  |
| `make sec`          | `govulncheck`, `gosec`, `osv-scanner`, `gitleaks`, `bun audit --audit-level=high`                                       |
| `make tools`        | Install pinned dev tools from `tools/versions.env` into `~/go/bin`                                                      |
| `make deps-update`  | Bump Go + web deps & toolchain to latest, then `lint + test + sec` (see `docs/dependencies_and_plugins.md` §5)          |
| `make clean`        | Remove `bin/` and `web/dist/*`                                                                                          |
| `make all`          | Alias for `make build`                                                                                                  |
| `make fake-soloist` | Serve a fake Soloist WebSocket on `127.0.0.1:19090` replaying fixtures (local dev without Spotify)                      |

`make lint` and `make sec` need `make tools` first. Frontend-only shortcuts
(from `web/`): `bun run dev`, `bun run build`, `bun run test`, `bun run lint`,
`bun run check`, `bun run format`.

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

## Configuration & files

| Path                                            | Contents                                       |
| ----------------------------------------------- | ---------------------------------------------- |
| `~/.config/soloist/soloist.env` (0600)          | `SOLOIST_API_KEY=spak_…` for `soloist.service` |
| `~/.local/share/soloist-hub/soloist-hashes.log` | TOFU SHA-256 log of Soloist downloads          |

Hub configuration (config file, database and TLS material) is specified in
[`docs/architecture.md`](docs/architecture.md) §5 and
[`docs/security.md`](docs/security.md) §7.

## Deployment

`soloist.service` runs the Soloist daemon with a fixed
`--ws 127.0.0.1:9090`, sandboxed per `docs/security.md` §6:
`NoNewPrivileges`, `PrivateTmp`, `ProtectSystem=strict`,
`ProtectHome=read-only`, `UMask=0077`, restricted address families,
`RestartPreventExitStatus=10`. Verify yours with
`systemd-analyze --user security soloist`. Install/enable steps:
[`deploy/systemd/README.md`](deploy/systemd/README.md).

Never bind Soloist's WebSocket beyond `127.0.0.1`, and never port-forward it
to the internet. Network exposure guidance for the hub: `docs/security.md` §5.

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
deploy/systemd/       user units
docs/                 architecture, security, ui, milestones, dependencies_and_plugins
scripts/              verify-soloist.sh, install-tools.sh
tools/versions.env    pinned dev-tool versions
```

## Documentation

| Document                                                               | What it covers                                                                         |
| ---------------------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| [`docs/architecture.md`](docs/architecture.md)                         | Goals, components, API/allowlist tables, key flows, Soloist constraints                |
| [`docs/security.md`](docs/security.md)                                 | Threat model (STRIDE), auth design, rate limits, residual risks, per-release checklist |
| [`docs/milestones.md`](docs/milestones.md)                             | Roadmap: deliverables and exit criteria per milestone, and the milestone-closure rule  |
| [`docs/ui.md`](docs/ui.md)                                             | Dashboard principles, design tokens, layout                                            |
| [`docs/dependencies_and_plugins.md`](docs/dependencies_and_plugins.md) | Pinned toolchain/deps policy, security tooling, update pipeline                        |
| [`deploy/systemd/README.md`](deploy/systemd/README.md)                 | Installing/verifying Soloist and the systemd unit                                      |
| [`CHANGELOG.md`](CHANGELOG.md)                                         | Release notes                                                                          |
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
5. Keep this README accurate: if a change adds a command or changes a prerequisite, version pin or path, update the relevant section in the same PR and verify the documented commands by running them.

## Troubleshooting

| Symptom                                          | Likely cause / fix                                                                                                                                   |
| ------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| `soloist` service exits with code `10`           | Expired Soloist build (90-day lifetime). Re-download from developer.spotify.com, re-run `scripts/verify-soloist.sh --install`, restart the unit.     |
| `soloist` exits with code `1`                    | Bad arguments or data dir locked (another instance running). Check `systemctl --user status soloist` / `journalctl --user -u soloist`.               |
| Device not visible in Spotify apps               | Confirm `systemctl --user status soloist` is active and `soloist ctl -w 127.0.0.1:9090 now --json` succeeds; check the `-n` device name in the unit. |
| `gofumpt missing — run: make tools` (or similar) | Dev tools not installed / `~/go/bin` not on `PATH`. Run `make tools`.                                                                                |
| Go toolchain errors / wrong Go version           | `go.mod` pins `toolchain go1.27.5`; ensure `GOTOOLCHAIN=auto` (the `Makefile` sets it) and that `go` is on `PATH`.                                   |
| `bun install` lockfile errors                    | Installs use `--frozen-lockfile` (`web/bun.lock` is committed). Don't edit `package.json` versions by hand — use Bun and commit the lockfile.        |
| Something looks stale in this README             | Please open an issue/PR to fix it — the README must match the `Makefile` and the CLI.                                                                |

## Licence & trademarks

No licence file has been added yet — please treat this repository as
all-rights-reserved until a `LICENSE` is committed. Spotify, Soloist and
Spotify Connect are trademarks of Spotify AB; this project is not affiliated
with or endorsed by Spotify, does not redistribute the Soloist binary, and
does not use Spotify logos/wordmarks as project branding. Cover art is
displayed unaltered, per Spotify's developer guidelines.
