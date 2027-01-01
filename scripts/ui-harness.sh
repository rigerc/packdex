#!/bin/sh
# Runs the desktop app on a fake engine and without a display, and drives it with
# mygo-automation at the version in desktop/go.mod. Each worktree has a harness of
# its own, so that several can run at once.
# Usage: ui-harness.sh start [packdex-harness flags]   replaces one that runs
#        ui-harness.sh do <mygo-automation command>    as: do snapshot -i
#        ui-harness.sh states | status | stop
set -eu
root=$(cd "$(dirname "$0")/.." && pwd -P)

# A short path, for a socket has room for about 100 characters.
id=$(printf '%s' "$root" | cksum | cut -d ' ' -f 1)
base=${XDG_RUNTIME_DIR:-/tmp}
dir="$base/packdex-ui-$(id -u)-$id"
session="packdex-$id"

usage() {
  sed -n '5,7s/^# \{0,1\}//p' "$0" >&2
  exit 2
}

# The folder holds programs that are run, so it must be the user's alone. Without
# -p, mkdir fails for a folder or a link that someone else put there.
make_dir() { (umask 077 && mkdir "$dir"); }

# The PID of the harness, when it runs. A PID that another program has by now
# does not count.
running() {
  [ -f "$dir/pid" ] || return 1
  pid=$(cat "$dir/pid")
  case "$(ps -o args= -p "$pid" 2>/dev/null)" in
    "$dir/harness"*) echo "$pid" ;;
    *) return 1 ;;
  esac
}

automation() {
  # Its session file goes in this folder too, and so goes away with it.
  XDG_CACHE_HOME="$dir/cache" "$dir/automation" "$@" --session "$session"
}

stop() {
  if pid=$(running); then
    kill "$pid" 2>/dev/null || true
    tries=0
    while running >/dev/null; do
      tries=$((tries + 1))
      if [ "$tries" -gt 100 ]; then
        kill -9 "$pid" 2>/dev/null || true
        break
      fi
      sleep 0.1
    done
  fi
  [ ! -d "$dir" ] || rm -rf "$dir"
}

start() {
  stop
  make_dir
  (cd "$root/desktop" &&
    go build -o "$dir/harness" ./cmd/packdex-harness &&
    go build -o "$dir/automation" github.com/egoist/mygo/plugins/automation/cmd/mygo-automation)
  mkdir "$dir/tmp"
  # Its temporary folder is in ours, so that not even a kill leaves it behind.
  env -u DISPLAY -u WAYLAND_DISPLAY TMPDIR="$dir/tmp" MYGO_AUTOMATION="$dir/sock" \
    "$dir/harness" "$@" >"$dir/log" 2>&1 </dev/null &
  echo $! >"$dir/pid"
  tries=0
  until [ -S "$dir/sock" ]; do
    tries=$((tries + 1))
    if [ "$tries" -gt 100 ] || ! kill -0 "$(cat "$dir/pid")" 2>/dev/null; then
      echo 'ui-harness: the harness did not start:' >&2
      cat "$dir/log" >&2
      stop
      exit 1
    fi
    sleep 0.1
  done
  automation open --socket "$dir/sock"
  automation wait
}

[ $# -gt 0 ] || usage
command=$1
shift
case "$command" in
  start) start "$@" ;;
  do)
    if ! running >/dev/null; then
      echo 'ui-harness: nothing runs here; use: ui-harness.sh start' >&2
      exit 1
    fi
    automation "$@"
    ;;
  states) cd "$root/desktop" && go run ./cmd/packdex-harness -list ;;
  status) if pid=$(running); then echo "running, PID $pid, log $dir/log"; else echo 'not running'; fi ;;
  stop) stop ;;
  *) usage ;;
esac
