# soloist-hub

[![CI](https://github.com/kiamamartin/Soloist-Hub/actions/workflows/ci.yml/badge.svg)](https://github.com/kiamamartin/Soloist-Hub/actions/workflows/ci.yml)

A companion for a local [Spotify Soloist](https://developer.spotify.com/documentation/soloist)
daemon. Soloist's own WebSocket has no login, encryption or access control, so it
must stay on loopback. soloist-hub is a single static Go binary that connects to
it and:

- serves a web dashboard, for desktop and phone, with live playback, controls,
  queue, history, statistics and access management
- searches Spotify and runs text like `play album kid a` or `volume 30`
- serves the HTTPS API behind it, with scoped tokens, rate limits, a volume
  ceiling and an audit log
- records your listening history to a local SQLite database, and lists, ranks,
  exports and deletes it
- shows what is playing, live in the terminal

![The dashboard: changing track and volume by typing, then the queue, statistics and history](docs/demo.webp)

```
Spotify apps ──Spotify Connect──► soloist daemon ──► PipeWire ──► speakers
                                        │
                                        │ ws://127.0.0.1:9090 (loopback only)
                                        ▼
browser, curl ──HTTPS :8443──────► soloist-hub ──► terminal
                                        │
                                        ▼
                                 hub.db (SQLite)
```

## Requirements

- Linux with systemd user units (developed on Fedora), or with Docker for the hub
- Soloist, installed and running: see [`deploy/systemd/README.md`](deploy/systemd/README.md).
  It needs Spotify Premium and is not distributed here.
- `openssl`, only to issue client certificates (included in the Docker image)
- To build without Docker: Go (the pinned 1.27 toolchain is downloaded automatically) and
  Bun 1.4.5 ([how to install it](docs/dependencies_and_plugins.md#1-toolchains))

## Install a release

Releases are for x86-64 and built, scanned and signed by GitHub Actions. Download
the `.tar.gz` and its `.sigstore.json` from the
[releases page](https://github.com/kiamamartin/Soloist-Hub/releases), then check
them with [cosign](https://docs.sigstore.dev/cosign/system_config/installation/):

```bash
VERSION=1.0.0
FILE=soloist-hub-$VERSION-linux-amd64.tar.gz
cosign verify-blob "$FILE" --bundle "$FILE.sigstore.json" \
  --certificate-identity "https://github.com/kiamamartin/Soloist-Hub/.github/workflows/release.yml@refs/tags/v$VERSION" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
tar -xzf "$FILE" && cd "${FILE%.tar.gz}"
```

Then set up [Soloist](deploy/systemd/README.md#soloistservice-m0) and the
[hub's service](deploy/systemd/README.md#soloist-hubservice). Each release also has
SBOMs (`.spdx.json`) and SLSA provenance
(`gh attestation verify "$FILE" --repo kiamamartin/Soloist-Hub`), and
`make dist VERSION=…` at its tag rebuilds the same file, byte for byte.

## Run it with Docker

The hub can run in a container, on Linux with Docker Engine and the Compose
plugin (not Docker Desktop). Soloist is not in the image, so first
[install it on the same machine](deploy/systemd/README.md#soloistservice-m0).
Don't run the hub's systemd service as well.

```bash
git clone https://github.com/kiamamartin/Soloist-Hub.git
cd Soloist-Hub
echo "SOLOIST_BIN=$(readlink -f ~/.local/bin/soloist)" > .env   # optional: shows when Soloist expires
docker compose up -d --build

# the CA certificate, and a login code valid once within 5 minutes
docker compose cp hub:/home/hub/.local/share/soloist-hub/tls/ca.crt .
docker compose exec hub soloist-hub pair --name browser --scopes read,control,volume,search,admin
```

Import `ca.crt` into your browser as a certificate authority, open
<https://localhost:8443> and enter the code.

| In the rest of this README             | With Docker                                         |
| -------------------------------------- | --------------------------------------------------- |
| `./bin/soloist-hub …`                  | `docker compose exec hub soloist-hub …`             |
| `cert init`, or restarting the service | `docker compose up -d --force-recreate`             |
| `cert issue`                           | `docker compose run --rm cert cert issue …`         |
| `~/.config/soloist-hub/config.toml`    | `deploy/docker/config/config.toml`                  |
| `~/.local/share/soloist-hub/`          | The `soloist-hub_data` volume; `down -v` deletes it |
| `doctor`                               | Not available: it checks the systemd setup          |

To update, run `git pull` and `docker compose up -d --build`. Phone access,
client certificates and the rest: [`deploy/docker/README.md`](deploy/docker/README.md).

## Build from source

```bash
git clone https://github.com/kiamamartin/Soloist-Hub.git
cd Soloist-Hub
make build                  # → ./bin/soloist-hub
./bin/soloist-hub watch     # Ctrl+C to quit
```

No Soloist at hand? Run `make fake-soloist` in one terminal and
`./bin/soloist-hub watch --ws 127.0.0.1:19090` in another.

## Usage

| Command                                                   | What it does                                                       |
| --------------------------------------------------------- | ------------------------------------------------------------------ |
| `serve [--ws ADDR]`                                       | Record history and run the gateway until stopped                   |
| `cert init`                                               | Create or renew the gateway's TLS certificate                      |
| `cert issue --name NAME [--out FILE.p12]`                 | Client certificate, for `admin` from another device                |
| `cert list`, `cert revoke ID`                             | Review and withdraw client certificates                            |
| `doctor [--notify]`                                       | Check the installation; `--notify` reports problems on the desktop |
| `token create --name NAME [--scopes read] [--days 0]`     | New API token, shown once; 0 days = never expires                  |
| `token list`, `token revoke ID`                           | Review and withdraw access                                         |
| `pair --name NAME [--scopes read]`                        | One-time login code, valid for 5 minutes                           |
| `watch [--ws ADDR]`                                       | Live view of track, progress, volume and queue                     |
| `history [--limit 20]`                                    | Recent plays, newest first                                         |
| `stats top [--days 30] [--by track\|artist] [--limit 10]` | Most played tracks or artists                                      |
| `data export [--format csv\|json]`                        | Write the whole history to stdout                                  |
| `data purge --yes`                                        | Permanently delete the history (stop `serve` first)                |

History is only recorded while `serve` is running. `serve` runs in the foreground,
reconnects if Soloist restarts, and picks up an unfinished track when restarted.
To run it in the background, install the
[systemd unit](deploy/systemd/README.md#soloist-hubservice).

| File                                    | Contents                                                                                                  |
| --------------------------------------- | --------------------------------------------------------------------------------------------------------- |
| `~/.local/share/soloist-hub/hub.db`     | History, token hashes and audit log (`--db` or `$XDG_DATA_HOME` to change)                                |
| `~/.local/share/soloist-hub/tls/`       | Private CA and server certificate                                                                         |
| `~/.local/share/soloist-hub/webapi.key` | Encrypts the Spotify login in `hub.db`; created on first connect                                          |
| `~/.config/soloist-hub/config.toml`     | Optional: `listen`, `allowed_hosts`, `max_volume`, `spotify_client_id`, `ntfy_url` (`--config` to change) |

## Checking the installation

`soloist-hub doctor` checks how long your Soloist build still works, that its
binary is one you verified, that both services run in their sandbox, that
Soloist's port is closed to the network, and that certificates and file
permissions are in order. It changes nothing, and exits with 1 if a check fails.

```
ok    soloist       2.0.0.27 expires on 2027-03-14, in 88 days
ok    soloist port  9090 is open on this machine only
…
```

A [daily timer](deploy/systemd/README.md#get-told-about-problems) can run it and
notify you, on the desktop or through [ntfy](https://ntfy.sh).

## Dashboard

The dashboard is part of the binary. `serve` offers it once there is a
certificate:

```bash
./bin/soloist-hub cert init
./bin/soloist-hub serve                      # or restart the systemd unit

# in another terminal: a login code, valid once within 5 minutes
./bin/soloist-hub pair --name browser --scopes read,control,volume,search,admin
```

1. Import `~/.local/share/soloist-hub/tls/ca.crt` into your browser as a
   certificate authority. Without it, the browser warns about the connection.
2. Open <https://localhost:8443> and enter the code.

To add a phone, [make the hub reachable](deploy/systemd/README.md#reach-it-from-a-phone),
then create a code under **Access** and scan the QR code.

| View     | Shows                                                                                                    |
| -------- | -------------------------------------------------------------------------------------------------------- |
| Stage    | Cover, progress, transport, shuffle, repeat and volume; on desktop also what's next and the event stream |
| Queue    | What played, what plays and up to 80 coming entries                                                      |
| Stats    | Listening per day and by hour, top tracks, albums and artists, for a week, month or year                 |
| History  | Every play, with search and a filter for skipped ones                                                    |
| Device   | Connection, Soloist build and the days until it expires, raw state                                       |
| Access   | Pairing codes, tokens, sessions, client certificates and the audit log; needs `admin`                    |
| Settings | Your scopes, the Spotify connection for search, the volume ceiling and log out                           |

Controls your scopes don't cover are unavailable. Keys: `Space` plays or pauses,
`←` `→` seek, `Shift` + `←` `→` skip, `↑` `↓` change the volume on the Stage, `S`
shuffles and `R` repeats. `/` or `Ctrl` + `K` opens search and commands.

### Admin from another device

`admin` works freely on the hub's machine. Anywhere else it also needs a client
certificate, so a stolen code or token alone can't hand out access:

```bash
./bin/soloist-hub cert issue --name phone --out phone.p12
```

Install the file on the device with the password shown, then delete it here. Give
the device `admin` with a pairing code, as usual. The browser asks which
certificate to use. `curl` takes `--cert-type P12 --cert phone.p12:PASSWORD`.

## Search and text commands

Commands like `next` or `volume 30` work right away. Soloist can't search, so
`play <something>` uses Spotify's Web API, which needs an app of your own:

1. Create an app in the [developer dashboard](https://developer.spotify.com/dashboard)
   (free; its owner needs Spotify Premium). Choose **Web API**, and register this
   redirect URI exactly: `https://127.0.0.1:8443/oauth/callback`
2. Put its client ID in `~/.config/soloist-hub/config.toml` and restart the hub.
   There is no client secret to store.

   ```toml
   spotify_client_id = "your 32-character client ID"
   ```

3. On the hub's machine, open the dashboard, go to **Settings** and choose
   **Connect Spotify**. Your browser must trust the hub's CA for `127.0.0.1` too.

The hub asks for no permissions on your account. Spotify ends every connection
after 180 days; Settings shows the date, and connecting again takes one click.

| Text                                                                       | Does                            |
| -------------------------------------------------------------------------- | ------------------------------- |
| `play <name>`, `play album\|artist\|playlist\|track\|show\|episode <name>` | Plays the best match            |
| `queue <name>`                                                             | Queues a track                  |
| `pause`, `resume`, `next`, `back`                                          | Transport                       |
| `volume 30`, `volume up`, `volume down`                                    | Volume, within the usual limits |
| `shuffle on\|off`, `repeat track\|context\|off`                            | Modes                           |
| `what's playing`                                                           | Answers                         |
| anything else                                                              | Searches                        |

## Using the API

The gateway starts with `serve` once there is a certificate. Without one, `serve`
only records history; it never falls back to plain HTTP.

```bash
./bin/soloist-hub cert init
./bin/soloist-hub token create --name laptop --scopes read,control,volume
./bin/soloist-hub serve                      # or restart the systemd unit

# in another terminal
read -rs TOKEN                               # paste the shub_… token
hub() { curl --cacert ~/.local/share/soloist-hub/tls/ca.crt -H "Authorization: Bearer $TOKEN" "$@"; }

hub https://localhost:8443/api/v1/state
hub -N https://localhost:8443/api/v1/events  # live stream
hub https://localhost:8443/api/v1/commands -H 'Content-Type: application/json' \
  -d '{"command":"set_volume","args":{"volume":40}}'
hub https://localhost:8443/api/v1/intent -H 'Content-Type: application/json' \
  -d '{"text":"next"}'
hub 'https://localhost:8443/api/v1/search?q=kid+a&type=album'   # needs the search scope
```

| Scope     | Allows                                                                                                                                                                                    |
| --------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `read`    | State, queue, live events, history, statistics, status                                                                                                                                    |
| `control` | `play`, `pause`, `skip_next`, `skip_prev`, `seek`, `set_shuffle`, `set_repeat_context`, `set_repeat_track`, `add_to_queue`                                                                |
| `volume`  | `set_volume`, up to the ceiling and at most 20 higher per call                                                                                                                            |
| `admin`   | `activate`, `deactivate`, tokens, sessions, pairing codes, certificates, audit log. From another device it also needs a client certificate. Admin tokens may raise the volume in one step |
| `search`  | Search Spotify; with `control`, also `play …` and `queue …` as text                                                                                                                       |

Scopes don't include each other, so give each client only what it needs. A
command's reply says whether a state change confirmed it, because Soloist's own
acknowledgement only means "received".

All endpoints, parameters and reply formats: [`docs/architecture.md`](docs/architecture.md)
§3.6. Reaching the hub from a phone: [`deploy/systemd/README.md`](deploy/systemd/README.md#reach-it-from-a-phone).

## How it works

```
Soloist ──frames──► upstream ──typed events──► bus ──► state  ──► watch
                        ▲                       ├────► logger ──► store (hub.db)
                        │                       └────► api ◄──HTTPS── clients
                        └──── allowlisted commands ─────┘
```

| Package             | Role                                                                                          |
| ------------------- | --------------------------------------------------------------------------------------------- |
| `internal/upstream` | The one WebSocket client: reconnects, decodes frames, patches granular events into a snapshot |
| `internal/bus`      | Typed in-process pub/sub with a bounded buffer per subscriber                                 |
| `internal/state`    | Latest snapshot, with the playback position interpolated to now                               |
| `internal/logger`   | Turns the event stream into plays, and checkpoints the one in progress                        |
| `internal/api`      | HTTPS gateway: checks, routes, command allowlist, SSE                                         |
| `internal/auth`     | Tokens, sessions, pairing codes and certificates                                              |
| `internal/intent`   | Fixed grammar that turns a line of text into a command                                        |
| `internal/webapi`   | Spotify Web API: PKCE login, token refresh, search                                            |
| `internal/store`    | SQLite (pure Go, WAL) with embedded, append-only migrations                                   |
| `web`               | Svelte 5 dashboard, built by Vite and embedded with `go:embed`                                |

### Mirroring Soloist

- **Snapshots and deltas.** Soloist sends a full `playback_state` only on
  connect, on request and on broad changes. Everything else arrives as small
  events (`track_changed`, `playback_changed`, `position_sync`,
  `options_changed`, `device_changed`, …). The client folds each one into the
  last snapshot, so every event on the bus carries the complete playback state.
- **Reconnecting.** Retries back off from 250 ms to 30 s, plus up to 50 % jitter,
  and start over after each successful connection. Cached state is never trusted
  across a reconnect: the hub asks for `get_state` and `get_queue` again.
- **Position.** Soloist reports an anchor rather than a ticking position, so the
  hub computes `position_ms + (now − timestamp_ms) × speed`, clamped to the
  track length. Nothing is polled.
- **Limits.** Frames are capped at 1 MiB. Unknown event types are counted and
  skipped, so a newer Soloist build doesn't break the hub.

### Keeping the dashboard honest

- **One stream.** Everything about playback comes from server-sent events. Each
  connection starts with a full snapshot, repeated every 20 s, so a dropped
  stream repairs itself.
- **Progress** is interpolated in the browser from the same anchor, corrected
  for the difference between its clock and the hub's.
- **Commands** are sent one at a time, in the order pressed. Only play/pause
  changes on screen at once; everything else waits for Soloist's event.
- **Colour** comes from the cover, sampled in the browser and darkened until
  white text stays readable. The cover itself is shown unaltered.

### Deciding what counts as a play

| Outcome     | Rule                                                             |
| ----------- | ---------------------------------------------------------------- |
| `played`    | Heard for 30 s or half the track, whichever comes first          |
| `completed` | Reached the last 5 s                                             |
| `skipped`   | Another track started before either of those                     |
| `partial`   | Neither, for example joined mid-track or moved to another device |
| not logged  | Heard for less than 1 s                                          |

Listened time is wall-clock time while this device is playing, corrected by the
positions Soloist reports. Seeking adds nothing by itself, and no stretch can
earn more than the rest of the track. After a dropped connection, a hub restart
or system sleep, only what the new position proves was played is credited.

The play in progress is saved on every change and every 30 s, so a restart
continues the same row. `(track_uri, started_at)` is unique, which makes retried
writes harmless, and a lock file stops a second `serve` from logging twice.

Full rules and the database schema: [`docs/architecture.md`](docs/architecture.md)
§3.4 and §3.5.

## Security

Every request passes the same checks, in this order:

1. **Host allowlist**, against DNS rebinding
2. **Origin and `Sec-Fetch-Site`**, against other websites
3. **Credential**: a bearer token, or a session cookie (`Secure`, `HttpOnly`, `SameSite=Strict`)
4. **CSRF token**, for changes made with a cookie
5. **Rate limit** per token. Five failed logins in a minute lock out that address, for longer each time.
6. **Scope**
7. **Audit log**, for refusals too

Beyond that:

- **Transport:** TLS 1.3 only, with a private CA that can only vouch for private
  names and addresses.
- **Secrets:** tokens are stored as SHA-256 hashes, and anything that looks like
  a key or token is redacted from logs.
- **Browser:** a strict Content Security Policy allows no inline scripts and no
  third party except Spotify's cover images.
- **Spotify login:** Authorization Code with PKCE and no scopes. The refresh
  token is encrypted, and only the hub ever sees it.
- **Commands:** client JSON is never forwarded. The hub checks each command
  against an allowlist and builds the Soloist frame itself.
- **Exposure:** the gateway listens on loopback unless you configure otherwise,
  and the hub refuses a Soloist address that isn't loopback.
- **Admin:** from another device it takes a client certificate as well as the token.
- **Sandbox:** the systemd unit hides your home directory, the Soloist API key
  and the CA key from the hub.

One gap remains by design: any program on this machine can still talk to
Soloist's WebSocket directly. The threat model and accepted risks are in [`docs/security.md`](docs/security.md).

## Troubleshooting

| Symptom                                                   | Fix                                                                               |
| --------------------------------------------------------- | --------------------------------------------------------------------------------- |
| `watch` stays on "reconnecting…"                          | Check that Soloist is running: `systemctl --user status soloist`                  |
| `soloist` stopped with exit code 10                       | The build expired after 90 days; [install a new one](deploy/systemd/README.md)    |
| `soloist` stopped with exit code 1                        | Bad arguments, or another instance is running: `journalctl --user -u soloist`     |
| `another soloist-hub is already using this database`      | `serve` is already running; stop it or use a different `--db`                     |
| `gateway disabled: no TLS certificate` in the log         | Run `soloist-hub cert init`, then restart `serve`                                 |
| `Unknown host` (421)                                      | Add the name or IP you use to `allowed_hosts`, run `cert init` again and restart  |
| The browser says the connection isn't private             | Import `ca.crt` as a certificate authority ([Dashboard](#dashboard))              |
| The dashboard answers "not found"                         | The binary was built without it: use `make build`, not `go build`                 |
| Spotify says `Invalid redirect URI`                       | Register `https://127.0.0.1:8443/oauth/callback` exactly, with your `listen` port |
| Search "isn't connected"                                  | **Settings → Connect Spotify**; needed again after 180 days                       |
| 403 on admin endpoints from another device                | Install a [client certificate](#admin-from-another-device) there                  |
| A device with an expired client certificate can't connect | Remove the certificate from the device, or issue a new one                        |
| `gofumpt missing` or `govulncheck missing`                | Run `make tools`                                                                  |

## Development

```bash
make tools           # pinned linters and scanners → ~/go/bin
make lint test sec   # must pass before a change is done (sec also needs uv or pipx)
make fake-soloist    # fake daemon on 127.0.0.1:19090, replaying recorded frames
make dev             # dashboard with hot reload on :5173, using the hub running on :8443

# browser tests: the real binary against a fake Soloist (needs Node 22.5 or newer)
(cd web && node node_modules/@playwright/test/cli.js install --only-shell chromium)   # once, after make build
make e2e

make dist VERSION=1.0.0   # release tarball in dist/
```

- The shipped binary is static (`CGO_ENABLED=0`); only the race-enabled tests
  need cgo.
- Time comes from an injected clock (`internal/clock`), and the logger tests run
  in `testing/synctest`, so hours of listening are simulated instantly.
- Endpoints live in one table (`routes` in `internal/api/handlers.go`). The
  tests walk it and check 401, 403, 429 and the audit entry for each, so a new
  endpoint is covered as soon as it is listed.
- The sessioniser (`internal/logger/session.go`) is pure: events in, plays out.
  Add a row to its table test for any new edge case.
- The browser tests use a temporary database and their own ports, so they never
  touch your Soloist or history. Every page must load without console or CSP
  errors, request nothing from third parties, and fit a 360 px phone. The main
  views are also checked for accessibility with axe.
- Frames in `internal/upstream/fixtures/` were recorded from a real daemon and
  scrubbed of personal data.

## Contributing

Start with [`AGENTS.md`](AGENTS.md): commands, repository map, conventions and
hard rules, for humans too. Design docs are in [`docs/`](docs), and release
notes in [`CHANGELOG.md`](CHANGELOG.md).

## Licence

[MIT](LICENSE). Releases include the licences of the software they contain, in
`THIRD_PARTY_LICENSES.txt`. Soloist is Spotify's own and is not covered or
included. Spotify and Soloist are trademarks of Spotify AB. This project is not
affiliated with or endorsed by Spotify.
