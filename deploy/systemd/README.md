# systemd deployment

User units. `soloist.service` lands in M0; `soloist-hub.service` arrives with
the gateway in M3 (`docs/milestones.md`).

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
