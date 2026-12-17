# soloist-hub — Architecture

> One process that owns the connection to Spotify Soloist and turns its unauthenticated,
> loopback-only WebSocket into a secure, observable, multi-client service.

## 1. Goals

| #   | Goal                                                   | Delivered by                                              |
| --- | ------------------------------------------------------ | --------------------------------------------------------- |
| G1  | Control Soloist from a phone / another room **safely** | Gateway API (auth, scopes, allowlist, rate limits, audit) |
| G2  | Keep a personal listening history and stats            | Listening logger (SQLite)                                 |
| G3  | Search the catalog and play by text (later voice)      | Web API adapter + intent parser                           |
| G4  | See everything Soloist exposes in one place            | Embedded dashboard (Svelte)                               |

### Non-goals

- Redistributing the Soloist binary (forbidden by Spotify — the hub only _points at_ an installed `soloist`).
- Multi-tenant / public hosting. Personal Access allows sharing with up to 5 users; design for 1–5.
- Audio processing. Soloist exposes no audio data; the hub never touches PCM.

## 2. System context

```
                 ┌───────────────────────── Fedora host ─────────────────────────┐
  Phone / laptop │                                                               │
  browser / CLI ─┼─HTTPS──► soloist-hub ──ws://127.0.0.1:9090──► soloist daemon ─┼──► Spotify cloud
  (LAN or VPN)   │            │   ▲                                  │            │
                 │            │   └── SQLite (hub.db)                └─► PipeWire ─► speakers/DAC
                 │            └──HTTPS──► api.spotify.com (Web API, OAuth PKCE)  │
                 └───────────────────────────────────────────────────────────────┘
  Spotify mobile/desktop apps ──Spotify Connect──► soloist daemon (unchanged, still works)
```

Trust boundaries (detailed in `security.md`):

1. **Network → hub** (untrusted clients; everything authenticated)
2. **hub → Soloist WS** (loopback; Soloist itself has no auth — the hub is the only _intended_ client)
3. **hub → Spotify Web API** (OAuth tokens, outbound TLS)
4. **hub → disk** (SQLite, secrets, TLS keys)

## 3. Components

```
cmd/soloist-hub/            main, CLI subcommands (serve, token, cert, doctor, migrate)
internal/
  config/                   TOML config, strict validation
  upstream/                 Soloist WS client: connect, reconnect, send, decode events
  bus/                      in-process pub/sub (typed events, bounded per-subscriber buffers)
  state/                    materialised "now" model: playback, queue, device, auth, position
  logger/                   play sessioniser → store
  store/                    SQLite access, embedded SQL migrations
  auth/                     tokens (hashed), sessions (cookies), scopes, mTLS identity
  ratelimit/                token-bucket per identity + per command class
  audit/                    append-only audit log writer
  api/                      HTTP router, handlers, SSE stream, middleware chain
  webapi/                   Spotify Web API client (PKCE, refresh, search, metadata)
  intent/                   text → command parser ("play X", "queue Y", "volume 40")
  health/                   Soloist health: pid, ws reachability, build expiry
web/                        Svelte 5 + Vite dashboard → built into web/dist, embedded via go:embed
deploy/systemd/             soloist.service, soloist-hub.service (user units)
docs/                       these documents
```

### 3.1 Upstream client (`internal/upstream`)

- Connects to `ws://127.0.0.1:<port>`. Port comes from config (fixed, recommended `9090`), falling back to reading `ws.port` / `ws.addr` from Soloist's data dir (`~/.local/share/soloist` or `$STATE_DIRECTORY`).
- **Single connection**, reconnect with exponential backoff + jitter (250 ms → 30 s cap).
- After every (re)connect: expect `auth_state`, then send `get_state` and `get_queue` (limit 80) to resync — never trust cached state across a reconnect.
- Read limit on frames (e.g. 1 MiB) and strict JSON decoding into typed structs; unknown event types are counted and logged at debug, not fatal.
- A full `playback_state` arrives only on connect, on request and on broad changes. Pauses, seeks, track, device and option changes arrive as granular events (`playback_changed`, `position_sync`, `track_changed`, …), which the client folds into the last snapshot; every playback event on the bus carries the full patched playback.
- **Command correlation caveat:** Soloist's `command_result` carries only the command name (no request id) and means "dispatched", not "applied". The hub therefore:
  - serialises outbound control commands through one goroutine,
  - treats `command_result` as an ack, and
  - confirms effects by watching the resulting state events (`playback_changed`, `volume_changed`, …) with a timeout.

