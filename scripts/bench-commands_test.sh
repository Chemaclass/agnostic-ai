#!/usr/bin/env bash

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck disable=SC1091
source "$SCRIPT_DIR/bench-commands.sh"

function set_up() {
  dir="$(mktemp -d)"
  # shellcheck disable=SC2016 # the stub reads its own $1
  printf '#!/usr/bin/env bash\n[ "$1" = --version ] && { printf "agnostic-ai version 0.1.0\\n"; exit 0; }\n[ "$1" = doctor ] && exit 1\nexit 0\n' >"$dir/bin"
  chmod +x "$dir/bin"
}

function tear_down() {
  rm -rf "$dir"
}

function test_reports_one_line_per_command() {
  local out
  out="$(bench_commands_run "$dir/bin" "$dir" 1)"
  assert_equals "$(bench_commands_list | wc -l | tr -d ' ')" "$(printf '%s\n' "$out" | wc -l | tr -d ' ')"
}

function test_reports_the_exit_code_without_failing() {
  local out
  out="$(bench_commands_run "$dir/bin" "$dir" 1)"
  assert_successful_code "$?"
  assert_matches $'^[0-9]+\t1\tdoctor$' "$(printf '%s\n' "$out" | grep doctor)"
  assert_matches $'^[0-9]+\t0\tcompare claude codex$' "$(printf '%s\n' "$out" | grep compare)"
}

function test_feeds_each_hook_and_prepares_the_pinned_mailbox_project() {
  cat >"$dir/bin" <<'EOF'
#!/usr/bin/env bash
if [ "$1" = --version ]; then
  printf 'agnostic-ai version 0.1.0\n'
  exit
fi
[ "$1" = hook ] || [ "$1" = project ] || exit 0
IFS= read -r payload || exit 10
case "$HOME" in */.bench-runner/home) ;; *) exit 11 ;; esac
case "$*" in
  'hook paths --target claude') [[ "$payload" == *'rule-0000.md'* ]] ;;
  'hook mailbox --target codex') [[ "$payload" == *'UserPromptSubmit'* ]] ;;
  'hook guard after-edit --target claude')
    [[ "$payload" == *'rule-0000.md'* ]] && exit 6
    [[ "$payload" == *'docs/bench-note.md'* ]] && exit 7
    exit 12 ;;
  'hook guard stop') [[ "$payload" == *'"Stop"'* && "$payload" != *'stop_hook_active'* ]] ;;
  'hook memory --target codex') [[ "$payload" == *'"SessionStart"'* ]] ;;
  'hook approve --target claude')
    [[ "$AGNOSTIC_AI_APPROVALS" == ask && "$payload" == *'"PermissionRequest"'* && "$payload" == *"$PWD"* ]] ;;
  'project -- hook mailbox --target codex')
    [ "$(readlink node_modules/.bin/agnostic-ai)" = "$0" ] &&
      grep -q '"agnostic-ai":"0.1.0"' package.json && [[ "$payload" == *'UserPromptSubmit'* ]] ;;
  *) exit 13 ;;
esac
EOF
  local out
  out="$(bench_commands_run "$dir/bin" "$dir" 1)"
  assert_successful_code "$?"
  assert_matches $'^[0-9]+\t0\thook paths --target claude \(edit-spec.json\)$' "$(printf '%s\n' "$out" | grep 'hook paths')"
  assert_matches $'^[0-9]+\t0\thook mailbox --target codex \(mailbox.json\)$' "$(printf '%s\n' "$out" | grep $'\thook mailbox')"
  assert_matches $'^[0-9]+\t6\thook guard after-edit --target claude \(edit-spec.json\)$' "$(printf '%s\n' "$out" | grep 'after-edit.*edit-spec')"
  assert_matches $'^[0-9]+\t7\thook guard after-edit --target claude \(edit-note.json\)$' "$(printf '%s\n' "$out" | grep 'after-edit.*edit-note')"
  assert_matches $'^[0-9]+\t0\thook guard stop \(stop.json\)$' "$(printf '%s\n' "$out" | grep 'guard stop')"
  assert_matches $'^[0-9]+\t0\thook memory --target codex \(memory.json\)$' "$(printf '%s\n' "$out" | grep 'hook memory')"
  assert_matches $'^[0-9]+\t0\thook approve --target claude \(approve.json\)$' "$(printf '%s\n' "$out" | grep 'hook approve')"
  assert_matches $'^[0-9]+\t0\tproject -- hook mailbox --target codex \(mailbox.json\)$' "$(printf '%s\n' "$out" | grep 'project -- hook mailbox')"
}

