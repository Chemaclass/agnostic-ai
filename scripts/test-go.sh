#!/usr/bin/env bash
# Serial, internal/cli outlasts the default 10 minute go test timeout.
set -euo pipefail

flags=()
case "${1:-}" in
  "") ;;
  --race) flags=(-count=1 -race) ;;
  --short) flags=(-short) ;;
  *) printf 'usage: %s [--race|--short]\n' "$0" >&2; exit 2 ;;
esac

cli_package=$(go list ./internal/cli)
all_packages=$(go list ./...)
other_packages=()
found_cli=false
while IFS= read -r package; do
  if [[ "$package" == "$cli_package" ]]; then
    found_cli=true
  elif [[ -n "$package" ]]; then
    other_packages+=("$package")
  fi
done <<< "$all_packages"
if [[ "$found_cli" != true || ${#other_packages[@]} -eq 0 ]]; then
  printf 'test-go: could not split CLI and other packages\n' >&2
  exit 1
fi

set -m
pids=()
stop_children() {
  for pid in ${pids[@]+"${pids[@]}"}; do
    kill -TERM -- "-$pid" 2>/dev/null || true
  done
  for pid in ${pids[@]+"${pids[@]}"}; do
    wait "$pid" 2>/dev/null || true
  done
}
trap 'stop_children; exit 130' INT
trap 'stop_children; exit 143' TERM

run() {
  go test ${flags[@]+"${flags[@]}"} -timeout="${TEST_GO_TIMEOUT:-20m}" "$@" &
  pids+=("$!")
}

# Each pattern names top-level tests only; a "/" would match subtests. The
# last shard skips their union, so every test runs in exactly one shard.
cli_shards=(
  '^Test[A-D]'
  '^Test[E-HL]'
  '^TestImport_'
  '^TestImport[^_]'
  '^Test[M-R]'
  '^TestSync([^_]|_[A-K])'
  '^TestSync_[L-Z]'
)
run "${other_packages[@]}"
# Separate go test calls do not share a build, so the shards only link what
# this call compiled.
run ./internal/cli -run '^$'
if ! wait "${pids[1]}"; then
  printf 'test-go: internal/cli tests did not build, so no shard ran\n' >&2
  stop_children
  exit 1
fi
unset 'pids[1]'
for pattern in "${cli_shards[@]}"; do
  run ./internal/cli -run "$pattern"
done
run ./internal/cli -skip "$(IFS='|'; printf '%s' "${cli_shards[*]}")"

status=0
for i in "${!pids[@]}"; do
  if ! wait "${pids[$i]}"; then
    status=1
  fi
  unset 'pids[$i]'
done
exit "$status"
