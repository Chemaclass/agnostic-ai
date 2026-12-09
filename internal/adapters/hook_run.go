package adapters

import (
	"maps"

	"github.com/chemaclass/agnostic-ai/internal/adapters/claude"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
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
	adapter, _ := Get(target)
	if runner, ok := adapter.(HookRunHandlerProvider); ok {
		if target == "claude" {
			h = claude.GuardCursorCopies(cfg, []spec.Entry{h}, CursorWritesCheck(cfg, sources))[0]
		}
		return runner.HookRunHandlers(cfg, h, notes)
	}
	var doc []byte
	if renderer, ok := adapter.(HookRunDocumentProvider); ok {
		var err error
		doc, err = renderer.HookRunDocument(cfg, h, notes)
		if err != nil {
			return nil, err
		}
	}
	return hookrun.HandlersFromDoc(target, doc)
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

// HookFile is the native file sync writes the hook spec named hook on
// event to on target, for the targets hookrun builds payloads for.
func HookFile(cfg *config.Config, target, hook, event string) string {
	adapter, _ := Get(target)
	if provider, ok := adapter.(HookFileProvider); ok {
		return provider.HooksFile(cfg, hook, event)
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
