#!/usr/bin/env bash
set -Eeuo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/lib/workspace.sh"
load_manifests
if ((${#manifests[@]} == 0)); then
  echo "No Packdex projects found."
  exit 0
fi
for manifest in "${manifests[@]}"; do
  printf '%s\n' "${manifest#"$WORKSPACE_ROOT"/}"
done
