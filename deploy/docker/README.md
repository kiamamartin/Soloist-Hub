# Docker deployment

Runs the hub in a container. Soloist is not in the image: Spotify doesn't allow
redistributing it, and it needs the machine's sound system. Install it on the
host first, with its [systemd unit](../systemd/README.md#soloistservice-m0).

Needs Linux with Docker Engine and the Compose plugin. Docker Desktop won't do,
because the hub has to share the network of the machine Soloist runs on. Don't
run the systemd `soloist-hub.service` on the same machine as well.

## Start

From the repository root:

```bash
# Optional: show when the Soloist build expires.
echo "SOLOIST_BIN=$(readlink -f ~/.local/bin/soloist)" > .env

docker compose up -d --build
docker compose logs hub
```

Every `up` creates the TLS certificate, or renews it.

## Open the dashboard

```bash
docker compose cp hub:/home/hub/.local/share/soloist-hub/tls/ca.crt .
docker compose exec hub soloist-hub pair --name browser --scopes read,control,volume,search,admin
```

Import `ca.crt` into your browser as a certificate authority, open
<https://localhost:8443> and enter the code.

Other commands work the same way, for example
`docker compose exec hub soloist-hub history`. Only `doctor` doesn't: it checks
the systemd setup.

## Configuration

Create `deploy/docker/config/config.toml` (git ignores it), readable by everyone
(`chmod 644`). For a phone, read [`docs/security.md`](../../docs/security.md) §5
first, then set the address it will use:

```toml
listen = "0.0.0.0:8443"
allowed_hosts = ["192.168.1.20"]   # this machine's LAN or VPN address
```

Apply it, which also puts the address in the certificate:

```bash
docker compose up -d --force-recreate
```

Then [open the port and install the CA](../systemd/README.md#reach-it-from-a-phone)
(steps 3 to 5). A client certificate, for `admin` from another device, comes from
the `cert` service, the only one that can read the CA key:

```bash
docker compose run --rm cert cert issue --name phone --out .local/share/soloist-hub/phone.p12
docker compose cp hub:/home/hub/.local/share/soloist-hub/phone.p12 .
docker compose exec hub rm .local/share/soloist-hub/phone.p12
```

## Update

```bash
git pull
docker compose up -d --build
```

After replacing the Soloist binary, or once a year for the certificate, run
`docker compose up -d --force-recreate`.

## Data

History, tokens and keys are in the `soloist-hub_data` volume. `docker compose
down` keeps it; `down -v` deletes it for good.
