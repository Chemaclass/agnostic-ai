#!/usr/bin/env bash
export LC_ALL=C
handoff_read_native() {
  handoff_payload=
  handoff_read_started=$SECONDS
  if IFS= read -r -d '' -n 65537 -t 2 handoff_payload; then
    return 1
  else
    handoff_read_status=$?
    [ "$handoff_read_status" -eq 1 ] || return 1
  fi
  # Bash 3.2 returns EOF status for a timed read, so reject the deadline too.
  [ "$((SECONDS - handoff_read_started))" -lt 2 ] || return 1
  [ "${#handoff_payload}" -le 65536 ] || return 1
  handoff_input=$(printf '%s' "$handoff_payload" | LC_ALL=C awk '
function fail() { exit 1 }
function ws() { while (match(substr(s, p, 4096), /^[ \t\n\r]+/)) p += RLENGTH }
function hex(h, v, i) {
  v = 0
  for (i = 1; i <= 4; i++) v = v * 16 + index("0123456789abcdef", tolower(substr(h, i, 1))) - 1
  return v
}
function codepoint(h, low) {
  if (h == 0) { string_nul = 1; return "?" }
  if (h >= 55296 && h <= 56319) {
    if (substr(s, p, 2) != "\\u") fail()
    low = substr(s, p + 2, 4)
    if (low !~ /^[0-9A-Fa-f][0-9A-Fa-f][0-9A-Fa-f][0-9A-Fa-f]$/) fail()
    low = hex(low)
    if (low < 56320 || low > 57343) fail()
    p += 6
    h = 65536 + (h - 55296) * 1024 + low - 56320
  } else if (h >= 56320 && h <= 57343) fail()
  if (h < 128) return sprintf("%c", h)
  if (h < 2048) return sprintf("%c%c", 192 + int(h / 64), 128 + h % 64)
  if (h < 65536) return sprintf("%c%c%c", 224 + int(h / 4096), 128 + int(h / 64) % 64, 128 + h % 64)
  return sprintf("%c%c%c%c", 240 + int(h / 262144), 128 + int(h / 4096) % 64, 128 + int(h / 64) % 64, 128 + h % 64)
}
function str(out, c, h) {
  if (substr(s, p, 1) != "\"") fail()
  p++
  out = ""
  string_nul = 0
  while (p <= n) {
    if (match(substr(s, p, 4096), /^[^"\\]+/)) {
      c = substr(s, p, RLENGTH)
      if (c ~ /[\001-\037]/) fail()
      out = out c
      p += RLENGTH
      continue
    }
    c = substr(s, p, 1)
    if (c == "\"") { p++; return out }
    if (c != "\\") fail()
    c = substr(s, p + 1, 1)
    p += 2
    if (c == "n") out = out "\n"
    else if (c == "t") out = out "\t"
    else if (c == "r") out = out sprintf("%c", 13)
    else if (c == "b") out = out sprintf("%c", 8)
    else if (c == "f") out = out sprintf("%c", 12)
    else if (c == "\"" || c == "\\" || c == "/") out = out c
    else if (c == "u") {
      h = substr(s, p, 4)
      if (h !~ /^[0-9A-Fa-f][0-9A-Fa-f][0-9A-Fa-f][0-9A-Fa-f]$/) fail()
      p += 4
      out = out codepoint(hex(h))
    } else fail()
  }
  fail()
}
function value(depth, c, start, number) {
  if (++tokens > 10000) fail()
  ws()
  c = substr(s, p, 1)
  if (c == "{") return obj(0, depth + 1)
  if (c == "[") return arr(depth + 1)
  if (c == "\"") { last = str(); return "s" }
  if (substr(s, p, 4) == "true" || substr(s, p, 4) == "null") { p += 4; return "x" }
  if (substr(s, p, 5) == "false") { p += 5; return "x" }
  start = p
  while (match(substr(s, p, 4096), /^[-+0-9.eE]+/)) p += RLENGTH
  number = substr(s, start, p - start)
  if (number ~ /^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][-+]?[0-9]+)?$/) return "x"
  fail()
}
function arr(depth) {
  if (depth > 32) fail()
  p++
  ws()
  if (substr(s, p, 1) == "]") { p++; return "x" }
  while (1) {
    value(depth)
    ws()
    if (substr(s, p, 1) == ",") { p++; continue }
    if (substr(s, p, 1) == "]") { p++; return "x" }
    fail()
  }
}
function obj(top, depth, k, t) {
  if (depth > 32) fail()
  p++
  ws()
  if (substr(s, p, 1) == "}") { p++; return "x" }
  while (1) {
    ws()
    k = str()
    ws()
    if (substr(s, p, 1) != ":") fail()
    p++
    t = value(depth)
    if (top && k == "cwd") {
      count++
      if (t != "s" || last == "" || string_nul) fail()
      cwd = last
    }
    ws()
    if (substr(s, p, 1) == ",") { p++; continue }
    if (substr(s, p, 1) == "}") { p++; return "x" }
    fail()
  }
}
{ s = s $0 "\n" }
END {
  n = length(s)
  p = 1
  ws()
  if (p > n) { printf "fallback."; exit 0 }
  if (substr(s, p, 1) != "{") fail()
  obj(1, 1)
  ws()
  if (p <= n || count > 1) fail()
  if (count == 0) printf "fallback."
  else printf "cwd:%s.", cwd
}') || return 1
  handoff_input=${handoff_input%.}
  case "$handoff_input" in
    fallback) ;;
    cwd:*)
      handoff_native=${handoff_input#cwd:}
      case "$handoff_native" in
        [A-Za-z]:[\\/]*) handoff_native=${handoff_native//\\//} ;;
        \\\\*) handoff_native=${handoff_native//\\//} ;;
        /*) ;;
        *) return 1 ;;
      esac
      CDPATH= cd -- "$handoff_native" 2>/dev/null || return 1
      ;;
    *) return 1 ;;
  esac
}
handoff_resolve_root() {
  handoff_read_native || return 1
  handoff_root=$(pwd -P && printf '.') || return 1
  handoff_root=${handoff_root%$'\n.'}
  handoff_global=${AGNOSTIC_AI_HOME:-${HOME-}/.agnostic-ai}
  handoff_global=$(CDPATH= cd -- "$handoff_global" 2>/dev/null && pwd -P && printf '.') || handoff_global=
  handoff_global=${handoff_global%$'\n.'}
  handoff_git=$(git rev-parse --show-toplevel 2>/dev/null && printf '.') || handoff_git=
  handoff_git=${handoff_git%$'\n.'}
  if [ -n "$handoff_git" ]; then
    handoff_git=$(CDPATH= cd -- "$handoff_git" 2>/dev/null && pwd -P && printf '.') || return 1
    handoff_git=${handoff_git%$'\n.'}
  fi
  handoff_cursor=$handoff_root
  while :; do
    if [ "$handoff_cursor" != "$handoff_global" ] &&
       { [ -f "$handoff_cursor/agnostic-ai.yaml" ] ||
         [ -f "$handoff_cursor/agnostic.config.yaml" ]; }; then
      handoff_root=$handoff_cursor
      return 0
    fi
    [ "$handoff_cursor" = "$handoff_git" ] && break
    handoff_parent=${handoff_cursor%/*}
    [ -n "$handoff_parent" ] || handoff_parent=/
    [ "$handoff_parent" = "$handoff_cursor" ] && break
    handoff_cursor=$handoff_parent
  done
  [ -n "$handoff_git" ] && [ "$handoff_git" != "$handoff_global" ] || return 1
  handoff_root=$handoff_git
}
handoff_cleanup() {
  if [ -n "${handoff_temp-}" ]; then
    rm -f "$handoff_temp" >/dev/null 2>&1
  fi
}
handoff_reply() {
  if [ "$handoff_tool" != factory ]; then
    printf "%s
" "{}"
  fi
}
handoff_stop() {
  handoff_cleanup
  handoff_reply
  exit 0
}
handoff_branch_slug() {
  LC_ALL=C awk -v branch="$handoff_branch" -f - <<"HANDOFF_SLUG"
BEGIN {
  for (n = 128; n < 256; n++) byte[sprintf("%c", n)] = n
  for (i = 1; i <= length(branch); i++) {
    c = substr(branch, i, 1)
    if (c ~ /^[A-Za-z0-9._-]$/) printf "%s", c
    else {
      printf "-"
      n = byte[c]
      if (n >= 192 && n < 224) i++
      else if (n >= 224 && n < 240) i += 2
      else if (n >= 240 && n < 248) i += 3
    }
  }
}
HANDOFF_SLUG
}
handoff_write_snapshot() {
  handoff_path=$1
  handoff_owner=$3
  handoff_parent=$(dirname "$handoff_path") || return 1
  handoff_existing=$handoff_parent
  while [ ! -d "$handoff_existing" ]; do
    handoff_next=$(dirname "$handoff_existing" && printf ".") || return 1
    handoff_next=${handoff_next%?}
    handoff_next=${handoff_next%?}
    [ "$handoff_next" != "$handoff_existing" ] || return 1
    handoff_existing=$handoff_next
  done
  handoff_real=$(CDPATH= cd "$handoff_existing" && pwd -P && printf ".") || return 1
  handoff_real=${handoff_real%?}
  handoff_real=${handoff_real%?}
  handoff_path=$handoff_real${handoff_path#"$handoff_existing"}
  handoff_parent=$(dirname "$handoff_path") || return 1
  case "$handoff_path" in
    "${handoff_owner%/}/"*) handoff_relative=${handoff_path#"${handoff_owner%/}/"} ;;
    *) return 1 ;;
  esac
  (CDPATH= cd "$handoff_owner" && git -c core.fsmonitor=false check-ignore -q -- "$handoff_relative") || return 1
  [ ! -L "$handoff_path" ] || return 1
  if [ "$2" = task ] && [ -e "$handoff_path" ]; then
    [ -f "$handoff_path" ] || return 1
    [ "$(sed -n "1{p;q;}" "$handoff_path")" = "# Automatic handoff" ] || return 1
    handoff_header=$(sed -n "2{p;q;}" "$handoff_path") || return 1
    case "$handoff_header" in *" | branch: $handoff_branch | head: "*) ;; *) return 1 ;; esac
  fi
  mkdir -p "$handoff_parent" || return 1
  handoff_temp=$(mktemp "$handoff_path.XXXXXX") || return 1
  handoff_detached=" | detached: false"
  [ "$handoff_branch_status" -ne 1 ] || handoff_detached=" | detached: true"
  if ! (CDPATH= cd "$handoff_owner" && git -c core.fsmonitor=false check-ignore -q -- "${handoff_temp#"${handoff_owner%/}/"}") ||
     ! printf "# Automatic handoff
tool: %s | date: %s | branch: %s | head: %s
worktree: %s%s

## Git status

%s

## Last five commits

%s
" "$handoff_tool" "$handoff_date" "$handoff_branch" "$handoff_head" "$handoff_worktree" "$handoff_detached" "$handoff_status" "$handoff_commits" >"$handoff_temp" ||
     ! chmod 600 "$handoff_temp" ||
     ! mv -f "$handoff_temp" "$handoff_path"; then
    handoff_cleanup
    handoff_temp=
    return 1
  fi
  handoff_temp=
}
handoff_snapshot() {
  handoff_resolve_root || return 1
  cd "$handoff_root" || return 1
  handoff_inside=$(git rev-parse --is-inside-work-tree) || return 1
  [ "$handoff_inside" = true ] || return 1
  handoff_head=$(git rev-parse HEAD) || return 1
  handoff_branch=$(git symbolic-ref --quiet --short HEAD)
  handoff_branch_status=$?
  case "$handoff_branch_status" in
    0) ;;
    1) handoff_branch=detached ;;
    *) return 1 ;;
  esac
  handoff_date=$(date -u "+%Y-%m-%dT%H:%M:%SZ") || return 1
  handoff_status=$(git -c core.fsmonitor=false status --short) || return 1
  handoff_commits=$(git -c log.showSignature=false --no-pager log -5 --format=%s) || return 1
  case "$handoff_tool" in
    claude|codex|gemini|qoder|factory) ;;
    *) return 1 ;;
  esac
  umask 077
  trap handoff_cleanup 0
  trap handoff_stop HUP INT TERM
  handoff_checkout=$(git rev-parse --show-toplevel && printf ".") || return 1
  handoff_checkout=${handoff_checkout%?}
  handoff_checkout=${handoff_checkout%?}
  handoff_worktree=$handoff_checkout
  handoff_checkout=$(cd "$handoff_checkout" && pwd -P && printf ".") || return 1
  handoff_checkout=${handoff_checkout%?}
  handoff_checkout=${handoff_checkout%?}
  handoff_slug=$(handoff_branch_slug) || return 1
  [ "$handoff_branch_status" -ne 1 ] || handoff_slug=detached-$handoff_head
  handoff_main=$(git -c core.quotePath=false worktree list --porcelain | sed -n "1s/^worktree //p")
  handoff_shared_done=false
  if [ -n "$handoff_main" ] && [ "$(CDPATH= cd "$handoff_main" && git rev-parse --is-bare-repository)" = false ]; then
    if handoff_main=$(cd "$handoff_main" && pwd -P); then
      handoff_suffix=${handoff_root#"$handoff_checkout"}
      if handoff_write_snapshot "$handoff_main$handoff_suffix/.agnostic-ai/local/handoffs/$handoff_slug.auto.md" task "$handoff_main"; then
        handoff_shared_done=true
      fi
    fi
  fi
  handoff_dir=$handoff_root/.agnostic-ai/local
  if [ "$handoff_shared_done" != true ]; then
    handoff_write_snapshot "$handoff_dir/handoffs/$handoff_slug.auto.md" task "$handoff_checkout"
  fi
  handoff_write_snapshot "$handoff_dir/HANDOFF.auto.md" legacy "$handoff_checkout"
}
handoff_tool=${1:-${AGNOSTIC_AI_TARGET-}}
handoff_snapshot "$@" 2>/dev/null
handoff_reply
exit 0
