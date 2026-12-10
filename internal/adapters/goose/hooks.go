package goose

import (
	"cmp"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var hookPaths = emit.HookPaths{ScriptsDir: ".agents/plugins/agnostic-ai/hooks"}

func (Adapter) HookPaths() emit.HookPaths { return hookPaths }

const defaultHooksFile = ".agents/plugins/agnostic-ai/hooks/hooks.json"

var hookLifecycle = []string{
	"SessionStart", "SessionEnd", "Stop", "UserPromptSubmit",
	"PreToolUse", "PreToolUseResult", "PostToolUse", "PostToolUseFailure",
	"BeforeReadFile", "AfterFileEdit", "BeforeShellExecution", "AfterShellExecution",
}

func (Adapter) HookEvents() []string { return slices.Clone(hookLifecycle) }

type hookAction struct {
	Type      string `json:"type"`
	Command   string `json:"command"`
	Timeout   int    `json:"timeout,omitempty"`
	OnFailure string `json:"on_failure,omitempty"`
}

type hookGroup struct {
	Matcher string       `json:"matcher,omitempty"`
	Hooks   []hookAction `json:"hooks"`
}

type hooksDoc struct {
	order  []string
	events map[string][]hookGroup
}

func (d hooksDoc) MarshalJSON() ([]byte, error) {
	var body strings.Builder
	body.WriteString(`{"hooks":{`)
	for i, event := range d.order {
		if i > 0 {
			body.WriteByte(',')
		}
		key, err := json.Marshal(event)
		if err != nil {
			return nil, err
		}
		groups, err := json.Marshal(d.events[event])
		if err != nil {
			return nil, err
		}
		body.Write(key)
		body.WriteByte(':')
		body.Write(groups)
	}
	body.WriteString("}}")
	return []byte(body.String()), nil
}

// emitHooks writes the plugin's `hooks/hooks.json` and returns the
// plugin root the manifest belongs at, or "" when no hook spec
// contributes. The caller writes the manifest, so one plugin carrying
// both skills and hooks gets a single `plugin.json` (#862).
func emitHooks(sess *emit.Session, hooks []spec.Entry, cfg *config.Config, dryRun bool) (string, error) {
	hooksPath := emit.OutputHooksFile(cfg, target, defaultHooksFile)
	scriptsDir := filepath.ToSlash(filepath.Dir(hooksPath))
	doc := buildHooksIntoWithSession(sess, sess.Notes(), hooks, scriptsDir)
	if doc == nil {
		return "", nil
	}
	hooksBody, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", err
	}
	if filepath.Base(hooksPath) != "hooks.json" || filepath.Base(filepath.Dir(hooksPath)) != "hooks" {
		return "", fmt.Errorf("goose: hooks file %s must end in hooks/hooks.json so Goose can discover the plugin", hooksPath)
	}
	if err := sess.MaterializeNeutralHookScripts(hooks, target, scriptsDir, dryRun); err != nil {
		return "", err
	}
	if err := sess.WriteFile(hooksPath, string(hooksBody)+"\n", dryRun); err != nil {
		return "", err
	}
	return filepath.ToSlash(filepath.Dir(filepath.Dir(hooksPath))), nil
}

func buildHooksInto(notes *emit.Notes, hooks []spec.Entry, scriptDirs ...string) *hooksDoc {
	return buildHooksIntoWithSession(nil, notes, hooks, scriptDirs...)
}

func buildHooksIntoWithSession(sess *emit.Session, notes *emit.Notes, hooks []spec.Entry, scriptDirs ...string) *hooksDoc {
	scriptsDir := emit.HookScriptsDir(target)
	if len(scriptDirs) > 0 {
		scriptsDir = scriptDirs[0]
	}
	return buildHooksWith(notes, hooks, func(command string, meta map[string]any) string {
		return emit.RewriteNeutralHookPath(sess.RewriteHookRoot(command, target, meta), scriptsDir, len(emit.HookArgs(target, meta)) > 0)
	}, func(path string) string {
		return emit.RewriteNeutralHookPath(sess.RewriteHookRoot(path, target), scriptsDir)
	})
}

func buildHooksWith(notes *emit.Notes, hooks []spec.Entry, rewrite func(string, map[string]any) string, rewriteBare func(string) string) *hooksDoc {
	var groups emit.HookGroups[string, hookAction]
	var invalidOnFailure, misplacedOnFailure, misplacedFailClosed int
	for _, hook := range hooks {
		event, _ := hook.Meta["event"].(string)
		commands := emit.HookCommands(hook.Meta["command"])
		if event == "" || len(commands) == 0 {
			continue
		}
		matcher, _ := hook.Meta["matcher"].(string)
		native, _ := emit.CustomTargetMeta(hook.Meta, target)
		onFailure, _ := native["on_failure"].(string)
		if onFailure != "" && onFailure != "allow" && onFailure != "block" {
			invalidOnFailure++
			onFailure = ""
		}
		if onFailure != "" && event != "PreToolUse" {
			misplacedOnFailure++
			onFailure = ""
		}
		if emit.HookBoolMeta(hook.Meta, "failClosed") {
			switch {
			case event != "PreToolUse":
				misplacedFailClosed++
			case onFailure == "" && native["on_failure"] == nil:
				onFailure = "block"
			}
		}
		args := emit.HookArgs(target, hook.Meta)
		for _, command := range commands {
			// Goose runs every command with `sh -c`, Windows included.
			command = emit.ExecFormCommand(rewrite(command, hook.Meta), args)
			command = emit.PortableHookCommand(hook, target, command, rewriteBare)
			groups.Add(event, matcher, hookAction{
				Type: "command", Command: emit.ExportHookTarget(command, target),
				Timeout: emit.HookIntMeta(hook.Meta, "timeout"), OnFailure: onFailure,
			})
		}
	}
	notes.FieldNoOp(target, spec.KindHook, "x-goose.on_failure", invalidOnFailure,
		"Goose accepts only allow or block")
	notes.FieldNoOp(target, spec.KindHook, "x-goose.on_failure", misplacedOnFailure,
		"Goose reads the failure policy only on PreToolUse")
	notes.FieldNoOp(target, spec.KindHook, "failClosed", misplacedFailClosed,
		"Goose reads the failure policy only on PreToolUse")
	order, events := emit.OrderedHookGroups(groups, hookLifecycle, cmp.Compare[string], func(matcher string, handlers []hookAction) hookGroup {
		return hookGroup{Matcher: matcher, Hooks: handlers}
	})
	if len(order) == 0 {
		return nil
	}
	return &hooksDoc{order: order, events: events}
}
