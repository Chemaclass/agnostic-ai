package cline

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// VS Code discovers extensionless executable hooks on Unix and .ps1 hooks on Windows.
const defaultHooksDir = ".clinerules/hooks"

// hookShebang is the event script's first line. The extension execs the
// file, and the SDK reads the shebang to pick bash (hook-file-hooks.ts:
// 290-354), so both run the commands under bash, as the SDK ran the
// `.sh` scripts sync wrote before. The provenance comment sits on the
// line below it, where header.Leads looks.
const hookShebang = "#!/usr/bin/env bash\n"

// legacyHooksDir and legacyHookExt are where releases before #1723 wrote
// each event script. The SDK runtime would run a leftover beside the new
// script, so a managed one is swept even when no ledger lists it, as in
// a fresh clone.
const (
	legacyHooksDir = ".cline/hooks"
	legacyHookExt  = ".sh"
)

// clineHookEvents lists the ten file names Cline discovers, in the order
// `HookConfigFileName` declares them (hook-file-config.ts:17-28).
// Discovery is by file name alone: `toHookConfigFileName` strips the
// extension, lowercases the stem, and looks it up, so the event is the
// file name and there is nowhere else to put one.
var clineHookEvents = []string{
	"TaskStart",
	"TaskResume",
	"TaskCancel",
	"TaskComplete",
	"TaskError",
	"PreToolUse",
	"PostToolUse",
	"UserPromptSubmit",
	"PreCompact",
	"SessionShutdown",
}

func (Adapter) HookEvents() []string { return slices.Clone(clineHookEvents) }

// clineHookEventByKey folds an event name the way Cline's own lookup
// does: `HOOK_CONFIG_FILE_LOOKUP` is keyed by the lowercased enum value
// (hook-file-config.ts:45-47). A spec that writes `pretooluse` or
// `PRETOOLUSE` lands on the same file as `PreToolUse`.
var clineHookEventByKey = func() map[string]string {
	m := make(map[string]string, len(clineHookEvents))
	for _, event := range clineHookEvents {
		m[strings.ToLower(event)] = event
	}
	return m
}()

// clineInertHookEvents names the file names Cline lists but never runs.
// `HOOK_CONFIG_FILE_EVENT_MAP` maps `PreCompact` to `undefined`
// (hook-file-config.ts:41) and `createHookCommandMap` skips every entry
// with no runtime event (hook-file-hooks.ts:404-406). The file name is
// still the vendor's own, so the script is written and the gap is
// reported rather than dropped: it starts firing the day Cline wires
// the event up.
var clineInertHookEvents = map[string]bool{"PreCompact": true}

// clineCLIOnlyHookEvents are names the SDK runtime runs (the Cline CLI
// sets CLINE_HOOK_AGENT_RESUME on resume; afterRun fires agent_error
// and session_shutdown) but the VS Code extension's hooks-adapter.ts
// lists as "Deferred hooks (NOT wired here)" (v4.1.26).
var clineCLIOnlyHookEvents = map[string]bool{"TaskResume": true, "TaskError": true, "SessionShutdown": true}

// emitHooks writes one executable script per hook event under the hooks
// directory. Every spec whose `event:` folds onto one of Cline's ten
// file names contributes its commands to that event's script, in spec
// order; specs naming anything else earn a coverage note instead of a
// file no loader looks for.
//
// Hook bodies stashed under `.agnostic-ai/scripts/` materialize into
// `.cline/hooks/` as well, so a hook imported from claude or codex still
// has its script on disk when it syncs out to cline.
func emitHooks(sess *emit.Session, hooks []spec.Entry, cfg *config.Config, dryRun bool) error {
	for _, event := range clineHookEvents {
		if err := sess.RemoveGenerated(filepath.Join(legacyHooksDir, event+legacyHookExt), dryRun); err != nil {
			return err
		}
	}
	dir := emit.OutputHooksDir(cfg, target, defaultHooksDir)
	// Only the default folder is one the VS Code extension reads too.
	files := renderHookFilesWithSession(sess, hooks, "", filepath.ToSlash(filepath.Clean(dir)) == defaultHooksDir, sess.Notes())
	if runtime.GOOS == "windows" {
		files = append(files, renderWindowsHookFiles(hooks, sess.Notes())...)
	}
	for _, file := range files {
		if strings.HasSuffix(file.Path, ".ps1") {
			if err := sess.WriteFile(filepath.Join(dir, file.Path), string(file.Body), dryRun); err != nil {
				return err
			}
			continue
		}
		if err := sess.WriteExecutableFile(filepath.Join(dir, file.Path), string(file.Body), dryRun); err != nil {
			return err
		}
	}
	// Cline's discovery ignores any stem that is not an event name, so a
	// copied helper script is never mistaken for an event.
	return sess.MaterializeHookScripts(hooks, target, dryRun)
}

