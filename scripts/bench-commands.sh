#!/usr/bin/env bash
#
# bench-commands.sh - time commands on the benchmark fixture with a built binary.
#
# The fixture is the one `make bench` uses (benchProject in
# internal/cli/bench_test.go): N rules, N agents, and N skills plus a few
# hooks, MCP servers, and commands, synced to every target. Each command
# runs --runs times and reports its fastest run.
#
# Usage:
#   scripts/bench-commands.sh [--bin <agnostic-ai>] [--specs N] [--runs N]
#   scripts/bench-commands.sh --project-mailbox --baseline <bin> [--candidate <bin>] [--runs N]
#
# `import all` runs last because it writes specs into the fixture.
#
# Prints "<ms>\t<exit>\t<command>" per command. A non-zero exit is reported,
# not fatal: doctor exits 1 when it has findings.
#
# Portable: POSIX-ish bash plus perl for millisecond timing. No GNU-only flags.

set -euo pipefail

BENCH_COMMANDS_ROOT=$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)

# bench_commands_list prints one command per line, arguments split by spaces.
bench_commands_list() {
  if [ "${1:-synced}" = no-ledger ]; then
    printf '%s\n' status doctor 'sync --dry-run'
    return
  fi
  cat <<'EOF'
list
validate
lint
status
doctor
sync
sync --check
sync --dry-run
sync -t claude
graph
compare claude codex
render .agnostic-ai/rules/rule-0000.md
explain .agnostic-ai/rules/rule-0000.md
explain --context --target claude
why CLAUDE.md
migrate --dry-run
import all
EOF
}

bench_now_ms() {
  perl -MTime::HiRes=time -e 'printf "%.0f\n", time * 1000'
}

# bench_commands_run <bin> <project-dir> <runs> times each command in the dir.
bench_commands_run() {
  local bin="$1" dir="$2" runs="$3" mode="${4:-synced}" line best best_code start end took code i
  local -a args
  while IFS= read -r line; do
    read -r -a args <<<"$line"
    best=""
    best_code=0
    for ((i = 0; i < runs; i++)); do
      start=$(bench_now_ms)
      code=0
      (cd "$dir" && "$bin" "${args[@]}" >/dev/null 2>&1) || code=$?
      end=$(bench_now_ms)
      took=$((end - start))
      if [ -z "$best" ] || [ "$took" -lt "$best" ]; then
        best=$took
        best_code=$code
      fi
    done
    if [ "$mode" = no-ledger ]; then
      line="$line (no ledger)"
    fi
    printf '%s\t%s\t%s\n' "$best" "$best_code" "$line"
  done < <(bench_commands_list "$mode")
}

bench_commands_prepare() {
  local bin="$1" dir="$2" specs="$3"
  (cd "$BENCH_COMMANDS_ROOT" && AGNOSTIC_AI_BENCH_FIXTURE="$dir" AGNOSTIC_AI_BENCH_SPECS="$specs" \
    go test -count=1 -run '^TestWriteBenchFixture$' ./internal/cli/ >&2)
  (cd "$dir" && git init -q && "$bin" sync -q && git add -A && git -c user.name=bench -c user.email=bench@localhost \
    -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q --no-verify -m fixture)
}

bench_commands_no_ledger() {
  local dir="$1"
  mkdir -p "$dir/.claude"
  printf '{"version":"0.0.1","configurations":[]}\n' >"$dir/.claude/launch.json"
  (cd "$dir" && git add -f .claude/launch.json && git -c user.name=bench -c user.email=bench@localhost \
    -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q --no-verify -m 'hand-written launch config')
  mv "$dir/.agnostic-ai/.sync-state" "$dir/.bench-sync-state"
}

bench_commands_main() {
  local bin="$BENCH_COMMANDS_ROOT/agnostic-ai" specs=500 runs=3 dir no_ledger
  while [ $# -gt 0 ]; do
    case "$1" in
      --bin) bin="${2:?--bin needs a path}"; shift 2 ;;
      --specs) specs="${2:?--specs needs a number}"; shift 2 ;;
      --runs) runs="${2:?--runs needs a number}"; shift 2 ;;
      *) printf 'error: unknown argument %s\n' "$1" >&2; return 2 ;;
    esac
  done
  case "$specs$runs" in
    *[!0-9]*) printf 'error: --specs and --runs need positive integers\n' >&2; return 2 ;;
  esac
  [ "$specs" -ge 1 ] && [ "$runs" -ge 1 ] || { printf 'error: --specs and --runs need positive integers\n' >&2; return 2; }
  [ -x "$bin" ] || { printf 'error: no binary at %s; run make build\n' "$bin" >&2; return 1; }
  bin="$(CDPATH='' cd -- "$(dirname -- "$bin")" && pwd)/$(basename -- "$bin")"
  BENCH_COMMANDS_DIR=$(mktemp -d)
  trap 'rm -rf "$BENCH_COMMANDS_DIR"' EXIT
  dir="$BENCH_COMMANDS_DIR/synced"
  no_ledger="$BENCH_COMMANDS_DIR/no-ledger"
  mkdir "$dir"
  bench_commands_prepare "$bin" "$dir" "$specs"
  cp -R -P "$dir" "$no_ledger"
  bench_commands_no_ledger "$no_ledger"
  printf '# %s specs, best of %s runs, %s\n' "$specs" "$runs" "$("$bin" --version)"
  bench_commands_run "$bin" "$dir" "$runs"
  bench_commands_run "$bin" "$no_ledger" "$runs" no-ledger
}

if [ "${BASH_SOURCE[0]}" = "$0" ]; then
  case "${1:-}" in
    --record|--compare) exec python3 "$BENCH_COMMANDS_ROOT/scripts/bench-recordings.py" "$@" ;;
    --project-mailbox) shift; exec python3 "$BENCH_COMMANDS_ROOT/scripts/bench-project-mailbox.py" "$@" ;;
    *) bench_commands_main "$@" ;;
  esac
fi
