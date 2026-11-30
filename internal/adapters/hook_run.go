package adapters

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"time"

	"github.com/chemaclass/agnostic-ai/internal/adapters/antigravity"
	"github.com/chemaclass/agnostic-ai/internal/adapters/augment"
	"github.com/chemaclass/agnostic-ai/internal/adapters/claude"
	"github.com/chemaclass/agnostic-ai/internal/adapters/cline"
	"github.com/chemaclass/agnostic-ai/internal/adapters/codebuddy"
	"github.com/chemaclass/agnostic-ai/internal/adapters/codex"
	"github.com/chemaclass/agnostic-ai/internal/adapters/copilot"
	"github.com/chemaclass/agnostic-ai/internal/adapters/crush"
	"github.com/chemaclass/agnostic-ai/internal/adapters/cursor"
	"github.com/chemaclass/agnostic-ai/internal/adapters/factory"
	"github.com/chemaclass/agnostic-ai/internal/adapters/gemini"
	"github.com/chemaclass/agnostic-ai/internal/adapters/goose"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/adapters/kiro"
	"github.com/chemaclass/agnostic-ai/internal/adapters/openhands"
	"github.com/chemaclass/agnostic-ai/internal/adapters/qoder"
	"github.com/chemaclass/agnostic-ai/internal/adapters/trae"
	"github.com/chemaclass/agnostic-ai/internal/adapters/windsurf"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/hookrun"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// HookHandlers returns the command handlers sync writes for h on target,
// for the targets hookrun builds payloads for.
//
// sources, when given, are the project's hook specs: the Claude Code
// copy of a portable hook exits under Cursor only when Cursor's hooks
// file holds its own copy, which needs the spec h came from.
func HookHandlers(cfg *config.Config, target string, h spec.Entry, sources ...spec.Entry) ([]hookrun.Handler, error) {
	return hookHandlers(nil, cfg, target, h, sources...)
}

func hookHandlers(notes *emit.Notes, cfg *config.Config, target string, h spec.Entry, sources ...spec.Entry) ([]hookrun.Handler, error) {
	h = notes.TargetHook(target, h)
	var out []hookrun.Handler
	switch target {
	case "codebuddy":
		for _, c := range codebuddy.HookCommands(cfg, h) {
			out = append(out, hookrun.Handler{Command: c.Command, Timeout: time.Duration(c.Timeout) * time.Second})
		}
	case "claude":
		for _, c := range claude.CommandHandlers(claude.GuardCursorCopies(cfg, []spec.Entry{h}, CursorWritesCheck(cfg, sources))[0]) {
			out = append(out, hookrun.Handler{Command: c.Command, Args: c.Args, Shell: c.Shell, If: c.If, Timeout: time.Duration(c.Timeout) * time.Second, FailClosed: c.OnFailure == "block"})
		}
	case "codex":
		for _, c := range codex.HookCommands(h) {
			out = append(out, hookrun.Handler{Command: c.Command, CommandWindows: c.CommandWindows, Timeout: time.Duration(c.Timeout) * time.Second})
		}
	case "gemini":
		for _, c := range gemini.HookCommands(h) {
			out = append(out, hookrun.Handler{Command: c.Command, Env: c.Env, Timeout: c.Timeout})
		}
	case "cursor":
		doc, err := cursor.HookDoc(h)
		if err != nil {
			return nil, err
		}
		event, _ := h.Meta["event"].(string)
		handlers, err := hookrun.CursorHandlers(doc, event, cursor.HookTargetCommand)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", h.Path, err)
		}
		return handlers, nil
	case "crush":
		doc, err := crush.HookDoc(h, notes)
		if err != nil {
			return nil, err
		}
		handlers, err := hookrun.CrushHandlers(doc)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", h.Path, err)
		}
		return handlers, nil
	case "copilot":
		doc, err := copilot.HookDoc(h, notes)
		if err != nil {
			return nil, err
		}
		event, _ := h.Meta["event"].(string)
		handlers, err := hookrun.CopilotHandlers(doc, event)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", h.Path, err)
		}
		return handlers, nil
	case "qoder":
		doc, err := qoder.HookDoc(h, notes)
		if err != nil {
			return nil, err
		}
		event, _ := h.Meta["event"].(string)
		handlers, err := hookrun.QoderHandlers(doc, event)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", h.Path, err)
		}
		return handlers, nil
	case "cline":
		// The script sync would write for h alone; the synced one joins
		// every spec on the event.
		event, _ := h.Meta["event"].(string)
		path, script := cline.HookScriptPath(cfg, event), cline.HookScript(h)
		if path == "" || script == "" {
			return nil, nil
		}
		return []hookrun.Handler{{Command: filepath.ToSlash(path), Script: script}}, nil
	case "kiro":
		doc, err := kiro.HookDoc(h)
		if err != nil {
			return nil, err
		}
		handlers, err := hookrun.KiroHandlers(doc)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", h.Path, err)
		}
		return handlers, nil
	default:
		doc, err := hookDoc(notes, cfg, target, h)
		if err != nil {
			return nil, err
		}
		return hookrun.HandlersFromDoc(target, doc)
	}
	return out, nil
}

