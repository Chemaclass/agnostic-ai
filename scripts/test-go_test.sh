#!/usr/bin/env bash

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
workers="other a-d e-hl import-underscore import-other m-r sync-a-k sync-l-z rest"
rest_skip='^Test[A-D]|^Test[E-HL]|^TestImport_|^TestImport[^_]|^Test[M-R]|^TestSync([^_]|_[A-K])|^TestSync_[L-Z]'

function set_up() {
  dir="$(mktemp -d)"
  mkdir -p "$dir/bin" "$dir/calls"
  cat > "$dir/bin/go" <<'STUB'
#!/usr/bin/env bash
if [[ "$1" == list ]]; then
  if [[ "${FAIL_LIST:-}" == 1 ]]; then exit 1; fi
  if [[ "$2" == ./internal/cli ]]; then
    printf '%s\n' example/internal/cli
  else
    printf '%s\n' example/cmd example/internal/cli example/tests/integration
  fi
  exit 0
fi
kind=other
for arg in "$@"; do
  case "$arg" in
    '^$') kind=build ;;
    '^Test[A-D]') kind=a-d ;;
    '^Test[E-HL]') kind=e-hl ;;
    '^TestImport_') kind=import-underscore ;;
    '^TestImport[^_]') kind=import-other ;;
    '^Test[M-R]') kind=m-r ;;
    '^TestSync([^_]|_[A-K])') kind=sync-a-k ;;
    '^TestSync_[L-Z]') kind=sync-l-z ;;
    -skip) kind=rest ;;
  esac
done
printf '%s\n' "$@" > "$CALLS_DIR/$kind"
if [[ "${BLOCK_TEST:-}" == 1 && "$kind" != build ]]; then
  sleep 60 &
  printf '%s\n' "$!" > "$CALLS_DIR/$kind-child"
  wait "$!"
fi
if [[ "${FAIL_TEST:-}" == "$kind" ]]; then
  if [[ "$kind" == build && "${BLOCK_TEST:-}" == 1 ]]; then
    for _ in $(seq 50); do
      [[ -s "$CALLS_DIR/other-child" ]] && break
      sleep 0.1
    done
  fi
  exit 1
fi
STUB
  chmod +x "$dir/bin/go"
}

