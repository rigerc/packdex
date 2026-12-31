#!/bin/sh
# Prepares a new worktree: enables the pre-commit hook, gets dependencies and
# warms the shared anti-slop analyzer cache. t3.json runs it when T3 Code creates
# a worktree, and the agent does not start if it fails. Safe to run again.
# Usage: worktree-setup.sh
set -eu
cd "$(dirname "$0")/.."

make hooks-install
go mod download
make anti-slop-bin

# Only the documentation site needs Bun.
if command -v bun >/dev/null 2>&1; then
  (cd docs && bun install --frozen-lockfile)
else
  echo 'warning: bun is not installed; skipped the dependencies of docs/' >&2
fi
