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
handoff_entry_key() {
  case "$handoff_header" in *" | branch: "*" | head: "*) ;; *) return 1 ;; esac
  handoff_record_branch=${handoff_header#*" | branch: "}
  handoff_record_branch=${handoff_record_branch%%" | head: "*}
  handoff_record_head=${handoff_header#*" | head: "}
  handoff_record_head=${handoff_record_head%%" | "*}
  handoff_key=branch:$handoff_record_branch
  handoff_extra=$(sed -n "3{p;q;}" "$handoff_file") || return 1
  case "$handoff_extra" in
    *" | detached: true") handoff_key=detached:$handoff_record_head; return 0 ;;
    *" | detached: false") return 0 ;;
  esac
  if [ "$handoff_record_branch" = detached ] &&
     [ "${handoff_file##*/}" = "detached-$handoff_record_head.auto.md" ]; then
    handoff_key=detached:$handoff_record_head
  fi
}
handoff_task_notice() {
  handoff_checkout=$(CDPATH= cd "$handoff_root" && git rev-parse --show-toplevel) || return 1
  handoff_checkout=$(cd "$handoff_checkout" && pwd -P) || return 1
  handoff_branch=$(CDPATH= cd "$handoff_root" && git branch --show-current) || return 1
  handoff_current_key=branch:$handoff_branch
  handoff_current_label=$handoff_branch
  if [ -z "$handoff_branch" ]; then
    handoff_current_head=$(CDPATH= cd "$handoff_root" && git rev-parse HEAD) || return 1
    handoff_current_key=detached:$handoff_current_head
    handoff_current_label=detached-$handoff_current_head
  fi
  handoff_main=$(CDPATH= cd "$handoff_root" && git -c core.quotePath=false worktree list --porcelain | sed -n "1s/^worktree //p")
  handoff_shared=
  if [ -n "$handoff_main" ] && [ "$(CDPATH= cd "$handoff_main" && git rev-parse --is-bare-repository)" = false ]; then
    handoff_main=$(cd "$handoff_main" && pwd -P) || return 1
    handoff_suffix=${handoff_root#"$handoff_checkout"}
    handoff_candidate=$handoff_main$handoff_suffix/.agnostic-ai/local/handoffs
    if [ -d "$handoff_candidate" ]; then
      if handoff_candidate=$(cd "$handoff_candidate" && pwd -P) &&
         case "$handoff_candidate" in
           "${handoff_main%/}/"*) handoff_shared_relative=${handoff_candidate#"${handoff_main%/}/"} ;;
           *) false ;;
         esac &&
         (CDPATH= cd "$handoff_main" && git -c core.fsmonitor=false check-ignore -q -- "$handoff_shared_relative/handoff.md"); then
        handoff_shared=$handoff_candidate
      fi
    fi
  fi
  handoff_local=$handoff_dir/handoffs
  if [ "$handoff_checkout" = "$handoff_main" ] && [ -n "$handoff_shared" ]; then
    handoff_count=0
    handoff_seen=" "
    for handoff_file in "$handoff_shared"/*.md; do
      [ -f "$handoff_file" ] && [ ! -L "$handoff_file" ] || continue
      (CDPATH= cd "$handoff_main" && git -c core.fsmonitor=false check-ignore -q -- "$handoff_shared_relative/${handoff_file##*/}") || continue
      handoff_header=$(sed -n "2{p;q;}" "$handoff_file") || continue
      handoff_entry_key || continue
      case "$handoff_seen" in *" $handoff_key "*) continue ;; esac
      handoff_seen="$handoff_seen$handoff_key "
      handoff_count=$((handoff_count + 1))
    done
    if [ "$handoff_count" -gt 0 ]; then
      handoff_plural=s
      if [ "$handoff_count" -eq 1 ]; then handoff_plural=; fi
      handoff_message="$handoff_count task handoff$handoff_plural available. Ask to resume a task handoff."
      return 0
    fi
  fi
  for handoff_kind in manual auto; do
    for handoff_store in "$handoff_shared" "$handoff_local"; do
      [ -n "$handoff_store" ] || continue
      handoff_ignore_root=$handoff_store
      handoff_ignore_prefix=
      if [ "$handoff_store" = "$handoff_shared" ]; then
        handoff_ignore_root=$handoff_main
        handoff_ignore_prefix=$handoff_shared_relative/
      fi
      for handoff_file in "$handoff_store"/*.md; do
        [ -f "$handoff_file" ] && [ ! -L "$handoff_file" ] || continue
        handoff_slug=${handoff_file##*/}
        handoff_slug=${handoff_slug%.md}
        case "$handoff_slug" in *[!A-Za-z0-9._-]*) continue ;; esac
        (CDPATH= cd "$handoff_ignore_root" && git -c core.fsmonitor=false check-ignore -q -- "$handoff_ignore_prefix${handoff_file##*/}") || continue
        handoff_title=$(sed -n "1{p;q;}" "$handoff_file") || continue
        case "$handoff_kind:$handoff_title" in manual:"# Handoff"|auto:"# Automatic handoff") ;; *) continue ;; esac
        handoff_header=$(sed -n "2{p;q;}" "$handoff_file") || continue
        handoff_entry_key || continue
        [ "$handoff_key" = "$handoff_current_key" ] || continue
        handoff_display=$handoff_current_label
        case "$handoff_display" in *[!A-Za-z0-9._/-]*) handoff_display=$handoff_slug ;; esac
        if [ "$handoff_kind" = auto ]; then
          handoff_message="Git snapshot available: .agnostic-ai/local/handoffs/$handoff_slug.md (branch $handoff_display). Ask to resume the handoff."
        else
          handoff_message="Task handoff available: .agnostic-ai/local/handoffs/$handoff_slug.md (branch $handoff_display). Ask to resume the handoff."
        fi
        return 0
      done
    done
  done
  return 1
}
handoff_notice() {
  handoff_resolve_root || return 1
  handoff_dir=$handoff_root/.agnostic-ai/local
  if handoff_task_notice; then
    if [ "$handoff_tool" = factory ]; then
      printf "%s
" "$handoff_message"
    else
      cat <<EOF
{"systemMessage":"$handoff_message"}
EOF
    fi
  elif [ -f "$handoff_dir/HANDOFF.md" ] && [ -f "$handoff_dir/HANDOFF.auto.md" ]; then
    if [ "$handoff_tool" = factory ]; then
      printf "%s
" "Handoff available: .agnostic-ai/local/HANDOFF.md and HANDOFF.auto.md. Ask to resume the handoff."
    else
      cat <<EOF
{"systemMessage":"Handoff available: .agnostic-ai/local/HANDOFF.md and HANDOFF.auto.md. Ask to resume the handoff."}
EOF
    fi
  elif [ -f "$handoff_dir/HANDOFF.md" ]; then
    if [ "$handoff_tool" = factory ]; then
      printf "%s
" "Handoff available: .agnostic-ai/local/HANDOFF.md. Ask to resume the handoff."
    else
      cat <<EOF
{"systemMessage":"Handoff available: .agnostic-ai/local/HANDOFF.md. Ask to resume the handoff."}
EOF
    fi
  elif [ -f "$handoff_dir/HANDOFF.auto.md" ]; then
    if [ "$handoff_tool" = factory ]; then
      printf "%s
" "Git snapshot available: .agnostic-ai/local/HANDOFF.auto.md. Ask to resume the handoff."
    else
      cat <<EOF
{"systemMessage":"Git snapshot available: .agnostic-ai/local/HANDOFF.auto.md. Ask to resume the handoff."}
EOF
    fi
  else
    return 1
  fi
}
handoff_tool=${1:-${AGNOSTIC_AI_TARGET-}}
if ! handoff_notice 2>/dev/null; then
  if [ "$handoff_tool" != factory ]; then
    printf "%s
" "{}"
  fi
fi
exit 0
