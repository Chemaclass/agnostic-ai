package factory

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

var hookPaths = emit.HookPaths{ProjectRootVariable: "FACTORY_PROJECT_DIR", GitProjectRoot: true}

func (Adapter) HookPaths() emit.HookPaths { return hookPaths }

const defaultHooksFile = ".factory/hooks.json"

// HooksDisabledKey is the standalone hook file's top-level policy flag.
const HooksDisabledKey = "hooksDisabled"

// hookLifecycle is the event order docs.factory.com/harness/hooks' own
// Event Reference table uses: PreToolUse, PostToolUse, UserPromptSubmit,
// Notification, Stop, SubagentStop, PreCompact, SessionStart,
// SessionEnd (re-verified 2026-09-11 against that page; #629). Events
// outside this list follow in first-seen order.
var hookLifecycle = []string{
	"PreToolUse", "PostToolUse", "UserPromptSubmit", "Notification",
	"Stop", "SubagentStop", "PreCompact", "SessionStart", "SessionEnd",
}

func (Adapter) HookEvents() []string { return slices.Clone(hookLifecycle) }

// hookEntry mirrors one command object in a matcher group's `hooks`
// array. docs.factory.com/harness/hooks' own field table marks `type`
// required and states "Currently only \"command\" is supported", so
// this always writes "command"; there is no `type: mcp_tool` or `type:
// prompt` alternative the way Codex and Windsurf/Devin CLI's own hook
// schemas carry. `onFailure` comes from the portable `failClosed`, or
// from `x-factory.onFailure` for another value; `preserveRiskLevel`
// comes from `x-factory.preserveRiskLevel`.
type hookEntry struct {
	Type              string `json:"type"`
	Command           string `json:"command"`
	Timeout           int    `json:"timeout,omitempty"`
	PreserveRiskLevel bool   `json:"preserveRiskLevel,omitempty"`
	OnFailure         string `json:"onFailure,omitempty"`
}

// failureBlockEvents are where `onFailure: "block"` blocks: "on
// `PreToolUse`, `PostToolUse`, `UserPromptSubmit`, or `PreCompact`"
// (docs.factory.com/harness/hooks, Hook output). A `PreCompact` block
// stops a manual compaction only, never an automatic one.
var failureBlockEvents = []string{"PreToolUse", "PostToolUse", "UserPromptSubmit", "PreCompact"}

// FailureBlocks reports whether Factory honors `onFailure: "block"` on
// event.
func FailureBlocks(event string) bool {
	return slices.Contains(failureBlockEvents, event)
}

// onFailure is the entry's `onFailure`: "block" for a portable
// `failClosed: true`, else `x-factory.onFailure` as written.
func onFailure(meta, native map[string]any) string {
	if emit.HookBoolMeta(meta, "failClosed") {
		return "block"
	}
	value, _ := native["onFailure"].(string)
	return value
}

// hookGroup mirrors one `{matcher, hooks}` object in a hook event's
// array. Matcher stays non-omitempty: the vendor's own quickstart
// example always writes the key, and its field table states "Empty,
// omitted, or `*` matches everything", making an explicit empty
// string meaningful rather than absent.
//
// The vendor's other matcher-group field, `commandRegex` ("Additional
// regex filter for Execute commands"), has no portable counterpart, so
// a hook spec sets it through `x-factory.commandRegex`. Specs with
// different regexes never share a group.
type hookGroup struct {
	Matcher      string      `json:"matcher"`
	CommandRegex string      `json:"commandRegex,omitempty"`
	Hooks        []hookEntry `json:"hooks"`
}

// hooksDoc is `.factory/hooks.json`'s exact top-level shape:
// `{"<Event>": [{matcher, hooks: [...]}]}`, with no wrapper key.
// "Standalone `hooks.json` files are keyed directly by event name"
// (docs.factory.com/harness/hooks), the one other divergence
// Windsurf/Devin CLI's `.devin/hooks.v1.json` also carries, so this
// borrows that adapter's side-order MarshalJSON rather than the
// wrapped `{"hooks": {...}}` shape claude/codex/qoder/openhands share.
type hooksDoc struct {
	order  []string
	events map[string][]hookGroup
}

// MarshalJSON renders `{<Event>: [...], ...}` in `order`, with no
// surrounding `"hooks"` key.
func (d *hooksDoc) MarshalJSON() ([]byte, error) {
	return emit.MarshalOrderedObject(d.order, d.events, emit.MarshalJSONCompact)
}

// emitHooks merges sync's hooks into `.factory/hooks.json` (override via
// outputs.factory.hooks-file), the project-tier file Droid CLI reads
// for hooks: "Project | `.factory/hooks.json` | Commit to share with
// teammates." (docs.factory.com/harness/hooks, #629). Entries sync did
// not write stay, and only sync's own leave when the specs go (#1858).
func emitHooks(sess *emit.Session, hooks, settings []spec.Entry, cfg *config.Config, dryRun bool) error {
	path := emit.OutputHooksFile(cfg, target, defaultHooksFile)
	planned := emit.NewOrderedJSON()
	var order []string
	if doc := buildHooksWithSession(sess, hooks, sess.Notes()); doc != nil {
		order = doc.order
		body, err := emit.MarshalJSONCompact(doc)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(body, planned); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if err := sess.MaterializeNeutralHookScripts(hooks, target, emit.HookScriptsDir(target), dryRun); err != nil {
			return err
		}
	}
	if disabled, ok := hooksDisabled(settings); ok {
		if err := planned.Set(HooksDisabledKey, disabled); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		order = append(order, HooksDisabledKey)
	}
	if planned.Len() == 0 {
		// Releasing the file takes out only sync's entries.
		return nil
	}
	// Hook entries sync did not write stay; sync claims only its own (#1858).
	keys, ok, err := sess.OwnedRootLists(path, planned, dryRun, HooksDisabledKey)
	if err != nil || !ok {
		return err
	}
	return sess.MergeJSONFileOrdered(path, keys, nil, order, dryRun)
}

