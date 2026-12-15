#!/usr/bin/env bash
# Install syft, grype and cosign (linux/amd64) into DIR, for releases only.
# Pinned by SHA-256 in tools/versions.env; check a new version's signature
# with the old cosign before updating a hash.
#
# Usage: scripts/install-release-tools.sh DIR TOOL...
set -euo pipefail

dest="$(realpath -m "$1")"
shift
cd "$(dirname "$0")/.."
# shellcheck source=tools/versions.env
source tools/versions.env

mkdir -p "$dest"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

fetch() { # URL SHA256
  curl -sSfL --proto '=https' --retry 3 -o "$tmp/file" "$1"
  echo "$2  $tmp/file" | sha256sum --check --quiet
}

for tool in "$@"; do
  case "$tool" in
    syft) version="$SYFT_VERSION" sum="$SYFT_SHA256" ;;
    grype) version="$GRYPE_VERSION" sum="$GRYPE_SHA256" ;;
    cosign)
      fetch "https://github.com/sigstore/cosign/releases/download/${COSIGN_VERSION}/cosign-linux-amd64" "$COSIGN_SHA256"
      install -m 755 "$tmp/file" "$dest/cosign"
      continue
      ;;
    *)
      echo "unknown tool: $tool" >&2
      exit 2
      ;;
  esac
  fetch "https://github.com/anchore/$tool/releases/download/${version}/${tool}_${version#v}_linux_amd64.tar.gz" "$sum"
  tar -xzf "$tmp/file" -C "$dest" "$tool"
done
