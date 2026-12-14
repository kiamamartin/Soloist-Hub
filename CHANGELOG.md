# Changelog

## Unreleased — M0 Foundations

Repo scaffolded the secure way from commit 1 (docs/milestones.md):

- Vendored design docs moved to `docs/` (`architecture`, `security`, `ui`,
  `milestones`, `dependencies_and_plugins`); agent instructions at `AGENTS.md`.
- Go 1.27.5-pinned module skeleton: `cmd/soloist-hub` stub (`--version`/`--help`
  only) plus `doc.go` stubs for every `internal/` package — no hub logic yet.
- Full Svelte 5 + Vite + TypeScript skeleton in `web/` (exact-pinned deps,
  `bun.lock`, empty `trustedDependencies`, `tokens.css` from `docs/ui.md`),
  embedded later via `go:embed` (`web/web.go`). Bun 1.4.5 installed from the
  checksum-verified GitHub release zip.
- `deploy/systemd/soloist.service`: fixed `--ws 127.0.0.1:9090`,
  `RestartPreventExitStatus=10`, sandboxing per `docs/security.md` §6.
  `scripts/verify-soloist.sh` maintains the TOFU SHA-256 hash log
  (never downloads Soloist).
- CI skeleton (`.github/workflows/ci.yml`, SHA-pinned actions, minimal
  permissions), `renovate.json`, `.gitleaks.toml` (`spak_`/`shub_` rules),
  pre-commit hooks, pinned dev tools in `tools/versions.env`.

Notes/deviations:

- `typescript` pinned to 6.0.3 (not 7.0.2): TS 7 breaks `svelte-check` and
  `typescript-eslint` (verified locally). Renovate will re-propose 7.x when
  tooling supports it.
- Live M0 exit checks (`systemctl --user status soloist` healthy,
  `soloist ctl … now --json`, device in Spotify app) are pending the owner
  placing the Soloist binary + 0600 key env file — see
  `deploy/systemd/README.md`.
