package emit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/shellquote"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// HookTargetEnv names the variable a synced hook reads to learn which
// target ran it, so one shared script can pick that tool's reply
// protocol instead of guessing from the payload (#1219).
const HookTargetEnv = "AGNOSTIC_AI_TARGET"

// ExportHookTarget prefixes a shell-form command so every command in it,
// not only the first of an `a && b` list, sees the target. Use it only
// where the target's runner is a POSIX shell on every platform: cmd.exe
// and PowerShell have no `export`, and the hook would fail there.
func ExportHookTarget(command, target string) string {
	return hookTargetExport(target) + command
}

// StripHookTargetExport undoes ExportHookTarget, so an import reads back
// the command the spec declared.
func StripHookTargetExport(command, target string) string {
	stripped, _ := strings.CutPrefix(command, hookTargetExport(target))
	return stripped
}

func hookTargetExport(target string) string {
	return "export " + HookTargetEnv + "=" + target + "; "
}

// cursorCopyGuard ends a command Cursor runs from another tool's hooks
// file, so the hook runs once there, as Cursor's own copy. Cursor's
// sessionStart hook sets AGNOSTIC_AI_TARGET=cursor for later hooks; any
// other value, or none, runs the command.
const cursorCopyGuard = `[ "$` + HookTargetEnv + `" = cursor ] && exit 0; `

// GuardCursorCopy prefixes command with the Cursor copy guard.
func GuardCursorCopy(command string) string {
	return cursorCopyGuard + command
}

// StripCursorGuard undoes GuardCursorCopy, so an import reads back the
// command the spec declared.
func StripCursorGuard(command string) string {
	stripped, _ := strings.CutPrefix(command, cursorCopyGuard)
	return stripped
}

// WithHookTarget returns env with the target variable added. A value the
// spec set already wins, so an author can pin or override it.
func WithHookTarget[V any](env map[string]V, target V) map[string]V {
	out := make(map[string]V)
	maps.Copy(out, env)
	if _, ok := out[HookTargetEnv]; !ok {
		out[HookTargetEnv] = target
	}
	return out
}