func UserHookFiles(hooks []spec.Entry, scriptsDir string) []emit.HookScript {
	return renderHookFiles(UserSDKHooks(hooks), scriptsDir, false)
}

func UserSDKHooks(hooks []spec.Entry, collectors ...*emit.Notes) []spec.Entry {
	notes := emit.FirstNotes(collectors)
	filtered := make([]spec.Entry, 0, len(hooks))
	omitted := 0
	for _, hook := range hooks {
		if emit.ResolveMeta(hook.Meta, target)["runtime"] == "vscode" {
			omitted++
			continue
		}
		filtered = append(filtered, hook)
	}
	notes.SurfaceGap(target, spec.KindHook, omitted, "global SDK hooks", "VS Code-only hooks require project sync; the SDK does not consume TaskStart context by default")
	return filtered
}

func renderHookFiles(hooks []spec.Entry, userScriptsDir string, noteVSCodeGap bool, collectors ...*emit.Notes) []emit.HookScript {
	return renderHookFilesWithSession(nil, hooks, userScriptsDir, noteVSCodeGap, collectors...)
}

func renderHookFilesWithSession(sess *emit.Session, hooks []spec.Entry, userScriptsDir string, noteVSCodeGap bool, collectors ...*emit.Notes) []emit.HookScript {
	notes := emit.FirstNotes(collectors)
	commands := map[string][]hookCommand{}
	var order []string
	var unmapped, matchers, timeouts, inert, cliOnly int

	for _, h := range hooks {
		event, _ := h.Meta["event"].(string)
		canonical, known := clineHookEventByKey[strings.ToLower(strings.TrimSpace(event))]
		if !known {
			if event != "" {
				unmapped++
			}
			continue
		}
		cmds := emit.HookCommands(h.Meta["command"])
		if len(cmds) == 0 {
			continue
		}
		tools := h.FilteredTools(target)
		if matcher, _ := h.Meta["matcher"].(string); matcher != "" && tools == nil {
			matchers++
		}
		if emit.HookIntMeta(h.Meta, "timeout") > 0 {
			timeouts++
		}
		if clineInertHookEvents[canonical] {
			inert++
		}
		if clineCLIOnlyHookEvents[canonical] && noteVSCodeGap {
			cliOnly++
		}
		if _, seen := commands[canonical]; !seen {
			order = append(order, canonical)
		}
		for _, cmd := range cmds {
			command := emit.WrapPortableHook(h, target, sess.ShellHookCommand(cmd, target, h.Meta))
			if userScriptsDir != "" {
				rewrite := func(value string) string { return emit.RewriteUserHookPath(value, target, userScriptsDir, h.Meta) }
				command = emit.PortableHookCommand(h, target, emit.ExecFormCommand(rewrite(cmd), emit.HookArgs(target, h.Meta)), func(value string) string {
					return emit.RewriteUserHookPath(value, target, userScriptsDir)
				})
			}
			commands[canonical] = append(commands[canonical], hookCommand{command: command, tools: tools})
		}
	}

	notes.CoverageGap(target, spec.KindHook, unmapped,
		"Cline reads a hook by file name, and only "+strings.Join(clineHookEvents, ", ")+" are names it looks for")
	notes.FieldNoOp(target, spec.KindHook, "matcher", matchers,
		"a Cline hook file is per event with no matcher, so the script runs on every occurrence and has to filter itself")
	notes.FieldNoOp(target, spec.KindHook, "timeout", timeouts,
		"Cline times hook subprocesses out on its own runtime setting, with nothing per hook file to set")
	notes.SurfaceGap(target, spec.KindHook, inert, "the Cline hook runtime",
		"PreCompact is a file name Cline lists but maps to no runtime event today, so the script is discovered and never run")
	notes.SurfaceGap(target, spec.KindHook, cliOnly, "the Cline VS Code extension",
		"TaskResume, TaskError and SessionShutdown run in the Cline CLI only; the VS Code extension does not run them")

	var files []emit.HookScript
	for _, event := range order {
		body := hookShebang + emit.WithHeader(hookScript(commands[event]), emit.FormatShell)
		files = append(files, emit.HookScript{Path: event, Body: []byte(body), Mode: 0o755})
	}
	return files
}

