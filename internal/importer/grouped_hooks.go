package importer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// groupedHookEntry is the inner hook object every claude-style grouped
// hook file carries: `{type, command, timeout}` inside a
// `{matcher, hooks: [...]}` group, itself inside a map keyed by event
// name. Claude's own settings.json carries a dozen more keys, which
// importClaudeHooks reads through claudehooks.CommandEntry; trae and
// goose document only these three, so reading more would invent fields
// their vendors never write.
type groupedHookEntry struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

// sortedHookEvents returns the event keys of a decoded hook map in a
// stable order, so re-importing the same file writes the same specs in
// the same order every time.
func sortedHookEvents[T any](byEvent map[string][]T) []string {
	events := make([]string, 0, len(byEvent))
	for event := range byEvent {
		events = append(events, event)
	}
	slices.Sort(events)
	return events
}

// Salt keeps specs with identical commands but different settings distinct.
func (im Importer) writeGroupedHookSpecSalted(dstDir, target, event, matcher, salt string, entries []groupedHookEntry, extra map[string]any) (int, error) {
	return im.writeGroupedHookSpecWithPrefix(dstDir, target, event, matcher, "", salt, entries, extra)
}

func (im Importer) writeGroupedHookSpecWithPrefix(dstDir, target, event, matcher, prefix, salt string, entries []groupedHookEntry, extra map[string]any) (int, error) {
	var commands []string
	timeout := 0
	commandRegex := ""
	if native, ok := extra["x-"+target].(map[string]any); ok && target == "factory" {
		commandRegex, _ = native["commandRegex"].(string)
	}
	for _, h := range entries {
		command := groupedHookCommand(target, h.Type, h.Command)
		if command == "" || im.GuardScope().Local.dropsHookCommandFiltered(target, event, matcher, command, commandRegex) {
			continue
		}
		commands = append(commands, command)
		if h.Timeout != 0 && timeout == 0 {
			timeout = h.Timeout
		}
	}
	return im.writeGroupedHookCommands(dstDir, target, event, matcher, prefix, salt, commands, timeout, extra)
}

func groupedHookCommand(target, kind, command string) string {
	if kind != "" && kind != "command" {
		return ""
	}
	return adapters.StripHookTargetExport(command, target)
}

func (im Importer) writeGroupedHookCommands(dstDir, target, event, matcher, prefix, salt string, commands []string, timeout int, extra map[string]any) (int, error) {
	if len(commands) == 0 {
		return 0, nil
	}
	nameParts := commands
	if salt != "" {
		nameParts = append(slices.Clone(commands), salt)
	}
	name := prefix + HookSpecName(event, matcher, nameParts)
	doc := map[string]any{
		"name":    name,
		"event":   event,
		"matcher": matcher,
		"target":  target,
	}
	if len(commands) == 1 {
		doc["command"] = commands[0]
	} else {
		doc["command"] = commands
	}
	if timeout != 0 {
		doc["timeout"] = timeout
	}
	maps.Copy(doc, extra)
	if err := im.WriteHookSpecFile(dstDir, name, doc); err != nil {
		return 0, err
	}
	return 1, nil
}