// SyncedHookCommands returns each command handler sync writes for h on
// target as the native file spells it, without the target export sync
// prepends and with exec-form args folded in. It returns false for a
// target with no renderer here, and for Cline, whose handler is the
// event script. A disabled hook counts: sync still writes it, and only
// hook run leaves it out.
func SyncedHookCommands(cfg *config.Config, target string, h spec.Entry) ([]string, bool) {
	if !hookrun.Supported(target) || target == "cline" {
		return nil, false
	}
	if _, ok := h.Meta["disabled"]; ok {
		h.Meta = maps.Clone(h.Meta)
		delete(h.Meta, "disabled")
	}
	handlers, err := hookHandlers(emit.DiscardNotes, cfg, target, h)
	if err != nil {
		return nil, false
	}
	var out []string
	for _, c := range handlers {
		if c.Command == "" {
			continue
		}
		command := c.Command
		if exportsHookTarget[target] {
			command = StripHookTargetExport(command, target)
		}
		out = append(out, ExecFormCommand(command, c.Args))
	}
	return out, true
}

// exportsHookTarget are the targets whose sync prepends the target
// export to a hook command; the others set it in the environment.
var exportsHookTarget = map[string]bool{"codex": true, "crush": true, "goose": true}

// hookDoc renders the hooks file sync writes for h alone on a target
// whose file shares the `hooks` block shape, or Factory's and Devin
// CLI's, which key the same groups by event at the top level, or
// Antigravity's, which keys them by hook definition name.
func hookDoc(notes *emit.Notes, cfg *config.Config, target string, h spec.Entry) ([]byte, error) {
	switch target {
	case "trae":
		return trae.HookDoc(h, notes)
	case "openhands":
		return openhands.HookDoc(h, notes)
	case "goose":
		return goose.HookDoc(cfg, h, notes)
	case "augment":
		return augment.HookDoc(h, notes)
	case "factory":
		return factory.HookDoc(h, notes)
	case "antigravity":
		return antigravity.HookDoc(h, notes)
	case "windsurf":
		return windsurf.HookDoc(h, notes)
	}
	return nil, nil
}

// HookScriptSiblings names, sorted, the other specs in hooks that sync
// writes into the same script as h on target: Cline joins every spec on
// an event in one script, with one stdout.
func HookScriptSiblings(cfg *config.Config, target string, hooks []spec.Entry, h spec.Entry) []string {
	if target != "cline" {
		return nil
	}
	event, _ := h.Meta["event"].(string)
	path := cline.HookScriptPath(cfg, event)
	if path == "" {
		return nil
	}
	var names []string
	for _, other := range hooks {
		other = emit.TargetHook(target, other)
		otherEvent, _ := other.Meta["event"].(string)
		if (other.Name == h.Name && other.Path == h.Path) || !other.EmitsTo(target) ||
			cline.HookScriptPath(cfg, otherEvent) != path || cline.HookScript(other) == "" {
			continue
		}
		names = append(names, other.Name)
	}
	slices.Sort(names)
	return names
}

// HookFile is the native file sync writes the hook spec named hook on
// event to on target, for the targets hookrun builds payloads for.
func HookFile(cfg *config.Config, target, hook, event string) string {
	switch target {
	case "codebuddy":
		return emit.OutputConfFile(cfg, target, emit.OutputSubDir(cfg, target, "settings.json", ".codebuddy/settings.json"))
	case "claude":
		return claude.SettingsFilePath(cfg)
	case "codex":
		return codex.HooksFilePath(cfg)
	case "gemini":
		return gemini.SettingsFilePath(cfg)
	case "trae":
		return trae.HooksFilePath(cfg)
	case "openhands":
		return openhands.HooksFilePath(cfg)
	case "goose":
		return goose.HooksFilePath(cfg)
	case "augment":
		return augment.SettingsFilePath(cfg)
	case "cursor":
		return cursor.HooksFilePath(cfg)
	case "crush":
		return crush.HooksFilePath(cfg)
	case "factory":
		return factory.HooksFilePath(cfg)
	case "copilot":
		return copilot.HooksFilePath(cfg)
	case "qoder":
		return qoder.SettingsFilePath(cfg)
	case "antigravity":
		return antigravity.HooksFilePath(cfg)
	case "cline":
		return cline.HookScriptPath(cfg, event)
	case "kiro":
		return kiro.HookFilePath(cfg, hook)
	case "windsurf":
		return windsurf.HooksFilePath(cfg)
	}
	return ""
}

// HookNativeMatcher is the matcher sync writes for a spec's matcher on
// event: Augment and Antigravity drop it on the events that take none,
// and Cline, whose event scripts have no matcher, on every event.
func HookNativeMatcher(target, event, matcher string) string {
	if target == "cline" {
		return ""
	}
	if target == "augment" && augment.SessionOnlyEvent(event) {
		return ""
	}
	if target == "antigravity" && !antigravity.MatcherEvent(event) {
		return ""
	}
	return matcher
}

// HookPluginRoot is the plugin directory a target sets PLUGIN_ROOT to,
// or "" when it has none.
func HookPluginRoot(cfg *config.Config, target string) string {
	if target == "goose" {
		return goose.PluginRoot(cfg)
	}
	return ""
}

// CursorWritesCheck is the Cursor copy check GuardCursorCopies takes, or
// nil when no sources are known.
func CursorWritesCheck(cfg *config.Config, sources []spec.Entry) func(spec.Entry) bool {
	if len(sources) == 0 {
		return nil
	}
	return cursorHookCopyBySource(cfg, sources)
}