### 3.2 Event bus (`internal/bus`)

- Typed events (`PlaybackState`, `TrackChanged`, `PlaybackChanged`, `PositionSync`, `QueueChanged`, `VolumeChanged`, `DeviceChanged`, `ContextChanged`, `OptionsChanged`, `AuthState`, `UpstreamUp/Down`).
- Each subscriber has a bounded channel; slow subscribers are dropped (SSE clients reconnect and get a fresh snapshot). The logger subscriber is never dropped — it uses a larger buffer and blocks the bus only as a last resort, with a metric.

### 3.3 State model (`internal/state`)

- Holds the latest `playback_state` snapshot, patched by incremental events.
- Position interpolation: `pos = position_ms + (now − timestamp_ms) × speed` (speed 0 when paused).
- Exposes `Snapshot()` for API reads and SSE initial frames.

### 3.4 Listening logger (`internal/logger`)

Sessioniser turns the event stream into _plays_:

| Rule               | Value                                                                                  |
| ------------------ | -------------------------------------------------------------------------------------- |
| A play starts      | when a track is first heard playing on this device                                     |
| Listened time      | sum of wall-clock while `speed > 0`, corrected by `position_sync`                      |
| Counts as **play** | listened ≥ 30 s **or** ≥ 50 % of `duration_ms`                                         |
| Counts as **skip** | track changed before the play threshold and before the end                             |
| **Completed**      | reached the last 5 s of the track                                                      |
| Not a skip         | first seen mid-track, or ended while unobserved or elsewhere                           |
| Not recorded       | listened < 1 s                                                                         |
| Repeat one         | each round is its own play                                                             |
| Upstream drop      | only time the new position proves was played is credited                               |
| System sleep       | not counted as listening                                                               |
| Seek               | counted in `seeks`; the jump itself adds no listened time                              |
| Source             | `context` / `queue` / `autoplay` from queue entry `source`; empty if never seen queued |

The play in progress is saved to `kv` every 30 s and on every change, so restarting the hub resumes the same play instead of logging it twice. The thresholds are constants; nothing has needed them to be configurable.

Also persists track metadata (name, creators, album, cover URLs, duration, explicit) once per URI.

### 3.5 Store (`internal/store`)

SQLite (pure Go, `modernc.org/sqlite`), WAL mode, `foreign_keys=ON`, migrations embedded as SQL files and tracked in `user_version`.

```sql
tracks      (uri PK, entity_type, name, album_uri, album_name, creators_json, cover_json,
             duration_ms, explicit, first_seen_at, last_seen_at)
plays       (id PK, track_uri FK, started_at, ended_at, listened_ms, counted BOOL, completed BOOL,
             skipped BOOL, seeks, source, context_uri, device_name, UNIQUE (track_uri, started_at))
tokens      (id PK, name, hash UNIQUE, scopes, created_at, last_used_at, expires_at, revoked_at)
sessions    (id PK, token_id FK, hash UNIQUE, created_at, last_seen_at, expires_at, ua, ip)
pairing_codes(hash PK, name, scopes, expires_at)
audit_log   (id PK, at, actor, actor_kind, action, target, args_json, result, ip)
client_certs(id PK, name, fingerprint UNIQUE, created_at, not_after, revoked_at)
kv          (key PK, value)   -- open play; spotify_login (encrypted)
```

### 3.6 Gateway API (`internal/api`)

Default bind `127.0.0.1:8443` (TLS). LAN exposure is opt-in (`listen = "0.0.0.0:8443"`), see `security.md`.

