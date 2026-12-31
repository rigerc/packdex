#!/usr/bin/env bash
# Shared functions for workspace scripts.
set -Eeuo pipefail

workspace_root() {
  local source="${BASH_SOURCE[0]}"
  while [[ -L "$source" ]]; do
    local dir
    dir="$(cd -P "$(dirname "$source")" >/dev/null 2>&1 && pwd)"
    source="$(readlink "$source")"
    [[ "$source" != /* ]] && source="$dir/$source"
  done
  cd -P "$(dirname "$source")/../.." >/dev/null 2>&1 && pwd
}

WORKSPACE_ROOT="$(workspace_root)"
PACKS_DIR="$WORKSPACE_ROOT/packs"

require_packdex() {
  command -v packdex >/dev/null 2>&1 || {
    printf 'Error: packdex is not installed or is not on PATH.\n' >&2
    exit 127
  }
}

discover_packs() {
  [[ -d "$PACKS_DIR" ]] || return 0
  find "$PACKS_DIR" -mindepth 2 -maxdepth 2 -type f -name packdex.toml -print \
    | LC_ALL=C sort
}

resolve_pack() {
  local name="${1:?Pack name is required}"
  [[ "$name" =~ ^[A-Za-z0-9._-]+$ ]] || {
    printf 'Error: invalid pack name: %s\n' "$name" >&2
    return 2
  }
  local dir="$PACKS_DIR/$name"
  [[ -f "$dir/packdex.toml" ]] || {
    printf 'Error: no Packdex project found at %s\n' "$dir" >&2
    return 2
  }
  printf '%s\n' "$dir"
}

# Fills the manifests array. Bash 3.2 (the macOS default) has no mapfile.
load_manifests() {
  manifests=()
  local line
  while IFS= read -r line; do
    manifests+=("$line")
  done < <(discover_packs)
}