function test_refuses_a_missing_binary() {
  local out
  out="$(bench_commands_main --bin "$dir/missing" 2>&1)"
  assert_general_error "$?"
  assert_contains "no binary at" "$out"
}

function test_refuses_a_run_count_below_one() {
  local out
  out="$(bench_commands_main --bin "$dir/bin" --runs 0 2>&1)"
  assert_exit_code 2
  assert_contains "positive integers" "$out"
}

function test_no_ledger_reports_read_only_commands() {
  local out
  out="$(bench_commands_run "$dir/bin" "$dir" 1 no-ledger)"
  assert_equals 3 "$(printf '%s\n' "$out" | wc -l | tr -d ' ')"
  assert_matches $'^[0-9]+\t0\tstatus \(no ledger\)$' "$(printf '%s\n' "$out" | grep status)"
  assert_matches $'^[0-9]+\t1\tdoctor \(no ledger\)$' "$(printf '%s\n' "$out" | grep doctor)"
  assert_matches $'^[0-9]+\t0\tsync --dry-run \(no ledger\)$' "$(printf '%s\n' "$out" | grep sync)"
}

function test_no_ledger_uses_a_copy_from_before_import() {
  local out
  out="$(
    bench_commands_prepare() { touch "$2/original"; }
    bench_commands_no_ledger() { test -f "$1/original" && test ! -e "$1/imported"; }
    bench_commands_run() {
      if [ "${4:-synced}" = synced ]; then
        touch "$2/imported"
      elif [ -f "$2/original" ] && [ ! -e "$2/imported" ]; then
        printf '%s\n' 'clean no-ledger fixture'
      fi
    }
    bench_commands_main --bin "$dir/bin" --runs 1
  )"
  assert_successful_code "$?"
  assert_contains 'clean no-ledger fixture' "$out"
}

function test_no_ledger_untracks_only_the_goose_manifest() {
  local fixture="$dir/fixture" scratch="$dir/environment" plugin=.agents/plugins/agnostic-ai/plugin.json
  mkdir -p "$fixture/.agnostic-ai" "$fixture/.vscode" "$fixture/$(dirname "$plugin")"
  printf 'ledger\n' >"$fixture/.agnostic-ai/.sync-state"
  printf 'goose manifest\n' >"$fixture/$plugin"
  printf 'vscode settings\n' >"$fixture/.vscode/settings.json"
  bench_commands_environment "$scratch"
  bench_commands_exec "$scratch" git -C "$fixture" init -q
  bench_commands_exec "$scratch" git -C "$fixture" add -A
  bench_commands_exec "$scratch" git -C "$fixture" -c user.name=bench -c user.email=bench@localhost \
    -c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q --no-verify -m fixture

  bench_commands_no_ledger "$fixture" "$scratch"
  assert_equals 'goose manifest' "$(cat "$fixture/$plugin")"
  assert_equals '' "$(bench_commands_exec "$scratch" git -C "$fixture" ls-files -- "$plugin")"
  assert_equals $'.claude/launch.json\n.vscode/settings.json' \
    "$(bench_commands_exec "$scratch" git -C "$fixture" ls-files -- .claude/launch.json .vscode/settings.json)"
}

function test_recording_comparison_controls() {
  local out
  out="$(python3 "$SCRIPT_DIR/bench-recordings_test.py" 2>&1)"
  assert_successful_code "$?"
  assert_contains "OK" "$out"
}
