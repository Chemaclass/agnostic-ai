#!/bin/sh
# make companion-e2e-live: builds the CLI and the live harness, seeds a
# throwaway home, runs the specs in ui/e2e/companion-live and stops every
# process it started, whatever the result.
set -u
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
die() {
  echo "companion-e2e-live: $*" >&2
  exit 1
}

for tool in go node npx sqlite3 ps; do
  command -v "$tool" >/dev/null 2>&1 || die "$tool is not on PATH"
done
[ -d "$root/ui/node_modules" ] || die "ui/node_modules is missing; run: cd ui && npm ci"
port=${COMPANION_LIVE_PORT:-4340}
case $port in
  '' | *[!0-9]*) die "COMPANION_LIVE_PORT must be a number, got '$port'" ;;
esac

unset E2ELIVE_ADDR
real_home=$HOME
case $(uname -s) in
  Darwin) real_config="$real_home/Library/Application Support" ;;
  *) real_config=${XDG_CONFIG_HOME:-$real_home/.config} ;;
esac

temp_root=$(cd "${TMPDIR:-/tmp}" && pwd -P) || die "no temporary folder"
COMPANION_LIVE_DIR=$(mktemp -d "$temp_root/companion-live.XXXXXX") || die "cannot create a folder under $temp_root"
COMPANION_LIVE_DIR=$(cd "$COMPANION_LIVE_DIR" && pwd -P)
touch "$COMPANION_LIVE_DIR/.companion-live"
mkdir -p "$COMPANION_LIVE_DIR/bin" "$COMPANION_LIVE_DIR/state" "$COMPANION_LIVE_DIR/tmp"
: >"$COMPANION_LIVE_DIR/state/pids.txt"

# The files the product itself writes to the person's real folders. The
# person's own apps write some of them too, so a change is reported, not failed.
real_files() {
  for file in "$real_home/.claude/settings.json" "$real_home/.codex/config.toml" "$real_home/.codex/hooks.json" "$real_home/.agnostic-ai/agnostic-ai.yaml" "$real_config/agnostic-ai/companion.json"; do
    if [ ! -e "$file" ]; then
      echo "$file absent"
    elif [ "$(uname -s)" = Darwin ]; then
      echo "$file $(stat -f '%m %z' "$file")"
    else
      echo "$file $(stat -c '%Y %s' "$file")"
    fi
  done
}
real_files >"$COMPANION_LIVE_DIR/real-before.txt"

remove_run_folder() {
  dir=$COMPANION_LIVE_DIR
  case $dir in
    "$temp_root"/companion-live.?*) ;;
    *) echo "not removing $dir: not a run folder under $temp_root" >&2; return 1 ;;
  esac
  [ -f "$dir/.companion-live" ] || { echo "not removing $dir: no run marker" >&2; return 1; }
  rm -r -f -- "$dir"
}

cleanup() {
  code=$?
  trap '' INT TERM HUP
  "$here/stop.sh" "$COMPANION_LIVE_DIR" || code=1
  real_files >"$COMPANION_LIVE_DIR/real-after.txt"
  if ! diff "$COMPANION_LIVE_DIR/real-before.txt" "$COMPANION_LIVE_DIR/real-after.txt" >/dev/null; then
    echo "note: a file in your real folders changed during the run (advisory; your own apps write these too):"
    diff "$COMPANION_LIVE_DIR/real-before.txt" "$COMPANION_LIVE_DIR/real-after.txt" | sed -n 's/^> /  /p'
  fi
  if [ "$code" -eq 0 ]; then
    remove_run_folder || code=1
  else
    echo "companion-e2e-live: failed (exit $code); logs, notes and traces are in $COMPANION_LIVE_DIR/state"
  fi
  exit "$code"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

export COMPANION_LIVE_DIR
export COMPANION_LIVE_PORT=$port
export AGNOSTIC_AI_BIN=$COMPANION_LIVE_DIR/bin/agnostic-ai

echo "== build"
(cd "$root" && go build -o "$AGNOSTIC_AI_BIN" ./cmd/agnostic-ai) || die "building agnostic-ai failed"
(cd "$root/companion" && go build -tags e2elive -o "$COMPANION_LIVE_DIR/bin/companion-live" .) || die "building the harness failed"

echo "== seed ($COMPANION_LIVE_DIR)"
(. "$here/env.sh" && node "$here/seed.mjs") || die "seeding failed"

echo "== start the harness on 127.0.0.1:$port"
"$here/start.sh" || die "the harness did not start"

echo "== run the specs"
E2ELIVE_RELEASE_BIN=${E2ELIVE_RELEASE_BIN:-$(command -v agnostic-ai || true)}
export E2ELIVE_RELEASE_BIN
cd "$root/ui" || exit 1
if [ -z "${E2E_CHROMIUM_PATH:-}" ]; then
  npx playwright install chromium || die "installing Chromium failed"
fi
npx playwright test --config playwright.companion-live.config.ts