// hookScript renders the body of one event script. Cline never reads
// the exit code (hook-file-hooks.ts:415-454, and the VS Code extension
// fails open on any non-zero exit, HookProcess.ts:255-258): a hook blocks
// only by printing `{"cancel": true}` on stdout. So each command runs in
// a subshell, and an exit 2, the Claude Code convention for "block",
// becomes a last `HOOK_CONTROL\t{"cancel": true, ...}` line and exit 0,
// which both runtimes read as a block. Its stderr becomes the
// errorMessage. Any other failure exits with its own code, as `set -e`
// did, so the commands after it do not run.
//
// Commands for the same event share one file because the file name is
// the event: Cline has no second slot to put them in. They also share
// one stdout, and `parseStdout` (subprocess-runner.ts:68-97) treats a
// non-empty stdout as control JSON, preferring the last
// `HOOK_CONTROL\t<json>` line when one is present. A hook that wants to
// print anything else should write to stderr.
//
// The script owns the process every command runs in, so one export
// line hands the target to all of them and to any script they call.
//
// A tool filter reads the payload, so a script with one reads it once
// and hands each command its own copy on stdin; a filter that skips its
// command must not leave the next one an empty stdin. A script with no
// filter stays as it was.
func hookScript(commands []hookCommand) string {
	var b strings.Builder
	b.WriteString("set -e\n")
	b.WriteString("export " + emit.HookTargetEnv + "=" + target + "\n")
	b.WriteString(clineBlockPrelude)
	feed := slices.ContainsFunc(commands, func(c hookCommand) bool { return len(c.tools) > 0 })
	if feed {
		b.WriteString(clineReadPayload)
	}
	for _, cmd := range commands {
		if feed {
			b.WriteString(clineFeedPayload)
		}
		b.WriteString("\nset +e\n(\nset -e\n")
		b.WriteString(toolFilter(cmd.tools))
		b.WriteString(cmd.command)
		b.WriteString("\n)" + clineBlockOnExit2)
	}
	return b.String()
}

// clineReadPayload and clineFeedPayload read the payload once and put a
// fresh copy on stdin before each command. hookrun's clineDrift checks
// where both lines sit and drops them before it compares a script, so
// keep the two in step.
const (
	clineReadPayload = "aai_in=$(cat)\n"
	clineFeedPayload = "exec <<<\"$aai_in\"\n"
)

// hookCommand is one command of an event script. tools, when set, are
// the tool names it runs on: a portable hook's match kind.
type hookCommand struct {
	command string
	tools   []string
}

// toolFilter ends the command's subshell with no reply unless the call
// is to one of tools. Both runtimes write the payload with
// JSON.stringify, so the name appears as `"toolName":"<name>"`: the SDK
// as preToolUse.toolName (hook-file-hooks.ts:863-866,
// subprocess-runner.ts:358), the VS Code extension as the same field of
// its HookInput (hook-factory.ts:331-338, proto/cline/hooks.proto:44-47).
func toolFilter(tools []string) string {
	if len(tools) == 0 {
		return ""
	}
	patterns := make([]string, len(tools))
	for i, tool := range tools {
		var value strings.Builder
		encoder := json.NewEncoder(&value)
		encoder.SetEscapeHTML(false)
		_ = encoder.Encode(tool)
		patterns[i] = "*" + emit.ShellQuote(`"toolName":`+clineJSONSeparators(strings.TrimSuffix(value.String(), "\n"))) + "*"
	}
	return "case $aai_in in " + strings.Join(patterns, "|") + ") ;; *) exit 0 ;; esac\n"
}

// JSON.stringify leaves these separators literal; skip escaped backslashes.
func clineJSONSeparators(value string) string {
	var out strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' && i+1 < len(value) {
			if strings.HasPrefix(value[i:], `\u2028`) {
				out.WriteRune('\u2028')
				i += 5
				continue
			}
			if strings.HasPrefix(value[i:], `\u2029`) {
				out.WriteRune('\u2029')
				i += 5
				continue
			}
			out.WriteByte(value[i])
			i++
		}
		out.WriteByte(value[i])
	}
	return out.String()
}

// clineBlockPrelude sets up the stderr file and the JSON string escape
// every command's exit 2 check uses.
const clineBlockPrelude = `aai_err=$(mktemp)
trap 'rm -f "$aai_err"' EXIT
` + emit.HookJSONEscape

// clineBlockOnExit2 follows each command's subshell: it replays stderr,
// turns exit 2 into a cancel reply, and stops on any other failure. The
// subshell runs outside an && or || list, where bash would ignore
// `set -e` inside it.
const clineBlockOnExit2 = ` 2>"$aai_err"
aai_status=$?
set -e
cat "$aai_err" >&2
if [ "$aai_status" -eq 2 ]; then
  aai_msg=$(aai_json <"$aai_err") || aai_msg=
  printf 'HOOK_CONTROL\t{"cancel": true, "errorMessage": "%s"}\n' "${aai_msg:-blocked by a hook that exited 2}"
  exit 0
fi
[ "$aai_status" -eq 0 ] || exit "$aai_status"
`
