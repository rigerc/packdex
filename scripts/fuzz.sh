#!/bin/sh
# Runs every fuzz target for the given time, one at a time as go test requires.
# Usage: scripts/fuzz.sh [fuzztime]
set -eu
fuzztime=${1:-10s}
cd "$(dirname "$0")/.."
grep -rE '^func Fuzz' --include='*_test.go' cmd internal |
	sed -E 's|^(.*)/[^/]+:func (Fuzz[A-Za-z0-9_]*).*|./\1 \2|' |
	sort -u |
	while read -r pkg target; do
		echo "== $pkg $target ($fuzztime)"
		go test -run '^$' -fuzz "^$target\$" -fuzztime "$fuzztime" -parallel 4 "$pkg" </dev/null
	done
