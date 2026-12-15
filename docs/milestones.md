# soloist-hub — Milestones

Each milestone ends with something that **runs** and a short demo note in `CHANGELOG.md`.
Effort estimates assume evenings/weekends alongside a full-time job.

## Milestone closure rule — README update (mandatory, applies to every milestone)

**No milestone (M0, M1, M2, M3, M4, M5, M6 — and any future milestone) is
closed until `README.md` has been reviewed and updated in the same PR/series
that closes it.** This is a requirement, not a cleanup task to defer: the
README is the front door of the project, and a milestone that changes what
builds, runs or is planned must not leave it describing the previous
milestone. The exit-criteria checklist under every milestone below repeats
this rule so it cannot be skipped by reading only that section.

At closure, the README update must:

- [ ] Update the quick start, build/run command tables, configuration and
      deployment sections (where relevant) and repository layout to match
      the finished milestone. Keep roadmap, status and plans **out** of the
      README — they live here and in `docs/architecture.md`.
- [ ] Document every newly working command/endpoint/path in the README with
      a runnable example — never write planned work up as if it works.
- [ ] Re-check prerequisites/version pins against `go.mod`,
      `tools/versions.env`, `web/package.json` and `Makefile`.
- [ ] Actually execute the documented build/run/verify commands (`make build`,
      documented run/smoke commands, `make lint test sec`) and confirm the
      README examples match reality.
- [ ] Add the milestone demo/release note to `CHANGELOG.md` (existing rule).
- [ ] Confirm doc links/anchors resolve and formatting passes
      (`bun run --cwd web check:repo`, part of `make lint`).

Reviewers must request changes on a milestone-closing PR that omits these
README updates. Between milestones, fix README inaccuracies whenever a
command, version or path changes.

```
M0 ─► M1 ─► M2 ─► M3 ─► M4 ─► M5 ─► M6
svc   core  logger gateway UI  search hardening
                         (M4 can start mock-driven during M3)
```

---

## M0 — Foundations (≈ 2–3 days)

**Goal:** Soloist runs as a reliable service; repo is set up the secure way from commit 1.

**Status:** Implemented, not closed. Still to do: reboot once and check that
`soloist` is running afterwards. It was installed after the last boot.

Deliverables

- `deploy/systemd/soloist.service` (fixed `--ws 127.0.0.1:9090`, `RestartPreventExitStatus=10`, sandboxing from `security.md` §6)
- Soloist download/verify routine documented and hash log started
- Repo scaffold: `cmd/`, `internal/`, `web/`, `docs/`, `Makefile`, `.editorconfig`, `AGENTS.md`
- CI skeleton: build, `go vet`, `staticcheck`, `govulncheck`, `gitleaks`, `osv-scanner`; Renovate config
- Pre-commit hooks (gitleaks, gofumpt, prettier)

Exit criteria

- `systemctl --user status soloist` healthy across reboot; device visible in Spotify app
- `soloist ctl -w 127.0.0.1:9090 now --json` works
- CI green on an empty `main.go`
- [x] `README.md` reviewed and updated for this milestone per the milestone closure rule above (commands, prerequisites and paths verified by running them)

---

## M1 — Upstream core & state (≈ 1 week)

**Goal:** the hub reliably mirrors Soloist's state.

**Status:** Complete (2026-12-15). All deliverables implemented; coverage
upstream 86 %, state 93 %, `go test -race` clean; real-daemon exit check
passed 10/10 (see Exit criteria). README updated in the same change set per
the closure rule above.

Deliverables

- `internal/upstream`: connect, typed decode of all documented events, reconnect w/ backoff+jitter, resync (`get_state`, `get_queue`) on reconnect, frame size limits
- `internal/bus` with bounded subscribers + drop metrics
- `internal/state` snapshot + position interpolation
- `soloist-hub watch` CLI: pretty live view in the terminal (a fancier `soloist ctl trace`)
- Fake Soloist server for tests (`internal/upstream/fakesoloist`) replaying recorded event fixtures

Exit criteria

- Kill/restart Soloist 10× during playback → hub recovers every time, state correct after resync — ✅ verified 2026-12-15: `soloist.service` restarted 10× against the real daemon; `soloist-hub watch` reconnected and matched `soloist ctl now` track/state after every restart (10/10). Player was paused for the check; daemon restarts reset the active-device session (re-activate from any Spotify app), while track/position state resyncs correctly.
- ≥ 80 % coverage on `upstream` and `state`; `go test -race` clean
- [x] `README.md` reviewed and updated for this milestone per the milestone closure rule above (commands, prerequisites and paths verified by running them)

---

## M2 — Listening logger (≈ 1 week)

**Goal:** accurate personal listening history.

**Status:** Implemented 2026-12-15, not closed: the week of real listening
below is still to do. `soloist-hub serve` arrives here in a logger-only form,
because recording needs a long-running process, with a sandboxed
`soloist-hub.service`; the gateway joins it in M3.

Deliverables

- `internal/store` with embedded migrations (`tracks`, `plays`, `kv`)
- `internal/logger` sessioniser (play/skip/seek rules from `architecture.md` §3.4)
- CLI: `soloist-hub stats top --days 30`, `soloist-hub history --limit 20`, `soloist-hub data export --format csv|json`, `data purge`
- Table-driven tests for edge cases: pause across midnight, seek back/forward, skip at 29 s vs 31 s, autoplay source, upstream drop mid-track, podcast episodes

Exit criteria

