# systemd deployment

User units: `soloist.service` runs the Spotify daemon, and
`soloist-hub.service` records listening history from it and serves the gateway.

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
hub's own files and the `soloist` binary, so the hub can't read the Soloist API
key. It logs history right away; the gateway starts once it has a certificate.

```bash
# From the repository root. Stop any `serve` running in a terminal first.
# In an unpacked release, skip `make build` and install ./soloist-hub instead.
make build
install -D -m 755 bin/soloist-hub ~/.local/bin/soloist-hub
install -d -m 700 ~/.local/share/soloist-hub
install -D -m 644 deploy/systemd/soloist-hub.service ~/.config/systemd/user/soloist-hub.service
systemctl --user daemon-reload
systemctl --user enable --now soloist-hub

systemctl --user status soloist-hub
~/.local/bin/soloist-hub history
```

To update, repeat `make build` and the `install` lines, then run
`systemctl --user daemon-reload && systemctl --user restart soloist-hub`.

### Get told about problems

A daily check warns you before Soloist's 90-day build expires, and when
something else is wrong. `soloist.service` also runs it when Soloist fails.

```bash
install -D -m 644 -t ~/.config/systemd/user deploy/systemd/soloist-hub-doctor.{service,timer}
systemctl --user daemon-reload
systemctl --user enable --now soloist-hub-doctor.timer
~/.local/bin/soloist-hub doctor              # the same checks, printed
```

Problems show up as a desktop notification. To get them on your phone too, add
a hard-to-guess [ntfy](https://ntfy.sh) topic to
`~/.config/soloist-hub/config.toml`, and make that file private, because anyone
who knows the topic can read it:

```toml
ntfy_url = "https://ntfy.sh/some-long-random-name"
```

If you installed `soloist.service` before this check existed, add
`OnFailure=soloist-hub-doctor.service` to its `[Unit]` section.

### Turn on the gateway

```bash
~/.local/bin/soloist-hub cert init
systemctl --user restart soloist-hub
curl --cacert ~/.local/share/soloist-hub/tls/ca.crt https://localhost:8443/api/v1/health
```

### Open the dashboard

Import `~/.local/share/soloist-hub/tls/ca.crt` into your browser as a certificate
authority, open <https://localhost:8443> and log in with a code:

```bash
~/.local/bin/soloist-hub pair --name browser --scopes read,control,volume,search,admin
```

### Reach it from a phone

The gateway is loopback-only until you change that. Read
[`docs/security.md`](../../docs/security.md) §5 first; a VPN is the better way.

1. Create `~/.config/soloist-hub/config.toml` with the address the phone will use:

   ```toml
   listen = "0.0.0.0:8443"
   allowed_hosts = ["192.168.1.20"]   # this machine's LAN or VPN address
   max_volume = 80
   ```

2. Run `soloist-hub cert init` again, so the certificate covers that address,
   and restart the service.
3. Open the port in a trusted firewalld zone only:

   ```bash
   sudo firewall-cmd --zone=home --add-port=8443/tcp --permanent && sudo firewall-cmd --reload
   ```

4. Copy `~/.local/share/soloist-hub/tls/ca.crt` to the phone and install it as a
   CA certificate. Never copy a `.key` file.
5. On this machine, open the dashboard (below), create a code under **Access**
   and scan its QR code with the phone. Without a dashboard login, run
   `soloist-hub pair --name phone --scopes read,control` and type the code at
   `https://<that address>:8443`.

User units start when you log in and stop when you log out. To keep both
running without a login session: `loginctl enable-linger`.
