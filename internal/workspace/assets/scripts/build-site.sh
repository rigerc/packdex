#!/usr/bin/env bash
set -Eeuo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/lib/workspace.sh"
require_packdex

output="${1:-$WORKSPACE_ROOT/website}"
if [[ "$output" != /* ]]; then output="$WORKSPACE_ROOT/$output"; fi

load_manifests
if ((${#manifests[@]} == 0)); then
  echo "No Packdex projects found; site generation skipped."
  exit 0
fi

pack_dirs=()
for manifest in "${manifests[@]}"; do
  pack_dirs+=("$(dirname "$manifest")")
done

mkdir -p "$(dirname "$output")"
if ((${#pack_dirs[@]} == 1)); then
  packdex site "${pack_dirs[0]}" --output "$output"
else
  packdex site "${pack_dirs[@]}" --output "$output"
fi
printf 'Generated Packdex site at %s\n' "$output"
