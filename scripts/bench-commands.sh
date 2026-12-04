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
BENCH_PAYLOADS="$BENCH_COMMANDS_ROOT/scripts/bench-payloads"

# Each row holds space-separated arguments and an optional tab-separated payload name.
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
hook paths --target claude	edit-spec.json
hook mailbox --target codex	mailbox.json
hook guard after-edit --target claude	edit-spec.json
hook guard after-edit --target claude	edit-note.json
hook guard stop	stop.json
hook memory --target codex	memory.json
hook approve --target claude	approve.json
project -- hook mailbox --target codex	mailbox.json
import all
EOF
}

bench_now_ms() {
  perl -MTime::HiRes=time -e 'printf "%.0f\n", time * 1000'
}

bench_commands_payload() {
  local payload="$1" dir="$2"
  if [ "$payload" = approve.json ]; then
    dir=$(CDPATH='' cd -- "$dir" && pwd -P) || return
    perl -MJSON::PP -e '
      local $/;
      my $payload = decode_json(<STDIN>);
      my $cwd = $ARGV[0];
      utf8::decode($cwd);
      $payload->{cwd} = $cwd;
      print JSON::PP->new->canonical->ascii->encode($payload), "\n";
    ' "$dir" <"$BENCH_PAYLOADS/$payload"
  else
    cat "$BENCH_PAYLOADS/$payload"
  fi
}

bench_commands_exec() {
  local scratch="$1"
  shift
  if [ -z "$scratch" ]; then
    "$@"
    return
  fi
  env -i PATH="$PATH" HOME="$scratch/home" USERPROFILE="$scratch/home" \
    APPDATA="$scratch/appdata" LOCALAPPDATA="$scratch/localappdata" \
    TMPDIR="$scratch/tmp" TMP="$scratch/tmp" TEMP="$scratch/tmp" \
    XDG_CONFIG_HOME="$scratch/config" XDG_CACHE_HOME="$scratch/cache" XDG_DATA_HOME="$scratch/data" \
    AGNOSTIC_AI_HOME="$scratch/agnostic" CLAUDE_CONFIG_DIR="$scratch/claude" CODEX_HOME="$scratch/codex" \
    AGNOSTIC_AI_NO_UPDATE_CHECK=1 AGNOSTIC_AI_APPROVALS=ask \
    GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null LC_ALL=C TZ=UTC "$@"
}

bench_commands_environment() {
  local scratch="$1"
  mkdir -p "$scratch"/{home,appdata,localappdata,config,cache,data,agnostic,claude,codex,tmp}
}

