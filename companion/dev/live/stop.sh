#!/bin/sh
# Stops what a run started, by recorded PID, and nothing else. Each line of
# state/pids.txt is "<pid> <word of its command line>"; a process is signalled
# only while its command line still has that word, so a reused PID is safe.
# Usage: stop.sh [run-folder]   (default COMPANION_LIVE_DIR)
dir=${1:-${COMPANION_LIVE_DIR:-}}
list=$dir/state/pids.txt
[ -n "$dir" ] && [ -f "$list" ] || exit 0

still() {
  [ -n "$2" ] || return 1
  command=$(ps -p "$1" -o command= 2>/dev/null) || return 1
  case $command in
    *"$2"*) return 0 ;;
  esac
  return 1
}
signal() {
  while read -r pid match; do
    [ -n "$pid" ] && still "$pid" "$match" && kill "-$1" "$pid" 2>/dev/null
  done <"$list"
}
running() {
  left=
  while read -r pid match; do
    [ -n "$pid" ] && still "$pid" "$match" && left="$left $pid"
  done <"$list"
  [ -n "$left" ]
}

signal TERM
tries=0
while running && [ "$tries" -lt 25 ]; do
  sleep 0.2
  tries=$((tries + 1))
done
if running; then
  signal KILL
  sleep 1
fi
if running; then
  echo "still running after stop:$left" >&2
  exit 1
fi
