# soloist-hub

[![CI](https://github.com/kiamamartin/Soloist-Hub/actions/workflows/ci.yml/badge.svg)](https://github.com/kiamamartin/Soloist-Hub/actions/workflows/ci.yml)

A companion for a local [Spotify Soloist](https://developer.spotify.com/documentation/soloist)
daemon. It is a single static Go binary that connects to Soloist's WebSocket and:

- shows what is playing, live in the terminal (`watch`)
- records your listening history to a local SQLite database (`serve`)
- lists, ranks, exports and deletes that history (`history`, `stats`, `data`)

It doesn't control playback; use any Spotify app for that. Planned work is in
[`docs/milestones.md`](docs/milestones.md).

```
Spotify apps ──Spotify Connect──► soloist daemon ──► PipeWire ──► speakers
                                        │
                                        │ ws://127.0.0.1:9090 (loopback only)
                                        ▼
                                   soloist-hub ──► terminal
                                        │
                                        ▼
                                 hub.db (SQLite)
```

## Requirements

- Linux with systemd user units (developed on Fedora)
- Soloist, installed and running: see [`deploy/systemd/README.md`](deploy/systemd/README.md).
  It needs Spotify Premium and is not distributed here.
- To build: Go (the pinned 1.27 toolchain is downloaded automatically) and
  Bun 1.4.5 ([how to install it](docs/dependencies_and_plugins.md#1-toolchains))

## Quick start

```bash
git clone https://github.com/kiamamartin/Soloist-Hub.git
cd Soloist-Hub
make build                  # → ./bin/soloist-hub
./bin/soloist-hub watch     # Ctrl+C to quit
```

No Soloist at hand? Run `make fake-soloist` in one terminal and
`./bin/soloist-hub watch --ws 127.0.0.1:19090` in another.

## Usage

| Command                                                   | What it does                                        |
| --------------------------------------------------------- | --------------------------------------------------- |
| `watch [--ws ADDR]`                                       | Live view of track, progress, volume and queue      |
| `serve [--ws ADDR]`                                       | Record listening history until stopped              |
| `history [--limit 20]`                                    | Recent plays, newest first                          |
| `stats top [--days 30] [--by track\|artist] [--limit 10]` | Most played tracks or artists                       |
| `data export [--format csv\|json]`                        | Write the whole history to stdout                   |
| `data purge --yes`                                        | Permanently delete the history (stop `serve` first) |

History is only recorded while `serve` is running. It runs in the foreground,
reconnects if Soloist restarts, and picks up an unfinished track when restarted.
To run it in the background, install the
[systemd unit](deploy/systemd/README.md#soloist-hubservice).

A track counts as **played** after 30 seconds or half its length, whichever
comes first. Changing track before that is a **skip**. The exact rules are in
[`docs/architecture.md`](docs/architecture.md) §3.4.

The database is `~/.local/share/soloist-hub/hub.db`, or under `$XDG_DATA_HOME`
if that is set. Use `--db PATH` with any command except `watch` to change it.

## Security

Soloist's WebSocket has no authentication, so any local process can control it.
soloist-hub does not change that today, but it adds no new exposure:

- It refuses to connect to anything but a loopback address.
- It opens no network port of its own.
- History stays on your machine, in files only your user can read.
- API keys and tokens are redacted from its logs.

The threat model and accepted risks are in [`docs/security.md`](docs/security.md).

## Troubleshooting

| Symptom                                              | Fix                                                                            |
| ---------------------------------------------------- | ------------------------------------------------------------------------------ |
| `watch` stays on "reconnecting…"                     | Check that Soloist is running: `systemctl --user status soloist`               |
| `soloist` stopped with exit code 10                  | The build expired after 90 days; [install a new one](deploy/systemd/README.md) |
| `soloist` stopped with exit code 1                   | Bad arguments, or another instance is running: `journalctl --user -u soloist`  |
| `another soloist-hub is already using this database` | `serve` is already running; stop it or use a different `--db`                  |
| `gofumpt missing` or `govulncheck missing`           | Run `make tools`                                                               |

## Contributing

Start with [`AGENTS.md`](AGENTS.md): commands, repository map, conventions and
hard rules, for humans too. Design docs are in [`docs/`](docs), and release
notes in [`CHANGELOG.md`](CHANGELOG.md).

## Licence

No licence has been added yet, so all rights are reserved. Spotify and Soloist
are trademarks of Spotify AB. This project is not affiliated with or endorsed
by Spotify.
