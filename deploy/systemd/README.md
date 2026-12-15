# systemd deployment

User units: `soloist.service` runs the Spotify daemon, and
`soloist-hub.service` records listening history from it.

## soloist.service (M0)

Soloist stays on loopback only: fixed `--ws 127.0.0.1:9090`
(`docs/security.md` §5–§6, `AGENTS.md` hard rule 1).

```bash
# 1. Download soloist_release_x86_64.tar.gz from developer.spotify.com
#    in a browser, then verify (+ optionally install the binary):
scripts/verify-soloist.sh --install ~/soloist-dl/soloist_release_x86_64.tar.gz

# 2. API key file (0600, never committed, never in shell history):
install -d -m 700 ~/.config/soloist
read -rs SOLOIST_API_KEY; echo
printf 'SOLOIST_API_KEY=%s\n' "$SOLOIST_API_KEY" > ~/.config/soloist/soloist.env
chmod 600 ~/.config/soloist/soloist.env
unset SOLOIST_API_KEY

# 3. Set the device name (-n) in the unit, then install + enable:
install -D -m 644 deploy/systemd/soloist.service ~/.config/systemd/user/soloist.service
systemctl --user daemon-reload
systemctl --user enable --now soloist
systemctl --user status soloist
systemd-analyze --user security soloist

# 4. Smoke test (printed JSON is fine; never paste keys around):
soloist ctl -w 127.0.0.1:9090 now --json
```

Exit code `10` means the Soloist build expired (90-day lifetime);
`RestartPreventExitStatus=10` stops the restart loop so you can re-download.

## soloist-hub.service

Runs `soloist-hub serve`. The sandbox hides your home directory except for the
binary and `~/.local/share/soloist-hub`, so the hub can't read the Soloist API
key. It accepts no incoming connections.

```bash
# From the repository root. Stop any `serve` running in a terminal first.
make build
install -D -m 755 bin/soloist-hub ~/.local/bin/soloist-hub
install -d -m 700 ~/.local/share/soloist-hub
install -D -m 644 deploy/systemd/soloist-hub.service ~/.config/systemd/user/soloist-hub.service
systemctl --user daemon-reload
systemctl --user enable --now soloist-hub

systemctl --user status soloist-hub
~/.local/bin/soloist-hub history
```

To update, repeat `make build` and the first `install`, then run
`systemctl --user restart soloist-hub`.

User units start when you log in and stop when you log out. To keep both
running without a login session: `loginctl enable-linger`.