bench_commands_project_pin() {
  local bin="$1" scratch="${2:-}" version
  version=$(bench_commands_exec "$scratch" "$bin" --version) || return
  version=${version##* }
  if [[ ! "$version" =~ ^v?[0-9]+\.[0-9]+\.[0-9]+([-+][A-Za-z0-9.+-]+)?$ ]]; then
    printf 'error: %s did not report a version usable as a project pin\n' "$bin" >&2
    return 1
  fi
  printf '%s\n' "$version"
}

bench_commands_project_fixture() {
  local dir="$1" bin="$2" pin="$3"
  mkdir -p "$dir/node_modules/.bin"
  printf 'version: 1\ntargets: [codex]\n' >"$dir/agnostic-ai.yaml"
  printf '{"devDependencies":{"agnostic-ai":"%s"}}\n' "$pin" >"$dir/package.json"
  ln -sf "$bin" "$dir/node_modules/.bin/agnostic-ai"
}

# bench_commands_run <bin> <project-dir> <runs> [mode] [environment-dir]
bench_commands_run() {
  local bin="$1" dir="$2" runs="$3" mode="${4:-synced}" scratch="${5:-$2/.bench-runner}"
  local line payload workdir input pin best best_code start end took code i
  local -a args
  bench_commands_environment "$scratch"
  while IFS=$'\t' read -r line payload; do
    read -r -a args <<<"$line"
    workdir="$dir"
    input=/dev/null
    if [ "${args[0]}" = project ]; then
      workdir="$scratch/project-mailbox"
      pin=$(bench_commands_project_pin "$bin" "$scratch") || return
      bench_commands_project_fixture "$workdir" "$bin" "$pin"
    fi
    if [ -n "$payload" ]; then
      input="$scratch/input.json"
      bench_commands_payload "$payload" "$workdir" >"$input"
      line="$line ($payload)"
    fi
    best=""
    best_code=0
    for ((i = 0; i < runs; i++)); do
      start=$(bench_now_ms)
      code=0
      (cd "$workdir" && bench_commands_exec "$scratch" "$bin" "${args[@]}" <"$input" >/dev/null 2>&1) || code=$?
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
  local bin="$1" dir="$2" specs="$3" scratch="${4:-}"
  (cd "$BENCH_COMMANDS_ROOT" && AGNOSTIC_AI_BENCH_FIXTURE="$dir" AGNOSTIC_AI_BENCH_SPECS="$specs" \
    go test -count=1 -run '^TestWriteBenchFixture$' ./internal/cli/ >&2)
  mkdir -p "$dir/docs" "$dir/.agnostic-ai/memory"
  printf 'Benchmark fixture note.\n' >"$dir/docs/bench-note.md"
  printf '# Project memory\n\n- Benchmark fixture fact.\n' >"$dir/.agnostic-ai/memory/MEMORY.md"
  (cd "$dir" && bench_commands_exec "$scratch" git init -q && bench_commands_exec "$scratch" "$bin" sync -q &&
    bench_commands_exec "$scratch" git add -A && bench_commands_exec "$scratch" git -c user.name=bench -c user.email=bench@localhost \
    -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q --no-verify -m fixture)
}

bench_commands_no_ledger() {
  local dir="$1" scratch="${2:-}"
  mkdir -p "$dir/.claude"
  printf '{"version":"0.0.1","configurations":[]}\n' >"$dir/.claude/launch.json"
  # The Goose manifest stays on disk but is not a tracked leftover in this fixture.
  (cd "$dir" && bench_commands_exec "$scratch" git add -f .claude/launch.json &&
    bench_commands_exec "$scratch" git rm -q --cached --ignore-unmatch -- .agents/plugins/agnostic-ai/plugin.json &&
    bench_commands_exec "$scratch" git -c user.name=bench -c user.email=bench@localhost \
    -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q --no-verify -m 'prepare no-ledger fixture')
  mv "$dir/.agnostic-ai/.sync-state" "$dir/.bench-sync-state"
}

bench_commands_main() {
  local bin="$BENCH_COMMANDS_ROOT/agnostic-ai" specs=500 runs=3 dir no_ledger scratch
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
  scratch="$BENCH_COMMANDS_DIR/environment"
  bench_commands_environment "$scratch"
  mkdir "$dir"
  bench_commands_prepare "$bin" "$dir" "$specs" "$scratch"
  cp -R -P "$dir" "$no_ledger"
  bench_commands_no_ledger "$no_ledger" "$scratch"
  printf '# %s specs, best of %s runs, %s\n' "$specs" "$runs" "$(bench_commands_exec "$scratch" "$bin" --version)"
  bench_commands_run "$bin" "$dir" "$runs" synced "$scratch"
  bench_commands_run "$bin" "$no_ledger" "$runs" no-ledger "$scratch"
}

if [ "${BASH_SOURCE[0]}" = "$0" ]; then
  case "${1:-}" in
    --record|--compare) exec python3 "$BENCH_COMMANDS_ROOT/scripts/bench-recordings.py" "$@" ;;
    --project-mailbox) shift; exec python3 "$BENCH_COMMANDS_ROOT/scripts/bench-project-mailbox.py" "$@" ;;
    *) bench_commands_main "$@" ;;
  esac
fi
