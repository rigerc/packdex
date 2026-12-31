#!/usr/bin/env bash
# Rebuilds website/ when packs differ between two commits. The Git hooks in
# .githooks/ run it, so it never fails: the Git operation is over by then.
set -Eeuo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(dirname "$SCRIPT_DIR")"
old="${1:?old commit is required}"
new="${2:?new commit is required}"

# Git sets these for hooks, and they would change what the paths below mean.
unset $(git rev-parse --local-env-vars)

if git -C "$ROOT" diff --quiet "$old" "$new" -- packs; then
  exit 0
fi
echo "Packs changed: rebuilding the site."
bash "$SCRIPT_DIR/build-site.sh" website ||
  echo "The site was not rebuilt. Fix the problem above, then run ./scripts/build-site.sh" >&2