func (im Importer) WriteHookSpecFile(dstDir, name string, doc map[string]any) error {
	if err := spec.ValidateName(spec.KindHook, name); err != nil {
		return fmt.Errorf("import hook: %w", err)
	}
	raw, err := marshalImportedHook(doc, im.SourceScope().Config)
	if err != nil {
		return fmt.Errorf("marshal hook %s: %w", name, err)
	}
	path := filepath.Join(dstDir, name+".yaml")
	if err := im.ImportWriteFile(path, raw, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// marshalImportedHook marshals an imported hook spec with on: and match:
// in place of event: and matcher: where the hooks-portable-events
// migration would rewrite it: the portable form gives every configured
// target the hook reaches the same native event and matcher. Elsewhere
// it keeps the native names. The keys stay where the native ones sort,
// so the file reads as import and migrate in a row would leave it.
func marshalImportedHook(doc map[string]any, cfg *config.Config) ([]byte, error) {
	raw, err := yaml.Marshal(doc)
	if err != nil || cfg == nil {
		return raw, err
	}
	h, err := spec.ParseYAMLBytes(spec.KindHook, raw)
	if err != nil {
		return raw, nil
	}
	form, reason := PortableFormOf(h, hookMigrationTargets(cfg, h))
	if reason != "" {
		return raw, nil
	}
	portable, err := textedit.RewriteTopLevelYAMLKeys(string(raw), form.Rewrites())
	if err != nil {
		return raw, nil
	}
	return []byte(portable), nil
}

// PortableHookForm is a native hook's event and matcher, with the on:
// and match: that give them back on every target the hook reaches.
type PortableHookForm struct {
	event, matcher string
	hasMatcher     bool
	on, match      string
}

// PortableFormOf returns the portable form of native hook h, which
// reaches targets, or why no portable form gives each of them the same
// event and matcher. The migration and import both apply it.
func PortableFormOf(h spec.Entry, targets []string) (PortableHookForm, string) {
	event, _ := h.Meta["event"].(string)
	rawMatcher, hasMatcher := h.Meta["matcher"]
	matcher, ok := rawMatcher.(string)
	if hasMatcher && !ok {
		return PortableHookForm{}, "matcher: is not a string"
	}
	if len(targets) == 0 {
		return PortableHookForm{}, "reaches no configured target that runs hooks"
	}
	on, match, blocker := spec.PortableHookForm(targets, event, matcher, hasMatcher)
	if blocker != "" {
		native := event
		if hasMatcher {
			native = fmt.Sprintf("%s with matcher %q", event, matcher)
		}
		return PortableHookForm{}, fmt.Sprintf("no portable form gives %s on %s", native, blocker) + widerEditNote(blocker, matcher)
	}
	return PortableHookForm{event: event, matcher: matcher, hasMatcher: hasMatcher, on: on, match: match}, ""
}

// Rewrites renames event: and matcher: to on: and match: in place.
func (f PortableHookForm) Rewrites() []textedit.YAMLKeyRewrite {
	out := []textedit.YAMLKeyRewrite{{Key: "event", NewKey: "on", Value: f.on}}
	if f.hasMatcher {
		out = append(out, textedit.YAMLKeyRewrite{Key: "matcher", NewKey: "match", Value: f.match})
	}
	return out
}

// Suggestion names the on: and match: that replace hook name's native
// event: and matcher:.
func (f PortableHookForm) Suggestion(name string) string {
	native, portable := yamlPair("event", f.event), yamlPair("on", f.on)
	if f.hasMatcher {
		native += " with " + yamlPair("matcher", f.matcher)
		portable += " with " + yamlPair("match", f.match)
	}
	return fmt.Sprintf("Hook %q: %s gives every target it reaches the same native hook as %s. Run `agnostic-ai migrate --only hooks` to rewrite it",
		name, portable, native)
}

func yamlPair(key, value string) string {
	if value == "" {
		value = `""`
	}
	return "`" + key + ": " + value + "`"
}

var portableHookTargets = adapters.TargetsSupportingKind()[spec.KindHook]

// hookMigrationTargets lists the configured targets h reaches that run
// hooks. An adapter outside the tree may run them, so it counts.
func hookMigrationTargets(cfg *config.Config, h spec.Entry) []string {
	var out []string
	for _, t := range cfg.Targets {
		if !h.EmitsTo(t) {
			continue
		}
		if _, inTree := adapters.Get(t); inTree {
			if _, runs := portableHookTargets[t]; !runs {
				continue
			}
		}
		out = append(out, t)
	}
	return out
}

// widerEditNote explains a matcher that names some of target's edit
// tools: match: edit would also run on the rest.
func widerEditNote(target, matcher string) string {
	edit, ok := spec.HookToolMatcher(target, "edit")
	if !ok || matcher == "" || matcher == edit {
		return ""
	}
	names := strings.Split(edit, "|")
	var extra []string
	for _, name := range strings.Split(matcher, "|") {
		if !slices.Contains(names, name) {
			return ""
		}
	}
	for _, name := range names {
		if !slices.Contains(strings.Split(matcher, "|"), name) {
			extra = append(extra, name)
		}
	}
	return "; match: edit there also covers " + strings.Join(extra, " and ")
}

// readEventKeyedHooks decodes a standalone hooks.json into its event
// map. Factory keys the file directly by event name, OpenHands accepts
// that and the Claude `{"hooks": {...}}` wrapper, so both shapes read
// here. A missing file returns nil.
func readEventKeyedHooks[T any](im Importer, path string) (map[string][]T, error) {
	data, found, err := im.ReadNativeJSONBytes(path, false)
	if err != nil || !found {
		return nil, err
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if wrapped, ok := top["hooks"]; ok && bytes.HasPrefix(bytes.TrimSpace(wrapped), []byte("{")) {
		data = wrapped
	}
	var byEvent map[string][]T
	if err := json.Unmarshal(data, &byEvent); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return byEvent, nil
}

// DropHookTargetEnv removes the target variable sync adds to a native
// hook's `env` map, and the map itself when nothing else is left, so an
// import does not copy it into the spec.
func DropHookTargetEnv(native map[string]any, target string) {
	env, ok := native["env"].(map[string]any)
	if !ok {
		return
	}
	if env = adapters.WithoutHookTarget(env, any(target)); env == nil {
		delete(native, "env")
		return
	}
	native["env"] = env
}
