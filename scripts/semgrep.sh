#!/usr/bin/env bash
# Run the pinned Semgrep over the repository (docs/dependencies_and_plugins.md §4).
# Needs uv or pipx.
set -euo pipefail

cd "$(dirname "$0")/.."
# shellcheck source=tools/versions.env
source tools/versions.env

# Tests build insecure clients on purpose. The two release-age rules demand
# 7 days; our policy is 3 days for npm and 1 for Go (dependencies doc, intro).
set -- scan --quiet --error --metrics=off --exclude '*_test.go' \
  --exclude-rule package_managers.renovate.renovate-missing-minimum-release-age.renovate-missing-minimum-release-age \
  --exclude-rule package_managers.bun.bun-missing-minimum-release-age.bun-missing-minimum-release-age \
  --config p/golang --config p/typescript --config p/secrets --config p/owasp-top-ten .

if command -v uvx >/dev/null; then
  exec uvx "semgrep@${SEMGREP_VERSION}" "$@"
fi
exec pipx run "semgrep==${SEMGREP_VERSION}" "$@"
