#!/usr/bin/env bash
set -Eeuo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/lib/workspace.sh"
require_packdex

load_manifests
if ((${#manifests[@]} == 0)); then
  echo "No Packdex projects found; empty workspace is valid."
  exit 0
fi

failures=0
for manifest in "${manifests[@]}"; do
  pack_dir="$(dirname "$manifest")"
  rel="${pack_dir#"$WORKSPACE_ROOT"/}"
  echo "::group::Validating $rel"
  if [[ ! -f "$pack_dir/packdex.lock" ]]; then
    echo "ERROR: missing packdex.lock in $rel" >&2
    failures=$((failures + 1))
    echo "::endgroup::"
    continue
  fi
  # --frozen keeps a stale lock from being refreshed and passing silently:
  # an outdated lock must fail validation instead.
  if (cd "$pack_dir" && packdex install --frozen && packdex export modrinth --check); then
    echo "OK: $rel"
  else
    echo "ERROR: validation failed for $rel" >&2
    failures=$((failures + 1))
  fi
  echo "::endgroup::"
done

if ((failures)); then
  printf 'Validation failed for %d project(s).\n' "$failures" >&2
  exit 1
fi
printf 'Validated %d Packdex project(s).\n' "${#manifests[@]}"
