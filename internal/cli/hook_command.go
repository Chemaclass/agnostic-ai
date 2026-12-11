package cli

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/adapters/openhands"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/suggest"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// hookCommandAliases are keys people write for `command:` that no
// target reads, too far from it for an edit-distance typo.
var hookCommandAliases = []string{"run", "cmd", "exec", "execute", "script", "commands"}

// hookRunnable reports whether a hook spec names something a target
// runs: a command or another handler at the top level or under the
// `x-<target>` block of a tool it reaches, Kiro's `x-kiro.action`, or the
// `hooks` an import writes under `x-gemini`, `x-qwen`, or `x-grok`. A
// hook with none of them is written nowhere.
func hookRunnable(e spec.Entry) bool {
	if hasHookHandler(e.Meta) {
		return true
	}
	if e.EmitsTo("openhands") {
		if _, model, err := openhands.ModelHookFromMeta(e.Meta); model && err == nil {
			return true
		}
	}
	for _, target := range adapters.Names() {
		native, ok := e.Meta["x-"+target].(map[string]any)
		if !ok || !e.EmitsTo(target) {
			continue
		}
		if hasHookHandler(native) || target == "kiro" && native["action"] != nil {
			return true
		}
		if target != "gemini" && target != "qwen" && target != "grok" {
			continue
		}
		switch hooks := native["hooks"].(type) {
		case []any:
			if len(hooks) > 0 {
				return true
			}
		case map[string]any:
			if len(hooks) > 0 {
				return true
			}
		}
	}
	return false
}

func hasHookHandler(meta map[string]any) bool {
	if len(userHookCommands(meta["command"])) > 0 {
		return true
	}
	for _, key := range []string{"commandWindows", "prompt", "url", "server", "tool", "agent"} {
		if value, _ := meta[key].(string); value != "" {
			return true
		}
	}
	return false
}

// hookCommandIssues reports each hook spec with nothing to run, naming
// the key that was probably meant as `command:`.
func hookCommandIssues(hooks []spec.Entry) []validationIssue {
	var out []validationIssue
	for _, e := range hooks {
		if e.Kind != spec.KindHook {
			continue
		}
		if e.EmitsTo("openhands") {
			if _, model, err := openhands.ModelHookFromMeta(e.Meta); model && err != nil {
				out = append(out, validationIssue{Path: e.Path, Field: "x-openhands", Message: err.Error(), entry: e})
				continue
			}
		}
		if hookRunnable(e) {
			continue
		}
		message := "hook has no `command`, so no tool runs it; add `command:` with the shell command to run"
		list, _ := e.Meta["command"].([]any)
		notText := slices.ContainsFunc(list, func(item any) bool { _, text := item.(string); return !text })
		if kind := wrongValueKind(e.Meta["command"]); notText {
			// A hook takes a list of commands. This one has an entry
			// that is not text, and none a tool can run.
			message = "hook `command:` lists no shell command as text, so no tool runs it; write each entry as text"
		} else if kind != "" && kind != "empty" && kind != "a list" {
			// The key is there with a value no tool can run.
			message = "hook `command:` is " + kind + ", so no tool runs it; write the shell command as text"
		} else if key := hookCommandMisspelling(e.Meta); key != "" {
			message += fmt.Sprintf(" (did you mean `command:` instead of `%s:`?)", key)
		}
		out = append(out, validationIssue{Path: e.Path, Field: "command", Message: message, entry: e})
	}
	return out
}

func hookCommandMisspelling(meta map[string]any) string {
	keys := slices.Sorted(maps.Keys(meta))
	for _, key := range keys {
		if slices.Contains(hookCommandAliases, key) || suggest.Name(key, []string{"command"}) != "" {
			return key
		}
	}
	return ""
}

// lintHookCommands reports the hookCommandIssues validate reports
// (LINT052, error).
func lintHookCommands(hooks []spec.Entry) []lintFinding {
	var out []lintFinding
	for _, issue := range hookCommandIssues(hooks) {
		// The finding is about `command:` when the spec writes it, and
		// about the key written in its place otherwise.
		key := issue.Field
		if _, written := issue.entry.Meta[key]; !written && key == "command" {
			key = hookCommandMisspelling(issue.entry.Meta)
		}
		out = append(out, lintFinding{Code: "LINT052", Severity: lintError, Path: issue.Path, Message: issue.Message, Line: topLevelKeyLine(issue.Path, key)})
	}
	return out
}

// topLevelKeyLine returns the 1-based line where the file at path
// writes the top-level key, or 0 when it cannot tell. In a Markdown
// spec only the frontmatter counts.
func topLevelKeyLine(path, key string) int {
	if key == "" {
		return 0
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	lines := strings.Split(string(data), "\n")
	first, markdown := 0, false
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".mdc":
		if strings.TrimRight(lines[0], " \t\r") != "---" {
			return 0
		}
		first, markdown = 1, true
	}
	for i := first; i < len(lines); i++ {
		if markdown && strings.TrimRight(lines[i], " \t\r") == "---" {
			return 0
		}
		if textedit.IsTopLevelKeyLine(lines[i], key) {
			return i + 1
		}
	}
	return 0
}

// wrongValueKind names what a field holds when it should hold text, for
// a message that says more than "missing": "a number", "a list". It
// returns "" for text and for a field that is not set.
func wrongValueKind(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		if strings.TrimSpace(v) == "" {
			return "empty"
		}
		return ""
	case bool:
		return "true or false"
	case int, int64, uint64, float64:
		return "a number"
	case []any:
		return "a list"
	case map[string]any:
		return "a map"
	}
	return "not text"
}
