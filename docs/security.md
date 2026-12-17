# soloist-hub — Security

Security is the reason this project exists: Soloist's WebSocket API ships with **no client
authentication, authorization, TLS, Origin validation or CSRF protection**. soloist-hub is the
layer that adds them. This document is the threat model and the control catalogue; every PR that
touches `auth/`, `api/`, `upstream/`, `webapi/` or deployment files must be checked against it.

## 1. Assets

| Asset                                     | Why it matters                                                               |
| ----------------------------------------- | ---------------------------------------------------------------------------- |
| Soloist API key (`spak_…`)                | Tied to the owner's Premium account; leak = someone else runs Soloist as you |
| Spotify Web API refresh token             | Read/modify access to the account within granted scopes                      |
| Hub tokens, session cookies, client certs | Control of playback; admin tokens can mint more tokens                       |
| Listening history (hub.db)                | Personal behavioural data                                                    |
| Playback control                          | Volume abuse (hearing/equipment damage), annoyance, DoS                      |
| Host integrity                            | Soloist is a closed-source binary from the internet                          |

## 2. Actors

- **Owner** (Morgan) — admin.
- **Household guests** (≤ 4 others, Personal Access cap is 5 users) — scoped tokens.
- **Malicious web page** in any browser on the host or LAN (CSRF / DNS-rebinding / port scanning).
- **LAN attacker** (shared Wi-Fi, compromised IoT device).
- **Local unprivileged process / other local user**.
- **Supply-chain attacker** (malicious npm/Go package, compromised CI action, tampered Soloist download).

## 3. Trust boundaries & STRIDE

