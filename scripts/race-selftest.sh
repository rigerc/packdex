#!/bin/sh
# Proves the race detector still reports and fails on a real data race when run
# with the GORACE options used by the Makefile (i.e. RACE_OPTIONS does not
# silence detection or suppress a failing exit). Usage: race-selftest.sh [GORACE]
set -eu
gorace=${1:-atexit_sleep_ms=0}
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT

cat >"$dir/go.mod" <<'MOD'
module racetest
go 1.27.5
MOD
cat >"$dir/race_test.go" <<'TEST'
package racetest

import "testing"

func TestRace(t *testing.T) {
	// The background goroutine is never joined: the test returns (and the
	// process exits) while the race is still possible. This guards the
	// atexit_sleep_ms=0 setting against dropping a report at exit.
	n := 0
	go func() {
		for {
			n++
		}
	}()
	for i := 0; i < 100000; i++ {
		n++
	}
}
TEST

(cd "$dir" && go test -race -c -o race.test . >/dev/null 2>&1)

set +e
out=$(cd "$dir" && GORACE="$gorace" ./race.test -test.run TestRace 2>&1)
status=$?
set -e

if [ "$status" -eq 0 ]; then
	echo "race detector did not fail under GORACE=$gorace" >&2
	echo "$out" >&2
	exit 1
fi
case "$out" in
	*DATA\ RACE*) ;;
	*)
		echo "race detector failed, but no DATA RACE report under GORACE=$gorace" >&2
		echo "$out" >&2
		exit 1
		;;
esac
echo "race detector: ok (GORACE=$gorace)"
