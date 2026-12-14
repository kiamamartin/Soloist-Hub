#!/usr/bin/env bash
# Install pinned Go dev tools into ~/go/bin (docs/dependencies_and_plugins.md §4).
set -euo pipefail

cd "$(dirname "$0")/.."
# shellcheck source=tools/versions.env
source tools/versions.env

export CGO_ENABLED=0
go install "mvdan.cc/gofumpt@${GOFUMPT_VERSION}"
go install "honnef.co/go/tools/cmd/staticcheck@${STATICCHECK_VERSION}"
go install "golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION}"
go install "github.com/securego/gosec/v2/cmd/gosec@${GOSEC_VERSION}"
go install "github.com/google/osv-scanner/v2/cmd/osv-scanner@${OSV_SCANNER_VERSION}"
go install "github.com/zricethezav/gitleaks/v8@${GITLEAKS_VERSION}"
go install "github.com/golangci/golangci-lint/v2/cmd/golangci-lint@${GOLANGCI_LINT_VERSION}"

echo "Tools installed to ~/go/bin — ensure it is on PATH."