| Boundary                                     | Threat                                                                    | Control                                                                                                                                                                                                                                                           |
| -------------------------------------------- | ------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Browser page → Soloist WS (`127.0.0.1:9090`) | **Spoofing/Tampering** – any page can `new WebSocket('ws://127.0.0.1:…')` | Soloist cannot be fixed; mitigate: fixed port is _not_ a secret, so rely on (a) hub being the only documented client, (b) recommend running Soloist under a **separate user / network namespace** when on a shared machine (see §6), (c) note as residual risk R1 |
| LAN → hub                                    | Spoofing                                                                  | TLS always; bearer tokens or session cookies; optional **mTLS** (required for `admin` scope over LAN)                                                                                                                                                             |
| LAN → hub                                    | Tampering / info disclosure                                               | TLS 1.3 only, HSTS (except on `localhost`, where it would break other local servers), no plaintext listener                                                                                                                                                       |
| Browser → hub                                | CSRF                                                                      | `SameSite=Strict` `HttpOnly` `Secure` cookies + double-submit CSRF token on unsafe methods + Origin/`Sec-Fetch-Site` check                                                                                                                                        |
| Browser → hub                                | DNS rebinding                                                             | `Host` header allowlist (`127.0.0.1`, `localhost`, configured LAN names/IPs)                                                                                                                                                                                      |
| Browser → hub                                | XSS                                                                       | Svelte auto-escaping, strict CSP (`default-src 'self'; img-src 'self' https://i.scdn.co; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'`), no inline scripts, Trusted Types where supported                                                          |
| Client → hub                                 | Elevation                                                                 | Scoped tokens; command allowlist; admin endpoints need `admin` scope (+ mTLS when not loopback)                                                                                                                                                                   |
| Client → hub                                 | DoS / repudiation                                                         | Token-bucket rate limits per identity & command class; request size limits; audit log of every command, auth failure and admin action                                                                                                                             |
| hub → Web API                                | Token theft                                                               | PKCE, single-use `state`, exact redirect URI, no scopes, refresh token AES-GCM-encrypted at rest, redirects not followed, redacted logs                                                                                                                           |
| hub → disk                                   | Info disclosure                                                           | Files `0600`, dirs `0700`; secrets via `systemd-creds`; hub.db has no secrets except encrypted ones                                                                                                                                                               |
| Internet → Soloist binary                    | Tampering (no signatures, upstream issue #31)                             | Download only from developer.spotify.com, record SHA-256 per version (TOFU log), malware scan, sandboxed unit                                                                                                                                                     |

## 4. Authentication & authorization design

### Tokens

- Format: `shub_` + 32 random bytes, base64url. Shown **once** at creation (`soloist-hub token create --name phone --scopes read,control`).
- Stored as SHA-256 hash (high-entropy secret → fast hash is fine) and looked up by that hash, so timing reveals nothing about the secret.
- Fields: scopes, optional expiry, `last_used_at`, revocation.

### Scopes

`read` · `control` · `volume` · `search` · `admin`. Default for new tokens: `read`. No scope implies another.

### Sessions (dashboard)

- `POST /api/v1/session` with a token or a short-lived **pairing code** (8 chars, 5-minute TTL, single use, printed by `soloist-hub pair`). Redeeming a code creates a token nobody holds the secret of, so a paired device is listed and revoked like any other.
- Session cookie: `__Host-shub_session`, `Secure; HttpOnly; SameSite=Strict; Path=/`, 12 h idle / 7 d absolute.
- CSRF: token returned in JSON, sent as `X-CSRF-Token`. It is an HMAC of the session secret, so a reloaded page can ask for it again and nothing extra is stored.

- The dashboard's own files need no credential, as they contain no data, and skip the Origin check so that links to the hub open. They have their own rate limit and are audited like other reads. Every API route keeps all checks.
- Pairing links carry the code in the URL fragment, which browsers don't send to servers. The QR code contains only such a link, never a token.

- `/oauth/callback` also needs no credential and skips the Origin check, because the browser arrives from spotify.com. Its `state` does that job (`architecture.md` §3.7). A callback without a valid one changes nothing and never redirects. Each attempt is audited with the name of the admin who started it.

### TLS certificates

- `soloist-hub cert init` creates a private CA (ECDSA P-256, 10 years) and a server certificate (397 days) for loopback and the configured hosts. Running it again reissues only the server certificate.
- The CA is name-constrained to private names and address ranges (plus the hosts configured when it was created), so a stolen CA key can't impersonate public sites to the devices that trust it.
- The service can't read the CA key (`InaccessiblePaths=`, or a `/dev/null` mount in Docker).

### Client certificates

- Away from the host, `admin` needs a client certificate as well as a token or session. Without one the scope is ignored and the rest keeps working. Don't put a local reverse proxy in front of the hub: every client would look local.
- `soloist-hub cert issue --name pixel` signs one with the private CA (1 year) and writes a PKCS#12 file. The hub keeps only the fingerprint, and checks on every request that it is known, current and not revoked. A certificate alone grants nothing, and any valid one will do for any admin token.
- Issuing is CLI-only, because the service can't read the CA key. The dashboard lists and revokes.
- The file uses 3DES with SHA-1, the one combination every phone imports. What protects it is its random 100-bit password, so send the two separately and delete the file once installed.
- TLS asks for a certificate but doesn't insist. One from another CA, or an expired one, fails the handshake.
- Connecting Spotify works only on the host, because Spotify sends the browser to `127.0.0.1`.

### Rate limits (defaults)

| Class                            | Limit                                                                                                              |
| -------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| Auth attempts per IP             | 5 failures / min, then locked out 1 min, doubling to 1 h. Covers tokens and pairing codes; sessions are unaffected |
| `control` commands per identity  | 30 / min, burst 5                                                                                                  |
| `set_volume`                     | 60 / min, burst 10 (sliders); max step **up** 20 per call unless `admin`. Turning down is never limited            |
| `search`, and text that searches | 20 / min, burst 10; other text counts as the command it becomes                                                    |
| `read` endpoints                 | 240 / min, burst 60                                                                                                |
| `admin` endpoints                | 30 / min, burst 10                                                                                                 |
| Login per IP                     | 10 / min, burst 5                                                                                                  |
| Unauthenticated per IP           | 60 / min, burst 20                                                                                                 |
| Dashboard files per IP           | 600 / min, burst 120                                                                                               |
| SSE connections per identity     | 4                                                                                                                  |

### Safety rails

- Volume ceiling configurable (`max_volume`, default 80) enforced in the hub regardless of scope. It limits hub clients only: Spotify apps can still go higher.
- Quiet hours (not built yet): optional window where `volume` is capped lower and only `owner` tokens can raise it.

## 5. Network exposure

Default: **loopback only**. To use from a phone:

1. Preferred: reach the host over **Tailscale/WireGuard**; bind the hub to the VPN interface.
2. LAN: bind `0.0.0.0:8443`, add the host's name or IP to `allowed_hosts`, and open the port only in firewalld's `home`/`trusted` zone:
   ```bash
   sudo firewall-cmd --zone=home --add-port=8443/tcp --permanent && sudo firewall-cmd --reload
   ```
3. Never port-forward to the internet. Never bind Soloist's WS to anything but `127.0.0.1`.

Soloist's own Spotify Connect mDNS port is random per start (upstream issue #4); allow `mdns` in the zone you trust, nothing else.

## 6. Running Soloist safely (closed-source binary)

### Download & verify (until Spotify ships signatures)

```bash
mkdir -p ~/soloist-dl/$(date +%F) && cd ~/soloist-dl/$(date +%F)
# download soloist_release_x86_64.tar.gz from developer.spotify.com in the browser, then:
sha256sum soloist_release_x86_64.tar.gz | tee -a ~/.local/share/soloist-hub/soloist-hashes.log
tar -tzf soloist_release_x86_64.tar.gz          # expect a single 'soloist' entry
clamscan --infected soloist_release_x86_64.tar.gz
tar -xzf soloist_release_x86_64.tar.gz && file soloist   # ELF 64-bit x86-64
./soloist --version                                       # note build timestamp
```

`scripts/verify-soloist.sh --install` does all this and also logs the installed binary's hash. `soloist-hub doctor` compares against that log, and checks the days to expiry.

### Sandboxed user unit (`deploy/systemd/soloist.service`)

```ini
[Service]
ExecStart=%h/.local/bin/soloist -n "Morgan Fedora" -k ${SOLOIST_API_KEY} -w 127.0.0.1:9090
EnvironmentFile=%h/.config/soloist/soloist.env      # 0600
Restart=on-failure
RestartPreventExitStatus=10                          # expired build: stop and alert (OnFailure=) instead of loop
NoNewPrivileges=yes
PrivateTmp=yes
ProtectSystem=strict
ProtectHome=read-only
ReadWritePaths=%h/.local/share/soloist %h/.cache/soloist
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK
LockPersonality=yes
MemoryDenyWriteExecute=no                            # test before enabling; JITs may need W^X off
SystemCallArchitectures=native
```

(User units support fewer sandbox options than system units; verify with `systemd-analyze --user security soloist`.)

`soloist-hub.service` is stricter: `ProtectHome=tmpfs` with only the binary and the hub's data dir bound in (plus its config and the `soloist` binary, read-only; so no access to the Soloist API key), IPv4 sockets only, no capabilities and a syscall filter. Score on 2026-12-15: 1.6, against 8.0 for `soloist.service`. The gateway keeps that score. Search adds outgoing HTTPS to Spotify, which the sandbox already allowed.

The Docker setup (`compose.yaml`) is the alternative to that unit: an unprivileged user, a read-only root filesystem, no capabilities, `no-new-privileges`, Docker's default syscall filter, and no mounts from the home directory except the `soloist` binary if you set it. The CA key is masked in the running hub; only the short-lived `cert` container, which has no network, can read it. Two things are weaker than in the unit: the container shares the host's network, so it can reach other loopback services (R1), and IPv6 sockets and `@privileged` calls are limited by Docker's defaults only. Publishing ports from a bridge network instead would mean exposing Soloist beyond loopback, and would break the local-client check for `admin`. Membership of the `docker` group amounts to root.

**Stronger option for shared machines:** run Soloist as a dedicated system user (`soloist`) via a system unit, so other local users' browsers/processes can still reach loopback but not its data dir; combine with `IPAddressDeny=any` + `IPAddressAllow=` only if you can enumerate Spotify endpoints (usually impractical) — otherwise accept R1.

## 7. Secrets handling

- Soloist API key: `~/.config/soloist/soloist.env` (`0600`), or `systemd-creds encrypt` + `LoadCredentialEncrypted=` where supported. Never in shell history (`read -rs`), never in git, never in logs/issue reports.
- Web API client secret: not needed (PKCE). Refresh token: encrypted in `kv`, with the key in `webapi.key` (`0600`) beside the database. This protects a copy of the database, not a compromised user account. `data purge` doesn't touch it; **Settings → Disconnect** deletes it.
- Hub signing/CA keys: `~/.local/share/soloist-hub/tls/` `0700`/`0600`.
- `gitleaks` runs pre-commit and in CI.

## 8. Logging & privacy

- Redact: `Authorization`, `Cookie`, `Set-Cookie`, `X-CSRF-Token`, OAuth `code`, `state`, verifiers and tokens, anything matching `spak_`/`shub_`.
- Audit log is append-only from the app's perspective and kept for 90 days. Commands, logins and admin changes are always written. Refusals are written once a minute and reads once an hour per client and endpoint, so a flood can't fill the disk. Response bodies and credentials are never logged.
- Searches go to Spotify. The hub doesn't store or audit the text, only which item was played or queued.
- `doctor --notify` can post problems to an ntfy topic you configure. They name versions, dates, services and file paths, never music or credentials. Anyone who knows the topic can read them.
- Listening history stays local; export/delete via `soloist-hub data export|purge`.

## 9. Supply chain

See `dependencies_and_plugins.md`. Summary: minimal deps, lockfiles committed, `govulncheck` + `osv-scanner` + `gosec` + `semgrep` + `gitleaks` in CI (`trivy fs` is run by hand at each milestone; last clean on 2026-12-15 with v0.77.0), Bun installs with dependency install scripts blocked (empty `trustedDependencies`) and a frozen lockfile, GitHub Actions pinned by commit SHA and audited with `zizmor`.

Releases (`.github/workflows/release.yml`) run CI first, then build twice in different directories and compare, write SBOMs (Syft), fail on known high vulnerabilities (Grype), and sign with cosign and SLSA provenance. The job that runs dependencies' build code has no write access and no signing identity. The release starts as a draft, and a person publishes it.

## 10. Residual risks (accepted, documented)

| ID  | Risk                                                                                 | Why accepted / mitigation                                                                                                    |
| --- | ------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------- |
| R1  | Any local process or browser page can drive Soloist's WS directly, bypassing the hub | Upstream design; single-user laptop assumption; separate-user deployment for shared hosts; watch upstream for an auth option |
| R2  | Soloist API key visible in process args (`ps`)                                       | Upstream issue #24; single-user host                                                                                         |
| R3  | No cryptographic verification of Soloist downloads                                   | Upstream issue #31; TOFU hash log + scanning + sandbox                                                                       |
| R4  | Soloist crash reporter sends data to Spotify, cannot be disabled                     | Upstream issue #34; documented                                                                                               |
| R5  | Spotify can change/withdraw the API or expire builds                                 | Health checks, exit-code-10 handling, pin docs to version                                                                    |

## 11. Security checklist per release

- [ ] All CI security jobs green (no HIGH/CRITICAL without a written waiver in `SECURITY-WAIVERS.md`)
- [ ] `systemd-analyze --user security` score not worse than previous release
- [ ] CSP / cookie flags / Host allowlist verified with an automated test (`make test e2e`; the e2e tests also send a cross-site request from a real browser)
- [ ] New endpoints have scope + rate limit + audit + tests for 401/403/429
- [ ] Threat model updated if a new boundary, asset or dependency was added

## 12. Reporting

Private repo: issues labelled `security`. If public later: `SECURITY.md` with a private contact and 90-day disclosure window.
