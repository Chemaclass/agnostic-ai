package codex

import (
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/protecthook"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// ProtectedPaths reports that Codex enforces protected paths with a
// generated PreToolUse hook: Codex has no per-tool permission key.
func (Adapter) ProtectedPaths() (enforcement, reason string) { return "hook", "" }

// protectHook is the PreToolUse hook that runs the generated script on
// every apply_patch call. Codex reports edits as apply_patch whichever
// alias the matcher names, and runs hooks from the session cwd
// (learn.chatgpt.com/docs/hooks), so both commands find the script from
// the Git root, plus the project's path below it, and fall back to the
// cwd outside a repository. Windows runs it through the sh on PATH, such
// as Git for Windows provides.
func protectHook() spec.Entry {
	return protectHookWithSession(nil)
}

func protectHookWithSession(sess *emit.Session) spec.Entry {
	script := protectScriptCommand(sess.ProjectHookPrefix())
	return spec.Entry{
		Kind: spec.KindHook,
		Name: "agnostic-ai-protect",
		Path: "settings (protected)",
		Meta: map[string]any{
			"event":   "PreToolUse",
			"matcher": "apply_patch",
			"command": script,
			// PowerShell keeps a single-quoted string literal and reads ''
			// as one quote.
			"commandWindows": "sh -c 'exec sh " + strings.ReplaceAll(script, "'", "''") + "'",
		},
	}
}

// protectScriptCommand is the quoted script path below the Git root;
// prefix is the project's escaped path below that root, or "".
func protectScriptCommand(prefix string) string {
	path := emit.HookScriptsDir(target) + "/" + protecthook.ScriptName
	if prefix != "" {
		path = prefix + "/" + path
	}
	return `"$(git rev-parse --show-toplevel 2>/dev/null || pwd)/` + path + `"`
}

// IsProtectHookCommand reports whether command runs the generated
// protect script, which import skips: its source is the settings spec.
// The form without a project prefix is what versions before the prefix
// wrote for a project below its Git root.
func IsProtectHookCommand(command string) bool {
	return command == protectHook().Meta["command"] || command == protectScriptCommand("")
}

func emitProtectScript(sess *emit.Session, groups []spec.ProtectGroup, dryRun bool) error {
	if len(groups) == 0 {
		return nil
	}
	path := filepath.Join(emit.HookScriptsDir(target), protecthook.ScriptName)
	return sess.WriteExecutableFile(path, renderProtectScript(groups), dryRun)
}

// renderProtectScript writes a hook that reads the apply_patch JSON on
// stdin, collects every Add, Update, Delete, and Move to path, and exits
// 2 with the reasons on stderr when one is protected. Codex shows that
// stderr as the reason for the block. PreToolUse parses an ask decision
// but does not support it yet, so ask also blocks and tells the agent to
// ask the user.
func renderProtectScript(groups []spec.ProtectGroup) string {
	return protecthook.Render(protecthook.Reader{Edits: "Codex apply_patch edits", Tool: "Codex", Dir: emit.HookScriptsDir(target), Awk: patchReaderAwk}, groups)
}

// Codex trims patch headers with Rust's str::trim or str::trim_end.
// In the C locale, awk matches Unicode White_Space as UTF-8 byte sequences.
const patchReaderAwk = `function header(l, marker,    at, before, p, odd) {
  at = index(l, marker)
  if (at == 0) return
  before = substr(l, 1, at - 1)
  if (match(before, headerEnd)) {
    odd = substr(before, RSTART) ~ controlByte
    before = substr(before, 1, RSTART - 1)
  }
  if (before != "" && substr(before, length(before), 1) != "\"") return
  p = pathText(stringAt(l, at + length(marker)))
  if (match(p, headerEnd)) {
    if (substr(p, RSTART) ~ controlByte) odd = 1
    p = substr(p, 1, RSTART - 1)
  }
  if (odd || p ~ controlStart) {
    block("the header for " p " has control characters the hook cannot check. Write the header without them.")
    return
  }
  if (p != "") paths[++npaths] = p
}
function stringAt(s, from,    p, end) {
  p = substr(s, from)
  end = index(p, "\"")
  if (end > 0) p = substr(p, 1, end - 1)
  return restore(p, "\002", "\"")
}
function start(    space) {
  space = "[ \t\n\v\f\r]|\302[\205\240]|\341\232\200|\342\200[\200-\212\250\251\257]|\342\201\237|\343\200\200"
  controlByte = "[\001-\010\016-\037\177]"
  controlStart = "^" controlByte
  headerStart = "^(" space ")+"
  headerEnd = "(" space "|" controlByte ")+$"
  first = 1
  fresh = 1
}
function text(s,    i) {
  while ((i = index(s, "\n")) > 0) {
    piece(substr(s, 1, i - 1))
    newline()
    s = substr(s, i + 1)
  }
  piece(s)
}
function piece(s,    t, c) {
  if (skip) return
  if (fresh) {
    t = s
    sub(headerStart, "", t)
    if (t != "") {
      fresh = 0
      c = substr(t, 1, 1)
      if (!first && c != "*" && c != "\"" && t !~ controlStart) {
        skip = 1
        cur = ""
        return
      }
    }
  }
  cur = cur s
}
function newline() {
  if (!skip) line(cur)
  cur = ""
  skip = 0
  fresh = 1
  first = 0
}
function finish() {
  newline()
}
function line(l) {
  if (!havecwd && match(l, /"cwd"[ \t]*:[ \t]*"/)) {
    havecwd = 1
    addAlias(pathText(stringAt(l, RSTART + RLENGTH)))
  }
  header(l, "*** Add File: ")
  header(l, "*** Update File: ")
  header(l, "*** Delete File: ")
  header(l, "*** Move to: ")
}
`
