// Package protecthook renders the sh and awk script that blocks an
// agent's edit to a protected path. A target whose hook reads the tool
// call as JSON on stdin and blocks on exit 2 supplies only the awk that
// finds the edited paths in its payload; the decoding, path resolution,
// matching, and failure handling are shared.
package protecthook

import (
	"fmt"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/shellquote"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// ScriptName is the generated script's file name in a target's hooks
// directory.
const ScriptName = "agnostic-ai-protect.sh"

// Reader is a target's half of the awk program. Awk defines start(),
// called once the rules are set; text(s), called with each decoded
// piece of the payload in order; and finish(), called at the end of
// input. It records each edited path with paths[++npaths] and can call
// block(message) and addAlias(absolute cwd).
//
// Decoded text keeps JSON's structural quotes as `"`. A quote inside a
// string arrives as "\002", a backslash as "\001", a NUL or bad escape
// as "\003", and any other escaped non-ASCII character as "\200".
type Reader struct {
	// Edits names what the script blocks, as in "Codex apply_patch edits".
	Edits string
	// Tool names the tool that lets an edit through when its hook fails.
	Tool string
	// Dir is the project-relative folder sync writes the script to, as
	// in ".codex/hooks". The script takes the folder that holds it as
	// the project root.
	Dir string
	Awk string
}

// Render writes the hook for groups. It needs only sh and awk, plus
// readlink to follow a link to a file or a dangling link: a session may
// have neither jq nor the agnostic-ai binary on PATH. A
// hook that fails or times out lets the edit through, so every failure
// exits 2 and the decoding stays linear. The awk program sits in single
// quotes, so patterns and reasons are escaped for an awk string and
// then for sh.
func Render(r Reader, groups []spec.ProtectGroup) string {
	var rules strings.Builder
	n := 0
	for g, group := range groups {
		instruction := "Ask the user before editing it. This hook blocks the edit either way, so the user makes the change or removes the path from the protected list."
		if group.Decision == spec.ProtectDeny {
			instruction = "Do not edit it."
		}
		message := strings.TrimSpace(group.Reason + " " + instruction)
		fmt.Fprintf(&rules, "  why[%d] = %s\n", g+1, awkString(message))
		for _, path := range group.Paths {
			n++
			fmt.Fprintf(&rules, "  pat[%d] = %s; txt[%d] = %s; grp[%d] = %d\n",
				n, awkString(strings.ToLower(spec.ProtectPatternRegexp(path))), n, awkString(path), n, g+1)
		}
	}
	fmt.Fprintf(&rules, "  npat = %d\n", n)

	program := sharedAwk + r.Awk + strings.Replace(mainAwk, "  @RULES@\n", rules.String(), 1)
	var out strings.Builder
	out.WriteString("#!/bin/sh\n")
	out.WriteString(emit.HeaderBlock(emit.FormatShell))
	fmt.Fprintf(&out, "# Blocks %s to the protected paths in settings specs.\n", r.Edits)
	out.WriteString("# Needs a POSIX shell and awk, plus readlink for a link to a file. Exit 2 blocks the edit; stderr says why.\n")
	fmt.Fprintf(&out, "# %s lets an edit through when a hook fails, so every failure exits 2.\n", r.Tool)
	out.WriteString(preamble)
	out.WriteString(strings.ReplaceAll(rootLookup, "@DIR@", shellQuote("/"+strings.Trim(r.Dir, "/"))))
	out.WriteString(resolver)
	out.WriteString("awk '")
	out.WriteString(shellquote.EscapePOSIXSingleQuoted(program))
	out.WriteString("' 1>&2\n")
	out.WriteString(status)
	return out.String()
}

// shellQuote quotes s for sh, which also keeps it literal in a case
// pattern and in a ${var%pattern} suffix.
func shellQuote(s string) string {
	return shellquote.POSIX(s)
}

func awkString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// preamble unsets CDPATH, since a relative $0 such as
// .gemini/hooks/x.sh would otherwise let cd pick a same-named directory
// elsewhere, and then no path would fall under the root.
const preamble = `LC_ALL=C
export LC_ALL
unset CDPATH
case ${OSTYPE-} in
  msys*|cygwin*) AGNOSTIC_AI_WINDOWS_PATHS=1 ;;
  *) AGNOSTIC_AI_WINDOWS_PATHS=0 ;;
esac
export AGNOSTIC_AI_WINDOWS_PATHS
fail() {
  printf 'agnostic-ai: %s, so the protect hook blocked this edit.\n' "$1" >&2
  exit 2
}
command -v awk >/dev/null 2>&1 || fail "awk is not on PATH"
`

// rootLookup finds the project root the protected paths are relative
// to without assuming how deep the script sits, since each tool keeps
// its hooks at its own depth. While the script sits in Reader.Dir,
// where sync writes it, the root is the folder that holds that path.
// A copy elsewhere walks up to the nearest agnostic-ai.yaml or
// agnostic.config.yaml, which sync reads from the root, and then takes
// the Git worktree root; Git comes last because a project can sit below
// it. When none applies the edit is blocked: a wrong root would match
// no path and let every edit through.
const rootLookup = `case $0 in
*/*) hooks_dir=${0%/*} ;;
*) hooks_dir=. ;;
esac
hooks_dir=$(cd -- "$hooks_dir" && pwd -L) || fail "the hooks folder is not readable"
case $hooks_dir in
*@DIR@)
  root=${hooks_dir%@DIR@}
  [ -n "$root" ] || root=/
  ;;
*)
  root=$hooks_dir
  while [ ! -f "$root/agnostic-ai.yaml" ] && [ ! -f "$root/agnostic.config.yaml" ]; do
    if [ "$root" = / ]; then
      root=$(cd -- "$hooks_dir" && git rev-parse --show-toplevel 2>/dev/null) || root=
      break
    fi
    root=${root%/*}
    [ -n "$root" ] || root=/
  done
  ;;
esac
[ -n "$root" ] || fail "no agnostic-ai.yaml or Git worktree was found above the hook, so the project root is unknown"
AGNOSTIC_AI_ROOT=$(cd -- "$root" && pwd -P) || fail "the project root is not readable"
AGNOSTIC_AI_LOGICAL_ROOT=$(cd -- "$root" && pwd -L) || fail "the project root is not readable"
AGNOSTIC_AI_CWD=$(pwd -P) || fail "the working directory is not readable"
AGNOSTIC_AI_LOGICAL_CWD=$(pwd -L) || fail "the working directory is not readable"
export AGNOSTIC_AI_ROOT AGNOSTIC_AI_LOGICAL_ROOT AGNOSTIC_AI_CWD AGNOSTIC_AI_LOGICAL_CWD
`

// resolver is the sh program awk runs, with a batch of edited
// absolute paths as arguments, since awk cannot follow links. For each
// path it prints the physical form of its longest existing prefix,
// keeps the rest as written, and ends it with "\003". Missing folders
// undone by .. drop out, since a tool that creates them lands back
// where it started, and the walk goes on from there. It moves its own
// working directory with cd -P to read a physical folder without a
// subshell per path. A dangling link is followed to its target, read
// relative to the link's physical folder, and a chain longer than 40
// links reads as /, which no project contains. The program sits in
// single quotes, so it holds none.
const resolver = `AGNOSTIC_AI_RESOLVE='for p do
  rest= hops=0
  while :; do
    if [ -d "$p" ]; then
      cd -P -- "$p" 2>/dev/null || exit 1
      p=${PWD%/}
      case $rest in
      */..|*/../*)
        r=$rest rest=
        while [ -n "$r" ]; do
          r=${r#/} x=${r%%/*}
          r=${r#"$x"}
          case $x in
          ""|.) ;;
          ..)
            if [ -z "$rest" ]; then
              r=/..$r
              break
            fi
            rest=${rest%/*}
            ;;
          *)
            if [ -z "$rest" ] && { [ -e "$p/$x" ] || [ -L "$p/$x" ]; }; then
              r=/$x$r
              break
            fi
            rest=$rest/$x
            ;;
          esac
        done
        p=$p$rest$r rest=
        [ -n "$p" ] || p=/
        ;;
      *)
        [ -n "$p" ] || p=/
        break
        ;;
      esac
    elif [ -L "$p" ]; then
      hops=$((hops + 1))
      if [ "$hops" -gt 40 ]; then
        p=/ rest=
        break
      fi
      t=$(readlink "$p") || exit 1
      case $t in
      /*) ;;
      *)
        cd -P -- "${p%/*}/" 2>/dev/null || exit 1
        t=$PWD/$t
        ;;
      esac
      p=$t$rest rest=
    elif [ -e "$p" ]; then
      cd -P -- "${p%/*}/" 2>/dev/null || exit 1
      p=${PWD%/}/${p##*/}
      break
    else
      case $p in
      /*/*) ;;
      *) break ;;
      esac
      rest=/${p##*/}$rest
      p=${p%/*}
    fi
  done
  printf "%s%s\003" "$p" "$rest"
done'
export AGNOSTIC_AI_RESOLVE
`

// status maps awk's exit: 0 allows, 2 blocks with the reasons awk
// printed, and anything else is a failure that blocks.
const status = `status=$?
case $status in
0) exit 0 ;;
2) exit 2 ;;
esac
fail "awk stopped with status $status"
`

// sharedAwk resolves and matches paths. Paths compare without regard
// to case, since the checkout may sit on a case-insensitive file
// system. Only Windows treats a backslash as a separator. An absolute
// path under the payload's cwd, or under $PWD, is resolved from the
// physical cwd, so a symlinked checkout still matches.
const sharedAwk = `function clean(p,    n, parts, i, k, out, stack) {
  n = split(p, parts, "/")
  k = 0
  for (i = 1; i <= n; i++) {
    if (parts[i] == "" || parts[i] == ".") continue
    if (parts[i] == "..") { if (k > 0) k--; continue }
    stack[++k] = parts[i]
  }
  out = ""
  for (i = 1; i <= k; i++) out = out "/" stack[i]
  return out
}
function drive(p) {
  if (windowsPaths && p ~ /^[A-Za-z]:\//) return "/" tolower(substr(p, 1, 1)) substr(p, 3)
  return p
}
function under(abs,    lower) {
  lower = tolower(abs)
  if (index(lower, tolower(root) "/") == 1) return substr(abs, length(root) + 2)
  if (index(lower, tolower(lroot) "/") == 1) return substr(abs, length(lroot) + 2)
  return ""
}
function absolute(p,    abs, i) {
  p = drive(p)
  if (substr(p, 1, 1) == "/") abs = clean(p); else abs = clean(cwd "/" p)
  if (under(abs) != "") return abs
  for (i = 1; i <= nalias; i++) {
    if (index(tolower(abs), tolower(alias[i]) "/") == 1) return clean(cwd "/" substr(abs, length(alias[i]) + 2))
  }
  return abs
}
function written(p) {
  p = drive(p)
  if (substr(p, 1, 1) == "/") return p
  return cwd "/" p
}
function resolve(    i, n, args) {
  for (i = 1; i <= npaths; i++) {
    if (index(raw[i], "\003")) {
      block("an edited path holds a control character the protect hook cannot check, so it blocked this edit")
      return
    }
    lookups[++nlookups] = raw[i]
    lookup[i] = lookupEnd[i] = nlookups
    if (edited[i] != raw[i]) {
      lookups[++nlookups] = edited[i]
      lookupEnd[i] = nlookups
    }
  }
  RS = "\003"
  args = ""
  for (n = 1; n <= nlookups; n++) {
    args = args " " quote(lookups[n])
    if (length(args) > 32000 || n == nlookups) {
      if (!batch(args, n)) return
      args = ""
    }
  }
  resolved = 1
}
function quote(s,    out, i) {
  out = ""
  while ((i = index(s, "'")) > 0) {
    out = out substr(s, 1, i - 1) "'\\''"
    s = substr(s, i + 1)
  }
  return "'" out s "'"
}
function batch(args, last,    cmd, line) {
  cmd = "sh -c \"$AGNOSTIC_AI_RESOLVE\" sh" args
  while ((cmd | getline line) > 0) physical[++nphysical] = clean(drive(line))
  close(cmd)
  if (nphysical == last) return 1
  block("the links in the edited paths could not be resolved, so the protect hook blocked this edit")
  return 0
}
function rule(rel,    cand, i) {
  cand = tolower(rel)
  while (1) {
    for (i = 1; i <= npat; i++) if (cand ~ pat[i]) return i
    if (index(cand, "/") == 0) return 0
    sub(/\/[^\/]*$/, "", cand)
  }
}
function check(abs, k,    rel, to, i, j) {
  rel = under(abs)
  if (rel != "" && (i = rule(rel))) {
    report(rel " is protected (" txt[i] "). " why[grp[i]])
    return
  }
  if (!resolved) return
  for (j = lookup[k]; j <= lookupEnd[k]; j++) {
    to = under(physical[j])
    if (to != "" && to != rel && (i = rule(to))) {
      report((rel != "" ? rel : abs) " resolves to " to ", which is protected (" txt[i] "). " why[grp[i]])
      return
    }
  }
}
function report(message) {
  if (message in seen) return
  seen[message] = 1
  block(message)
}
function block(message) {
  blocked[++nblocked] = "agnostic-ai: " message
}
function addAlias(p) {
  p = drive(p)
  if (substr(p, 1, 1) != "/") return
  p = clean(p)
  if (p != "" && p != cwd) alias[++nalias] = p
}
function restore(p, code, text,    parts, n, i, out) {
  if (index(p, code) == 0) return p
  n = split(p, parts, code)
  out = parts[1]
  for (i = 2; i <= n; i++) out = out text parts[i]
  return out
}
function pathText(p) {
  return restore(p, "\001", windowsPaths ? "/" : "\\")
}
function unicode(h,    v, i, d) {
  v = 0
  for (i = 1; i <= 4; i++) {
    d = index("0123456789abcdef", tolower(substr(h, i, 1)))
    if (d == 0) return "\003"
    v = v * 16 + d - 1
  }
  if (v == 0) return "\003"
  if (v == 34) return "\002"
  if (v == 92) return "\001"
  if (v < 128) return sprintf("%c", v)
  if (v < 2048) return sprintf("%c%c", 192 + int(v / 64), 128 + v % 64)
  if (v >= 55296 && v <= 57343) return "\200"
  return sprintf("%c%c%c", 224 + int(v / 4096), 128 + int(v / 64) % 64, 128 + v % 64)
}
`

// mainAwk reads the payload with RS set to a backslash, so each record
// after the first starts with one JSON escape letter and decoding stays
// linear in awks where gsub or UTF-8 indexing is not. LC_ALL=C makes
// every awk read bytes.
const mainAwk = `BEGIN {
  windowsPaths = ENVIRON["AGNOSTIC_AI_WINDOWS_PATHS"] == "1"
  RS = "\\"
  esc["\""] = "\002"; esc["/"] = "/"; esc["t"] = "\t"; esc["r"] = "\r"; esc["f"] = "\f"; esc["b"] = "\b"; esc["n"] = "\n"
  root = drive(ENVIRON["AGNOSTIC_AI_ROOT"])
  lroot = drive(ENVIRON["AGNOSTIC_AI_LOGICAL_ROOT"])
  cwd = drive(ENVIRON["AGNOSTIC_AI_CWD"])
  addAlias(ENVIRON["AGNOSTIC_AI_LOGICAL_CWD"])
  @RULES@
  start()
}
NR == 1 { text($0); next }
plain { plain = 0; text($0); next }
$0 == "" { text("\001"); plain = 1; next }
{
  c = substr($0, 1, 1)
  r = substr($0, 2)
  if (c == "u") text(unicode(substr(r, 1, 4)) substr(r, 5))
  else if (c in esc) text(esc[c] r)
  else text(c r)
}
END {
  finish()
  for (i = 1; i <= npaths; i++) {
    edited[i] = absolute(paths[i])
    raw[i] = written(paths[i])
  }
  resolve()
  for (i = 1; i <= npaths; i++) check(edited[i], i)
  for (i = 1; i <= nblocked; i++) print blocked[i]
  if (nblocked > 0) exit 2
}
`
