#!/bin/sh
# Proves ordinary concurrent race detection still reports and fails under the
# GORACE options used by the Makefile. This does not prove that races first
# occurring during the exit grace period are caught. Usage: race-selftest.sh [GORACE]
set -eu
gorace=${1:-atexit_sleep_ms=100}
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
	// Keep an ordinary concurrent race in the test body. This proves race
	// instrumentation and failure reporting remain enabled; it does not test
	// races that first occur during the process-exit grace period.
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

if ! out=$(cd "$dir" && go test -race -c -o race.test . 2>&1); then
	echo "race self-test: the test binary did not build" >&2
	echo "$out" >&2
	exit 1
fi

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
