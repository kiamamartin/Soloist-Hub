#!/usr/bin/env bash
# Verify a Soloist download/binary and maintain the TOFU hash log.
# NEVER downloads anything (AGENTS.md hard rule 6): you fetch the tarball
# from developer.spotify.com in a browser first.
#
# Usage:
#   scripts/verify-soloist.sh <tarball>            # hash-log + checks (no install)
#   scripts/verify-soloist.sh --install <tarball>  # + install binary to ~/.local/bin/soloist
#   scripts/verify-soloist.sh <binary>             # re-check an installed binary
#
# Hash log: ~/.local/share/soloist-hub/soloist-hashes.log (dir 0700, file 0600)
set -euo pipefail

INSTALL=0
if [[ "${1:-}" == "--install" ]]; then
  INSTALL=1
  shift
fi
PATH_TO_CHECK="${1:-}"
if [[ -z "$PATH_TO_CHECK" ]]; then
  echo "usage: $0 [--install] <soloist_release_x86_64.tar.gz|path/to/soloist>" >&2
  exit 2
fi
if [[ ! -f "$PATH_TO_CHECK" ]]; then
  echo "not a file: $PATH_TO_CHECK" >&2
  exit 1
fi

DATA_DIR="${XDG_DATA_HOME:-$HOME/.local/share}/soloist-hub"
HASH_LOG="$DATA_DIR/soloist-hashes.log"
install -d -m 700 "$DATA_DIR"
touch "$HASH_LOG"
chmod 600 "$HASH_LOG"

log_hash() {
  local sum="$1" name="$2"
  printf '%s  %s\n' "$sum" "$name" >>"$HASH_LOG"
  echo "logged: $sum  $name"
}

check_binary() {
  local bin="$1"
  file "$bin"
  file "$bin" | grep -q "ELF 64-bit" || { echo "not an ELF 64-bit binary" >&2; exit 1; }
  "$bin" --version || true
}

case "$PATH_TO_CHECK" in
  *.tar.gz|*.tgz)
    sum="$(sha256sum "$PATH_TO_CHECK" | awk '{print $1}')"
    log_hash "$sum" "$(basename "$PATH_TO_CHECK")  ($(date -u +%FT%TZ))"
    echo "tarball contents:"
    tar -tzf "$PATH_TO_CHECK"
    if [[ "$(tar -tzf "$PATH_TO_CHECK")" != "soloist" ]]; then
      echo "warning: expected a single 'soloist' entry in the tarball" >&2
    fi
    if command -v clamscan >/dev/null; then
      clamscan --infected "$PATH_TO_CHECK"
    else
      echo "warning: clamscan not found — install clamav and re-scan" >&2
    fi
    tmp="$(mktemp -d)"
    trap 'rm -rf "$tmp"' EXIT
    tar -xzf "$PATH_TO_CHECK" -C "$tmp"
    check_binary "$tmp/soloist"
    if [[ "$INSTALL" == 1 ]]; then
      install -d -m 755 "$HOME/.local/bin"
      install -m 755 "$tmp/soloist" "$HOME/.local/bin/soloist"
      echo "installed: $HOME/.local/bin/soloist"
      # `soloist-hub doctor` compares the installed binary with this entry.
      log_hash "$(sha256sum "$HOME/.local/bin/soloist" | awk '{print $1}')" "$HOME/.local/bin/soloist  ($(date -u +%FT%TZ))"
    else
      echo "not installed (re-run with --install to copy to ~/.local/bin/soloist)"
    fi
    ;;
  *)
    sum="$(sha256sum "$PATH_TO_CHECK" | awk '{print $1}')"
    if grep -q "^$sum " "$HASH_LOG"; then
      echo "hash matches log: $sum"
    else
      echo "warning: hash not in log yet — recording it" >&2
      log_hash "$sum" "$PATH_TO_CHECK  ($(date -u +%FT%TZ))"
    fi
    check_binary "$PATH_TO_CHECK"
    ;;
esac

echo "Soloist build expiry: builds live 90 days from the --version build date (exit 10)."
echo "Re-check anytime with: systemctl --user status soloist"