| Method | Path                                         | Scope       | Rate class | Purpose                                                                             |
| ------ | -------------------------------------------- | ----------- | ---------- | ----------------------------------------------------------------------------------- |
| GET    | `/api/v1/health`                             | none        | public     | liveness only (no details)                                                          |
| POST   | `/api/v1/session`                            | none        | login      | `{"credential": …}` (token or pairing code) → session cookie + CSRF token           |
| GET    | `/api/v1/session`                            | any         | read       | own name, scopes and CSRF token                                                     |
| DELETE | `/api/v1/session`                            | any         | read       | log out                                                                             |
| GET    | `/api/v1/status`                             | `read`      | read       | hub, upstream counters, Soloist build expiry                                        |
| GET    | `/api/v1/state`                              | `read`      | read       | current snapshot                                                                    |
| GET    | `/api/v1/queue?limit=`                       | `read`      | read       | queue (≤ 80)                                                                        |
| GET    | `/api/v1/events`                             | `read`      | read       | **SSE** stream                                                                      |
| GET    | `/api/v1/history?limit=&before=&q=&skipped=` | `read`      | read       | plays, newest first; `next_before` is the cursor, `q` matches track or artist names |
| GET    | `/api/v1/stats/summary?days=`                | `read`      | read       | plays, skips, skip rate, listened time                                              |
| GET    | `/api/v1/stats/top?by=&days=&limit=`         | `read`      | read       | top `track`s, `artist`s or `album`s                                                 |
| GET    | `/api/v1/stats/daily?days=`                  | `read`      | read       | listened ms per calendar day (1–366), in the hub's time zone                        |
| GET    | `/api/v1/stats/heatmap?days=`                | `read`      | read       | listened ms by weekday (Sunday first) and hour                                      |
| POST   | `/api/v1/commands`                           | per command | by command | `{"command": "skip_next", "args": {…}}`                                             |
| GET    | `/api/v1/admin/tokens`                       | `admin`     | admin      | list tokens (never secrets)                                                         |
| POST   | `/api/v1/admin/tokens`                       | `admin`     | admin      | create a token; the secret is returned once                                         |
| DELETE | `/api/v1/admin/tokens/{id}`                  | `admin`     | admin      | revoke a token and its sessions                                                     |
| POST   | `/api/v1/admin/pairing-codes`                | `admin`     | admin      | create a pairing code; `hosts` lists the names other devices can use                |
| GET    | `/api/v1/admin/sessions`                     | `admin`     | admin      | list sessions                                                                       |
| DELETE | `/api/v1/admin/sessions/{id}`                | `admin`     | admin      | end a session                                                                       |
| GET    | `/api/v1/admin/audit?limit=&before=`         | `admin`     | admin      | audit log, newest first                                                             |
| GET    | `/api/v1/admin/certs`                        | `admin`     | admin      | list client certificates; issuing is CLI-only                                       |
| DELETE | `/api/v1/admin/certs/{id}`                   | `admin`     | admin      | revoke a client certificate                                                         |
| GET    | `/`, `/assets/{file}`                        | none        | static     | the dashboard; holds no data                                                        |
| GET    | `/api/v1/search?q=&type=&limit=`             | `search`    | search     | Spotify search: `best` match and `items`; at most 10 per type                       |
| POST   | `/api/v1/intent`                             | per command | by command | `{"text": "play lofi beats"}`, see §3.8                                             |
| POST   | `/api/v1/admin/spotify/login`                | `admin`     | admin      | start connecting Spotify; returns the URL to open                                   |
| DELETE | `/api/v1/admin/spotify`                      | `admin`     | admin      | forget the Spotify login                                                            |
| GET    | `/oauth/callback`                            | none        | login      | where Spotify sends the browser back; needs the single-use `state`                  |

Errors are `{"error": {"code", "message"}}` with a stable `code`; 429 carries `Retry-After`. Every response has an `X-Request-Id`.

**Commands** answer 202 with `confirmed` and `confirmed_by`. The hub runs one command at a time and waits up to 3 s for the state event that proves it worked; `confirmed: false` means dispatched but unproven. 502 means Soloist refused it, 503 that Soloist isn't connected (commands are never queued for later).