function tear_down() {
  local root resolved
  root="$(cd "${TMPDIR:-/tmp}" && pwd -P)"
  resolved="$(cd "$dir" && pwd -P)"
  case "$resolved" in "$root"/*) ;; *) return 1 ;; esac
  printf 'Removing %s\n' "$resolved"
  rm -rf "$resolved"
}

function test_runs_all_packages_and_complementary_cli_shards() {
  PATH="$dir/bin:$PATH" CALLS_DIR="$dir/calls" "$SCRIPT_DIR/test-go.sh"
  assert_successful_code "$?"
  assert_equals $'test\n-timeout=20m\nexample/cmd\nexample/tests/integration' "$(cat "$dir/calls/other")"
  assert_equals $'test\n-timeout=20m\n./internal/cli\n-run\n^$' "$(cat "$dir/calls/build")"
  assert_equals $'test\n-timeout=20m\n./internal/cli\n-run\n^Test[A-D]' "$(cat "$dir/calls/a-d")"
  assert_equals $'test\n-timeout=20m\n./internal/cli\n-run\n^Test[E-HL]' "$(cat "$dir/calls/e-hl")"
  assert_equals $'test\n-timeout=20m\n./internal/cli\n-run\n^TestImport_' "$(cat "$dir/calls/import-underscore")"
  assert_equals $'test\n-timeout=20m\n./internal/cli\n-run\n^TestImport[^_]' "$(cat "$dir/calls/import-other")"
  assert_equals $'test\n-timeout=20m\n./internal/cli\n-run\n^Test[M-R]' "$(cat "$dir/calls/m-r")"
  assert_equals $'test\n-timeout=20m\n./internal/cli\n-run\n^TestSync([^_]|_[A-K])' "$(cat "$dir/calls/sync-a-k")"
  assert_equals $'test\n-timeout=20m\n./internal/cli\n-run\n^TestSync_[L-Z]' "$(cat "$dir/calls/sync-l-z")"
  assert_equals "$(printf 'test\n-timeout=20m\n./internal/cli\n-skip\n%s' "$rest_skip")" "$(cat "$dir/calls/rest")"
}

function test_race_flag_adds_race_and_disables_the_cache() {
  PATH="$dir/bin:$PATH" CALLS_DIR="$dir/calls" "$SCRIPT_DIR/test-go.sh" --race
  assert_successful_code "$?"
  assert_equals $'test\n-count=1\n-race\n-timeout=20m\nexample/cmd\nexample/tests/integration' "$(cat "$dir/calls/other")"
  assert_equals $'test\n-count=1\n-race\n-timeout=20m\n./internal/cli\n-run\n^$' "$(cat "$dir/calls/build")"
  assert_equals "$(printf 'test\n-count=1\n-race\n-timeout=20m\n./internal/cli\n-skip\n%s' "$rest_skip")" "$(cat "$dir/calls/rest")"
}

function test_short_flag_skips_the_slow_tests() {
  PATH="$dir/bin:$PATH" CALLS_DIR="$dir/calls" "$SCRIPT_DIR/test-go.sh" --short
  assert_successful_code "$?"
  assert_equals $'test\n-short\n-timeout=20m\nexample/cmd\nexample/tests/integration' "$(cat "$dir/calls/other")"
  assert_equals $'test\n-short\n-timeout=20m\n./internal/cli\n-run\n^$' "$(cat "$dir/calls/build")"
  assert_equals $'test\n-short\n-timeout=20m\n./internal/cli\n-run\n^Test[A-D]' "$(cat "$dir/calls/a-d")"
  assert_equals "$(printf 'test\n-short\n-timeout=20m\n./internal/cli\n-skip\n%s' "$rest_skip")" "$(cat "$dir/calls/rest")"
}

function test_rejects_unknown_arguments() {
  local result=0
  PATH="$dir/bin:$PATH" CALLS_DIR="$dir/calls" "$SCRIPT_DIR/test-go.sh" --bogus 2>/dev/null || result=$?
  assert_equals 2 "$result"
  assert_equals 0 "$(find "$dir/calls" -type f | wc -l | tr -d ' ')"
}

function test_reports_failure_from_each_worker() {
  local worker result
  for worker in $workers; do
    result=0
    PATH="$dir/bin:$PATH" CALLS_DIR="$dir/calls" FAIL_TEST="$worker" "$SCRIPT_DIR/test-go.sh" || result=$?
    assert_equals 1 "$result"
  done
}

function test_build_failure_runs_no_shard_and_stops_other_packages() {
  local result=0 pid running=0
  PATH="$dir/bin:$PATH" CALLS_DIR="$dir/calls" BLOCK_TEST=1 FAIL_TEST=build "$SCRIPT_DIR/test-go.sh" 2>"$dir/stderr" || result=$?
  assert_equals 1 "$result"
  assert_equals 'test-go: internal/cli tests did not build, so no shard ran' "$(cat "$dir/stderr")"
  assert_equals $'build\nother' "$(find "$dir/calls" -type f ! -name '*-child' -exec basename {} \; | sort)"
  assert_file_exists "$dir/calls/other-child"
  if [[ -s "$dir/calls/other-child" ]]; then
    pid=$(cat "$dir/calls/other-child")
    for _ in $(seq 50); do
      kill -0 "$pid" 2>/dev/null || break
      sleep 0.1
    done
    if kill -0 "$pid" 2>/dev/null; then
      running=1
      kill -TERM "$pid" 2>/dev/null || true
    fi
  fi
  assert_equals 0 "$running"
}

function test_each_shard_pattern_claims_the_names_it_should() {
  local cli_shards name expected i matches shard want
  eval "$(sed -n '/^cli_shards=(/,/^)/p' "$SCRIPT_DIR/test-go.sh")"
  assert_equals 7 "${#cli_shards[@]}"
  while read -r name expected; do
    matches=0
    shard=rest
    for i in "${!cli_shards[@]}"; do
      if LC_ALL=C bash -c '[[ $1 =~ $2 ]]' _ "$name" "${cli_shards[$i]}"; then
        matches=$((matches + 1))
        shard=$i
      fi
    done
    want=1
    [[ "$expected" == rest ]] && want=0
    assert_equals "$name $expected $want" "$name $shard $matches"
  done <<'NAMES'
TestA 0
TestL 1
TestImport_X 2
TestImporter 3
TestM 4
TestSyncer 5
TestSync_K 5
TestSync_L 6
TestSync rest
TestImport rest
TestZ rest
Test_x rest
NAMES
}

function test_fails_before_running_tests_if_package_listing_fails() {
  local result=0
  PATH="$dir/bin:$PATH" CALLS_DIR="$dir/calls" FAIL_LIST=1 "$SCRIPT_DIR/test-go.sh" || result=$?
  assert_equals 1 "$result"
  assert_equals 0 "$(find "$dir/calls" -type f | wc -l | tr -d ' ')"
}

function test_termination_stops_worker_process_groups() {
  local launcher result pid running=0
  PATH="$dir/bin:$PATH" CALLS_DIR="$dir/calls" BLOCK_TEST=1 "$SCRIPT_DIR/test-go.sh" >/dev/null 2>&1 &
  launcher=$!
  for _ in $(seq 100); do
    [[ $(find "$dir/calls" -name '*-child' | wc -l | tr -d ' ') == 9 ]] && break
    sleep 0.1
  done
  kill -TERM "$launcher"
  result=0
  wait "$launcher" || result=$?
  assert_equals 143 "$result"
  for worker in $workers; do
    if [[ ! -f "$dir/calls/$worker-child" ]]; then
      running=1
      continue
    fi
    pid=$(cat "$dir/calls/$worker-child")
    # The signal reaches the child at once, but it may take a moment to exit.
    for _ in $(seq 50); do
      kill -0 "$pid" 2>/dev/null || break
      sleep 0.1
    done
    if kill -0 "$pid" 2>/dev/null; then
      running=1
      kill -TERM "$pid" 2>/dev/null || true
    fi
  done
  assert_equals 0 "$running"
}