- One week of real listening logged with no duplicate/phantom plays (spot-checked against Spotify's own recently-played)
- [x] `README.md` reviewed and updated for this milestone per the milestone closure rule above (commands, prerequisites and paths verified by running them)

---

## M3 — Authenticated gateway (≈ 2 weeks) ★ core security milestone

**Goal:** safe remote control.

**Status:** Implemented 2026-12-15, not closed. Still to do: control playback
from a phone. `trivy fs` (v0.77.0) is clean, and `make e2e` covers the
cross-site request in a real browser. Differences from the plan are recorded in
`security.md`: `admin` works only on the host until client certificates arrive
in M6 (done), and quiet hours are not built.

Deliverables

- HTTPS server (TLS 1.3, self-signed CA from `cert init`), Host allowlist, security headers
- Tokens + scopes + `token create|list|revoke`; pairing codes; session cookies + CSRF
- Command allowlist, scope mapping, volume ceiling, rate limits, audit log
- Endpoints: `health`, `status`, `state`, `queue`, `events` (SSE), `commands`, `history`, `stats/*`, `admin/*`
- Extend `soloist-hub.service` (added in M2) for the gateway: listening socket, TLS and config paths
- Security test suite: 401/403/429 per endpoint, CSRF rejection, Origin rejection, DNS-rebinding (bad Host), cookie flags, rate-limit behaviour, audit entries written
- `security.md` reviewed against the implementation

Exit criteria

- Control playback from phone over LAN/VPN with a `control`-scoped token; same token cannot change volume beyond ceiling or call admin
- `semgrep`, `gosec`, `trivy fs` clean; manual check with `curl` + browser devtools CSRF attempt fails
- [x] `README.md` reviewed and updated for this milestone per the milestone closure rule above (commands, prerequisites and paths verified by running them)

---

## M4 — Dashboard (≈ 2 weeks, can overlap M3 using a mock API)

**Goal:** a Spotify-feeling control room with a Soloist identity (see `ui.md`).

**Status:** Implemented 2026-12-15, not closed. Still to do: use it on a real
phone, and measure the Lighthouse score. `make e2e` checks every view with axe,
the engine behind that score, and finds no violations. What was left out or
changed is listed in `ui.md` §8.

Deliverables

- Svelte 5 + Vite + TS app embedded via `go:embed`
- Views: Now Playing, Queue, Stats, History, Device & Health, Tokens/Security (admin), Settings
- SSE client with reconnect + snapshot reconciliation; smooth progress via interpolation
- Strict CSP verified, no third-party runtime requests except Spotify cover CDN
- Playwright e2e for login/pairing, controls, queue, stats; Lighthouse a11y ≥ 95

Exit criteria

- Dashboard usable on phone (360 px) and desktop; all controls work through the gateway with proper scopes
- [x] `README.md` reviewed and updated for this milestone per the milestone closure rule above (commands, prerequisites and paths verified by running them)

---

## M5 — Web API search + text control (≈ 1–2 weeks)

**Goal:** "type what you want to hear".

**Status:** Implemented 2026-12-15, not closed. Search and `play` work against
the real Spotify. Still to do there: `queue <track>`, `volume 30` and `next`,
from the dashboard and with `curl`. "Metadata" is what search returns; nothing
needs more yet.

Deliverables

- `internal/webapi`: PKCE login, encrypted refresh token, search, metadata
- `internal/intent`: deterministic grammar + tests
- Endpoints `search`, `intent`; dashboard command bar (`/` or `Ctrl+K`)
- Rate limiting + caching for Web API calls

Exit criteria

- "play <album>", "queue <track>", "volume 30", "next" work end-to-end from the dashboard and via `curl`
- [x] `README.md` reviewed and updated for this milestone per the milestone closure rule above (commands, prerequisites and paths verified by running them)

---

## M6 — Hardening & release (≈ 1 week)

**Status:** Implemented 2026-12-15, not closed. Still to do: choose a licence,
push, tag `v1.0.0`, verify the published files with `cosign verify-blob`, and
time an install on a fresh machine. The release workflow has only been tried in
parts: the reproducible build, SBOMs and scan locally; signing needs GitHub.
Not done: the blog/LinkedIn write-up. Differences from the plan: certificates
are issued on the command line only, because the service can't read the CA key;
alerts come from a timer, because the hub's sandbox can't reach the desktop;
ntfy is the only webhook; the demo is WebP, at a fraction of a GIF's size.

Deliverables

- mTLS client certs (`cert issue|revoke`), required for admin over LAN
- `soloist-hub doctor` (hash log, expiry countdown, unit sandbox score, port exposure check)
- Expiry alerting (desktop notification via `notify-send`, optional ntfy/Telegram webhook)
- Release pipeline: reproducible build, SBOM (Syft), vuln scan of SBOM (Grype), signed artifacts (cosign keyless) + SLSA provenance
- README polished for release (demo GIF, blog/LinkedIn write-up) — the README itself is maintained continuously per the milestone closure rule above, not created here

Exit criteria

- `v1.0.0` tagged; artifacts verify with `cosign verify-blob`; fresh-machine install from README in < 15 min
- [x] `README.md` reviewed and updated for this milestone per the milestone closure rule above (commands, prerequisites and paths verified by running them)

---

## Stretch / future

| Idea                    | Notes                                                                 |
| ----------------------- | --------------------------------------------------------------------- |
| Voice control           | Local STT (whisper.cpp) → `/intent` with a dedicated scoped token     |
| LLM chat control        | Agent calls `/intent` only; never gets admin; tool schema = allowlist |
| Raspberry Pi deployment | aarch64 build, Debian trixie+, DAC HAT; hub binary unchanged          |
| Hardware remote         | ESP32 buttons/rotary encoder → mTLS client cert                       |
| E-ink / LED now-playing | SSE consumer with `read` token                                        |
| Multi-room              | Several Soloist instances, one hub per room + aggregator              |
| Upstream contributions  | Track/upvote Soloist issues #4, #6, #14, #24, #31, #36, #37           |