**SSE** sends a `snapshot` first, then `playback`, `queue`, `volume`, `device` and `connection` events. The snapshot is repeated every 20 s, which is also when the credential is checked again, so revoking a token closes its streams. Clients that fall behind are disconnected and start over.

**Command allowlist & scopes**

| Command                                                                                                                    | Scope                                                             |
| -------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------- |
| `play`, `pause`, `skip_next`, `skip_prev`, `seek`, `set_shuffle`, `set_repeat_context`, `set_repeat_track`, `add_to_queue` | `control`                                                         |
| `set_volume`                                                                                                               | `volume` (separate so a kid's/guest token can skip but not blast) |
| `activate`, `deactivate`                                                                                                   | `admin`                                                           |
| anything else                                                                                                              | rejected 400, audited                                             |

**Checks (order matters):** security headers and request id → `Host` allowlist → route → `Origin`/`Sec-Fetch-Site` (not for the dashboard's files, so links to it work) → authentication (bearer or session cookie; `admin` is dropped for a remote client without a live client certificate) → CSRF (cookie sessions, unsafe methods) → rate limit → scope → handler → audit. The client IP is the TCP peer; forwarding headers are ignored. `routes` in `internal/api/handlers.go` is the single list of endpoints, and the tests walk it, so a new endpoint can't skip these checks.

Why **SSE** for the dashboard instead of WebSocket: one-way fits the event stream, works over plain HTTP/2, reconnects automatically, and is authenticated by the same `HttpOnly` session cookie. Commands go over normal `POST` with CSRF tokens.

### 3.7 Web API adapter (`internal/webapi`)

Checked against Spotify's documentation on 2026-12-15 (Personal tier).

- **Login:** Authorization Code with PKCE, no client secret and no scopes, because search needs none. One account per hub, connected by an admin.
- **Callback:** `https://127.0.0.1:<port>/oauth/callback`. Spotify refuses `localhost`, and the `SameSite=Strict` session cookie isn't sent on the way back, so the request is authenticated by `state`: 256 random bits, single use, 10 minutes, created only by an admin's request. The browser then returns to the host name it started from, where its session is.
- **Tokens:** the refresh token is stored in `kv`, encrypted with AES-256-GCM and a key file (`webapi.key`, `0600`) beside the database. Access tokens stay in memory. Spotify replaces the refresh token on each use, so refreshes run one at a time, are not cancelled halfway, and are stored before they are used.
- **End of a login:** Spotify honours it for 180 days from connecting. `/api/v1/status` reports the date. `invalid_grant` deletes the login; outages and `429` don't.
- **Search:** tracks, albums, artists, playlists, shows and episodes, at most 10 per type, with Spotify's `best_match`. Answers are cached for 60 s. After a `429` the hub doesn't call Spotify until `Retry-After` has passed, and passes the wait on.
- Playlist contents and extra metadata are not fetched: nothing needs them yet.

### 3.8 Intent parser (`internal/intent`)

A fixed grammar, no LLM: `play [type] <query>`, `queue <query>`, `pause`/`stop`, `resume`, `next`/`skip`, `back`/`previous`, `volume <0-100|up|down>`, `shuffle [on|off]`, `repeat [off|track|context]`, `what's playing`. Anything else is a search, so `next to me` finds a song instead of skipping one.

The parser decides nothing about permissions. The API runs the result through the same function as `/commands`: allowlist, scope, rate limit, volume ceiling and audit. `play` and `queue` with a query need both `control` and `search`, and count against both budgets. An LLM or voice front-end can later call `/api/v1/intent` as just another client, with no more power than its token.

Answers carry `action` and, as it applies, the `item` picked or playing, the `command` result, or search `results`.

### 3.9 Health (`internal/health`)

- `/api/v1/status` reports whether Soloist is connected and the installed build.
- Build expiry = build timestamp from `soloist --version` + 90 days → warning at 14 days, critical at 3, `expired` when the service exits with code 10.
- The hub reads the build at start and every 6 hours, for `/status`.
- `soloist-hub doctor` (`cmd/soloist-hub/doctor.go`) checks the whole installation: build expiry, binary hash, services and their sandbox scores, open ports, certificate and file permissions. `doctor --notify` sends problems to `notify-send`, and to `ntfy_url` if set.
- Alerts come from `soloist-hub-doctor.timer`, not the hub, whose sandbox can't reach the desktop. `soloist.service` also starts the check when it fails, for example with exit code 10.

### 3.10 Dashboard (`web/`)

Svelte 5 + Vite + TypeScript, built to static assets and embedded with `go:embed`, served under `/` with a strict CSP. See `ui.md`.

- `lib/hub.svelte.ts` owns the session, the event stream and the command queue; views only read from it. `lib/api.ts` is the one place that calls `fetch`.
- `EventSource` retries dropped connections itself but gives up on a refused one, so the client reopens it, and returns to the login page on 401.
- Views are hash routes (`#/stats`). A pairing link is `https://host:8443/#/pair/CODE`: the fragment never reaches a server log, and the page removes it from the address bar and history.
- `index.html` is served `no-cache`; hashed assets are cached forever.

## 4. Key flows

**Skip from phone**

```
phone ─POST /commands {skip_next} (Bearer)─► authn ─► scope control ─► ratelimit ─► audit(pending)
      ─► upstream.Send ─► soloist ─► command_result ─► track_changed ─► bus ─► SSE + logger
      ─► audit(ok, confirmed_by=track_changed) ─► 202 to phone
```

**"play lofi beats"**

```
POST /intent ─► parse(play, "lofi beats") ─► scopes search + control ─► webapi.Search ─► best match
            ─► runCommand(play{uri}) ─► upstream.Send ─► confirm via playback events
```

## 5. Deployment

- Two **systemd user units** (`deploy/systemd/`): `soloist.service` (runs Soloist with `--ws 127.0.0.1:9090`) and `soloist-hub.service` (`After=`/`Wants=` soloist).
- Or the hub in **Docker** (`Dockerfile`, `compose.yaml`, `deploy/docker/`), built locally. It shares the host's network, because Soloist stays on loopback and because the hub tells local clients from remote ones by address. Soloist itself is never in an image.
- Configuration (all optional; unknown keys are errors):

  | Key                 | Default          | Meaning                                                               |
  | ------------------- | ---------------- | --------------------------------------------------------------------- |
  | `listen`            | `127.0.0.1:8443` | gateway address, as IP:PORT                                           |
  | `allowed_hosts`     | `[]`             | extra host names or IPs clients use; also go into the certificate     |
  | `max_volume`        | `80`             | ceiling for `set_volume`, whatever the scope                          |
  | `spotify_client_id` | none             | enables search; identifies the Spotify app and is not a secret        |
  | `ntfy_url`          | none             | `https://` ntfy topic for `doctor --notify`; treat it like a password |

- Without a certificate (`soloist-hub cert init`), `serve` runs the logger only. There is no plaintext mode.
- Paths: config `~/.config/soloist-hub/config.toml`, data `~/.local/share/soloist-hub/` (hub.db, tls/), secrets via `systemd-creds` where available.
- Targets: Fedora x86_64 now; aarch64 (Pi 4/5, Debian trixie+, glibc ≥ 2.38 for Soloist) later — the hub is a static, cgo-free Go binary so cross-compiling is trivial.

## 6. Observability

- `log/slog` JSON logs; **never** log tokens, cookies, API keys, refresh tokens, or full query strings for `/oauth/*`.
- `/api/v1/status` for humans; optional Prometheus `/metrics` on loopback only (upstream reconnects, bus drops, command latency, auth failures).

## 7. Known Soloist constraints that shape this design

- WS API has no auth/TLS/Origin checks → hub must be the security boundary, Soloist stays on loopback.
- No search, no playlist editing, `add_to_queue` tracks only → Web API fills the gap.
- `command_result` ≠ state applied → confirm via events.
- Builds expire after 90 days (exit 10) → health + alerting.
- API key only via CLI flag (visible in `ps`, upstream issue #24) → single-user host assumption, documented residual risk.