func hooksDisabled(settings []spec.Entry) (bool, bool) {
	value, ok := emit.SettingsCustomKeys(settings, target)[HooksDisabledKey].(bool)
	return value, ok
}

// buildHooks returns the rendered document, or nil when no spec
// produces a hook entry. `type` always renders "command": the
// vendor's field table documents no other value, the same "always
// command" choice qoder.go's buildHooksBlock already makes for the
// identical reason.
func buildHooks(hooks []spec.Entry, notes *emit.Notes) *hooksDoc {
	return buildHooksWithSession(nil, hooks, notes)
}

func buildHooksWithSession(sess *emit.Session, hooks []spec.Entry, notes *emit.Notes) *hooksDoc {
	return buildHooksWith(notes, hooks, func(command string, meta map[string]any) string {
		return sess.ShellHookCommand(command, target, meta)
	}, nil)
}

// NoteUserHookGaps reports once what Factory's hooks file cannot carry from
// hooks, as the project file does.
func NoteUserHookGaps(hooks []spec.Entry, notes *emit.Notes) {
	buildHooks(hooks, notes)
}

// UserHookGroups renders h as the matcher groups `~/.factory/hooks.json`
// holds, keyed by event, with each script path pointing into scriptsDir.
// It returns nil when h produces no handler, and reports no notes: see
// NoteUserHookGaps.
func UserHookGroups(h spec.Entry, scriptsDir string) (map[string][]any, error) {
	doc := buildHooksWith(emit.DiscardNotes, []spec.Entry{h}, func(command string, meta map[string]any) string {
		return emit.ExecFormCommand(emit.RewriteUserHookPath(command, target, scriptsDir, meta), emit.HookArgs(target, meta))
	}, func(path string) string {
		return emit.RewriteUserHookPath(path, target, scriptsDir)
	})
	if doc == nil {
		return nil, nil
	}
	return emit.UserHookGroups(doc)
}

// buildHooksWith renders hooks with rewrite turning each spec command into
// the command line Droid runs. rewriteBare resolves the paths of a
// portable wrapper, and nil keeps the project-level ones.
func buildHooksWith(notes *emit.Notes, hooks []spec.Entry, rewrite func(string, map[string]any) string, rewriteBare func(string) string) *hooksDoc {
	type matcherKey struct{ matcher, commandRegex string }
	var groups emit.HookGroups[matcherKey, hookEntry]
	var ignoredFailClosed, ignoredPreserveRisk int

	for _, h := range hooks {
		event, _ := h.Meta["event"].(string)
		if event == "" {
			continue
		}
		commands := emit.HookCommands(h.Meta["command"])
		if len(commands) == 0 {
			continue
		}
		matcher, _ := h.Meta["matcher"].(string)
		timeout := emit.HookIntMeta(h.Meta, "timeout")
		native, _ := emit.CustomTargetMeta(h.Meta, target)
		commandRegex, _ := native["commandRegex"].(string)
		failure := onFailure(h.Meta, native)
		if failure == "block" && !FailureBlocks(event) {
			ignoredFailClosed++
		}
		// Written on any event, so import reads back the entry it came from.
		preserveRisk, _ := native["preserveRiskLevel"].(bool)
		if preserveRisk && event != "PreToolUse" {
			ignoredPreserveRisk++
		}

		key := matcherKey{matcher: matcher, commandRegex: commandRegex}
		for _, command := range commands {
			groups.Add(event, key, hookEntry{
				Type:              "command",
				Command:           portableHook(h, rewrite(command, h.Meta), rewriteBare),
				Timeout:           timeout,
				PreserveRiskLevel: preserveRisk,
				OnFailure:         failure,
			})
		}
	}
	notes.FieldNoOp(target, spec.KindHook, "failClosed", ignoredFailClosed,
		"Factory's onFailure block has no effect on Stop, SubagentStop, Notification, SessionStart, or SessionEnd; use PreToolUse, PostToolUse, UserPromptSubmit, or PreCompact (manual compaction only) for a failure gate")
	notes.FieldNoOp(target, spec.KindHook, "x-factory.preserveRiskLevel", ignoredPreserveRisk,
		"Factory reads preserveRiskLevel on PreToolUse only, where a hook rewrites an Execute command")
	order, events := emit.OrderedHookGroups(groups, hookLifecycle, func(a, b matcherKey) int {
		return cmp.Or(cmp.Compare(a.matcher, b.matcher), cmp.Compare(a.commandRegex, b.commandRegex))
	}, func(key matcherKey, handlers []hookEntry) hookGroup {
		return hookGroup{Matcher: key.matcher, CommandRegex: key.commandRegex, Hooks: handlers}
	})
	if len(order) == 0 {
		return nil
	}
	return &hooksDoc{order: order, events: events}
}

func portableHook(h spec.Entry, command string, rewriteBare func(string) string) string {
	if rewriteBare == nil {
		return emit.WrapPortableHook(h, target, command)
	}
	return emit.PortableHookCommand(h, target, command, rewriteBare)
}