// WithoutHookTarget drops the target variable sync added, keeping any
// other value, so an import does not copy it into a spec. It returns nil
// when nothing else is left.
func WithoutHookTarget[V any](env map[string]V, target V) map[string]V {
	if value, ok := env[HookTargetEnv]; !ok || any(value) != any(target) {
		return env
	}
	out := make(map[string]V, len(env))
	for k, v := range env {
		if k != HookTargetEnv {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// SetHookTargetEnv adds the target to doc's `env` object, or with want
// false drops the value sync added, and the object once it is empty.
// A value set by hand stays, and so does the order of the other keys.
func SetHookTargetEnv(doc *OrderedJSON, target string, want bool) error {
	env := NewOrderedJSON()
	if raw, ok := doc.Get("env"); ok {
		raw = bytes.TrimSpace(raw)
		if len(raw) > 0 && raw[0] != '{' && !bytes.Equal(raw, []byte("null")) {
			return errors.New("env must be an object")
		}
		if err := json.Unmarshal(raw, env); err != nil {
			return fmt.Errorf("parse env: %w", err)
		}
	}
	raw, ok := env.Get(HookTargetEnv)
	var value string
	if ok {
		_ = json.Unmarshal(raw, &value)
	}
	switch {
	case want && !ok:
		if err := env.Set(HookTargetEnv, target); err != nil {
			return fmt.Errorf("marshal env: %w", err)
		}
	case !want && ok && value == target:
		env.Delete(HookTargetEnv)
	default:
		return nil
	}
	if env.Len() == 0 {
		doc.Delete("env")
		return nil
	}
	if err := doc.Set("env", env); err != nil {
		return fmt.Errorf("marshal env: %w", err)
	}
	return nil
}

// ShellQuote quotes s as one POSIX shell word.
func ShellQuote(s string) string {
	return shellquote.POSIX(s)
}

// ExecFormCommand folds an exec-form hook's args into a shell-form
// command for a target with no `args` field. Each argument is quoted so
// a POSIX shell passes it verbatim, and so is the command when it holds
// anything but plain word characters, such as a path with a space.
// Left bare, an interpreter such as `node` or `bash` would read the
// hook's JSON payload on stdin as its program. With no args the command
// is shell form and stays as written.
func ExecFormCommand(command string, args []string) string {
	if len(args) == 0 {
		return command
	}
	if strings.IndexFunc(command, func(r rune) bool { return !isShellWordRune(r) }) >= 0 {
		command = ShellQuote(command)
	}
	var commandSb141 strings.Builder
	for _, arg := range args {
		commandSb141.WriteString(" " + ShellQuote(arg))
	}
	command += commandSb141.String()
	return command
}

// TargetHooks returns hooks with the keys that decide when, what and how
// long it runs, and what the tool shows meanwhile (targetHookKeys), read after each spec's `x-<target>`
// override, as the spec format documents for every key. Emitters read
// them from the top level, so a hook fires and runs as its override says
// on every target.
// Other keys under `x-<target>` stay for the adapter that reads them.
func TargetHooks(target string, hooks []spec.Entry) []spec.Entry {
	if len(hooks) == 0 {
		return hooks
	}
	out, _ := targetHooks(DiscardNotes, target, hooks)
	return out
}

// TargetHooksForEmit is TargetHooks for the adapter about to write the
// hooks: it also records one note when a timeout was left out.
func (notes *Notes) TargetHooksForEmit(target string, hooks []spec.Entry) []spec.Entry {
	out, dropped := targetHooks(notes, target, hooks)
	notes.FieldNoOp(target, spec.KindHook, "timeout", dropped,
		"a hook timeout is a number of seconds, zero or more, so sync leaves this one out and the tool uses its default")
	return out
}

func TargetHooksForEmit(target string, hooks []spec.Entry) []spec.Entry {
	return (*Notes)(nil).TargetHooksForEmit(target, hooks)
}

func targetHooks(notes *Notes, target string, hooks []spec.Entry) ([]spec.Entry, int) {
	if len(hooks) == 0 {
		return hooks, 0
	}
	out := make([]spec.Entry, len(hooks))
	dropped := 0
	for i, h := range hooks {
		resolved, left := withoutUnusableTimeout(target, resolveTargetHook(notes, target, h))
		if left {
			dropped++
		}
		out[i] = resolved
	}
	return out, dropped
}

// timeoutCheckedByAdapter names the targets that refuse a bad timeout
// themselves, with the spec path, so it must reach them as written.
var timeoutCheckedByAdapter = map[string]bool{"opencode": true, "kimi": true}

// withoutUnusableTimeout returns h without a timeout no tool can use,
// and whether it left one out.
func withoutUnusableTimeout(target string, h spec.Entry) (spec.Entry, bool) {
	if timeoutCheckedByAdapter[target] || !unusableHookTimeout(h.Meta["timeout"]) {
		return h, false
	}
	h.Meta = maps.Clone(h.Meta)
	delete(h.Meta, "timeout")
	// Some adapters read the override block again, so the value goes
	// from there too.
	if native, ok := h.Meta[XPrefix+target].(map[string]any); ok {
		if _, set := native["timeout"]; set {
			native = maps.Clone(native)
			delete(native, "timeout")
			h.Meta[XPrefix+target] = native
		}
	}
	return h, true
}

// unusableHookTimeout reports a timeout no tool can use: a negative
// or non-finite number, or text that is not a whole number. Written as
// is, -5 reached each tool's hooks file, .inf failed the JSON writer,
// and text was dropped without a word. A fraction stays: Cursor reads
// 0.5 as half a second.
func unusableHookTimeout(raw any) bool {
	switch v := raw.(type) {
	case int:
		return v < 0
	case int64:
		return v < 0
	case float64:
		return v < 0 || math.IsInf(v, 0) || math.IsNaN(v)
	case string:
		// Whole decimal digits only: adapters read a quoted number with
		// an integer scan, which takes "1e2" as 1.
		n, err := strconv.Atoi(strings.TrimSpace(v))
		return err != nil || n < 0
	case nil:
		return false
	}
	return true
}

// TargetHook is TargetHooks for one hook.
func TargetHook(target string, h spec.Entry) spec.Entry {
	return DiscardNotes.TargetHook(target, h)
}

func (notes *Notes) TargetHook(target string, h spec.Entry) spec.Entry {
	h, _ = withoutUnusableTimeout(target, resolveTargetHook(notes, target, h))
	return h
}

func resolveTargetHook(notes *Notes, target string, h spec.Entry) spec.Entry {
	override, _ := h.Meta[XPrefix+target].(map[string]any)
	if len(override) == 0 {
		return h
	}
	nativeKeys := NativeHookHandlerKeysFor(target)
	keys := targetHookKeys
	if len(nativeKeys) > 0 {
		keys = slices.Concat(keys, nativeKeys)
	}
	if !slices.ContainsFunc(keys, func(key string) bool { _, ok := override[key]; return ok }) {
		return h
	}
	resolved := notes.ResolveMeta(h.Meta, target)
	if command, exists := override["command"]; exists {
		dir := ""
		if commands := HookCommands(command); len(commands) > 0 {
			dir = h.HookAssetDir(commands[0], target)
		}
		h.HookAssetDirs = maps.Clone(h.HookAssetDirs)
		if h.HookAssetDirs == nil {
			h.HookAssetDirs = map[string]string{}
		}
		h.HookAssetDirs["command"] = dir
	}
	meta := maps.Clone(h.Meta)
	for _, key := range keys {
		value, ok := resolved[key]
		if !ok {
			delete(meta, key)
			continue
		}
		if native := override[key]; nativeHookText[key] && native != nil && slices.Contains(nativeKeys, key) {
			// A text field takes only text. Anything else under the
			// override is a mistake, and the portable value stays.
			if _, text := native.(string); !text {
				continue
			}
		}
		if nativeHookFlags[key] && value != nil && slices.Contains(nativeKeys, key) {
			// One spelling for every writer: a quoted "true" becomes true.
			value = HookBoolMeta(resolved, key)
		}
		meta[key] = value
		if h.MetaKeys != nil && !slices.Contains(h.MetaKeys, key) {
			h.MetaKeys = append(slices.Clone(h.MetaKeys), key)
		}
	}
	h.Meta = meta
	return h
}

var targetHookKeys = []string{"event", "matcher", "command", "args", "timeout", "statusMessage"}

// NativeHookHandlerKeysFor looks up extra handler fields to resolve from the target override.
func NativeHookHandlerKeysFor(target string) []string {
	return declarationsFor(target).NativeHookHandlerKeys
}

var nativeHookText = map[string]bool{"if": true, "shell": true}

var nativeHookFlags = map[string]bool{"once": true, "async": true, "asyncRewake": true}

// HookArgs returns a hook spec's exec-form args on target, after its
// `x-<target>` override, the same view RewriteHookPath reads.
func HookArgs(target string, meta map[string]any) []string {
	return StringSlice(DiscardNotes.ResolveMeta(meta, target)["args"])
}

// ShellHookCommand is one entry of a hook spec's command as a target
// with no `args` field writes it: the path rewritten for target, then
// the exec-form args folded in. Use it only where the target hands the
// command to a shell.
func ShellHookCommand(command, target string, meta map[string]any) string {
	return (*Session)(nil).ShellHookCommand(command, target, meta)
}

func (s *Session) ShellHookCommand(command, target string, meta map[string]any) string {
	return ExecFormCommand(s.RewriteHookPath(command, target, meta), HookArgs(target, meta))
}

// PowerShellReadsFold reports whether PowerShell runs ExecFormCommand's
// result with the same words as a POSIX shell. It does not when the
// command is quoted, which PowerShell reads as a string, not a program,
// or when an arg is empty or holds a quote: PowerShell doubles an
// apostrophe to escape it, and Windows PowerShell drops an empty arg and
// mangles a double quote.
func PowerShellReadsFold(command string, args []string) bool {
	if len(args) == 0 {
		return true
	}
	if strings.IndexFunc(command, func(r rune) bool { return !isShellWordRune(r) }) >= 0 {
		return false
	}
	for _, arg := range args {
		if arg == "" || strings.ContainsAny(arg, `'"`) {
			return false
		}
	}
	return true
}

func isShellWordRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_./:@%+=,-", r)
}
