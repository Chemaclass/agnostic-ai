package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

const flatJSONFormat = "json-flat"

// userSettingsFile maps portable fields onto native user settings keys.
type userSettingsFile struct {
	// path is the user settings file, in the userTargets path form.
	path                   string
	linuxPath, windowsPath string
	// resolve replaces path for a file whose folder follows the tool's own
	// variables rather than the target's root.
	resolve func(home string, getenv func(string) string) string
	// absEnv are the variables resolve reads, each of which must be an
	// absolute path when set.
	absEnv []string
	// toolOwned marks a file the tool rewrites itself: sync reads it only
	// when it has a key to write or remove there.
	toolOwned bool
	private   bool
	// json-flat treats dotted names as literal root keys.
	format string
	// Empty native keys have no mapping.
	model, effort  string
	permissionMode string
	// permissionLists marks a file whose permissions.allow, ask, and
	// deny lists sync merges rule by rule from the settings specs.
	permissionLists bool
	itemLists       []string
	retention       string
	voice           *userVoiceKeys
	effortLevel     func() []string
	// effortGap names the models a written effort key does not reach.
	effortGap userSurfaceGap
	// reserved are keys an x-<target> block may not set: surfaces sync
	// owns another way, or ones that need their own design.
	reserved      map[string]string
	allowed       map[string]string
	allowedReason string
	// ignored names the key a written dotted key sits at or under when
	// the target ignores it in user settings, with the reason.
	ignored func(key string) (field, reason string, ok bool)
}

type userSurfaceGap struct{ surface, reason string }

// accepts reports whether the effort key takes value. A nil level list
// accepts any string.
func (f userSettingsFile) accepts(value any) bool {
	level, ok := value.(string)
	if !ok || level == "" || f.effort == "" {
		return false
	}
	if f.effortLevel == nil {
		return true
	}
	levels := f.effortLevel()
	return levels == nil || slices.Contains(levels, level)
}

func (f userSettingsFile) levelsText() string {
	if f.effortLevel == nil {
		return "a string"
	}
	if levels := f.effortLevel(); levels != nil {
		return strings.Join(levels, ", ")
	}
	return "a string"
}

// userSetting is one native key sync writes, with the spec field and
// file it comes from, for messages.
type userSetting struct {
	target, key, field, source string
	value                      any
}

// userSettingsFor resolves the settings specs for target into the
// native keys its user settings file takes, from the specs that emit to
// target. Unsupported fields raise a coverage note.
func userSettingsFor(target string, g userTarget, settings []spec.Entry, notes *adapters.Notes) []userSetting {
	f := g.settings
	settings = slices.DeleteFunc(slices.Clone(settings), func(entry spec.Entry) bool { return !entry.EmitsTo(target) })
	models, efforts, custom, protected := 0, 0, 0, 0
	for _, entry := range settings {
		if _, ok := entry.Meta["protected"]; ok {
			protected++
		}
		one := []spec.Entry{entry}
		if adapters.DiscardNotes.SettingsModel(one, target) != "" {
			models++
		}
		if adapters.SettingsEffort(one, target) != nil {
			efforts++
		}
		if _, ok := entry.Meta["x-"+target]; ok {
			custom++
		}
	}
	adapters.NoteSettingsFieldNoOp(target, "protected", protected, "protected paths are relative to a project, so sync --scope user does not write them", notes)
	permissions := userPermissionSettings(target, f, settings, notes)
	personal := append(userRetentionSetting(target, f, settings, notes), userVoiceSetting(target, f, settings, notes)...)
	if f.path == "" {
		const reason = "sync --scope user does not write this target's user settings yet"
		adapters.NoteSettingsFieldNoOp(target, "model", models, reason, notes)
		adapters.NoteSettingsFieldNoOp(target, "effort", efforts, reason, notes)
		adapters.NoteSettingsFieldNoOp(target, "x-"+target, custom, reason, notes)
		return nil
	}
	out := append(slices.Clip(permissions), personal...)
	if model := notes.SettingsModel(settings, target); model != "" {
		if f.model == "" {
			adapters.NoteSettingsFieldNoOp(target, "model", models, cmp.Or(f.allowedReason, "its user settings file has no default model key"), notes)
		} else {
			out = append(out, userSetting{target: target, key: f.model, value: model, field: "model", source: lastSettingsSource(settings, "model", target)})
		}
	}
	if effort := adapters.SettingsEffort(settings, target); effort != nil {
		switch {
		case f.effort == "":
			adapters.NoteSettingsFieldNoOp(target, "effort", efforts, cmp.Or(f.allowedReason, "its user settings file has no default effort key"), notes)
		case f.accepts(effort):
			out = append(out, userSetting{target: target, key: f.effort, value: effort, field: "effort", source: lastSettingsSource(settings, "effort", target)})
			if f.effortGap.surface != "" {
				adapters.NoteSettingsSurfaceGap(target, efforts, f.effortGap.surface, f.effortGap.reason, notes)
			}
		default:
			adapters.NoteSettingsFieldNoOp(target, "effort", 1, fmt.Sprintf("%s does not accept %v; it takes %s", f.effort, effort, f.levelsText()), notes)
		}
	}
	passthrough := customUserSettings(target, f, settings, notes)
	noteIgnoredUserSettings(target, f, passthrough, notes)
	// An x-<target> key wins over the portable field it shares a key
	// with, or sits above or below.
	jsonSettings := f.format == "json" || f.format == flatJSONFormat
	checked := map[string]bool{}
	out = slices.DeleteFunc(out, func(s userSetting) bool {
		i := slices.IndexFunc(passthrough, func(c userSetting) bool {
			return settingsKeysOverlap(c.key, s.key, f.format)
		})
		if i < 0 {
			return false
		}
		if jsonSettings {
			key, managed, custom := userSettingsOverlapShape(s, passthrough[i])
			if !checked[key] {
				checked[key] = true
				// Reuse the project merge's shape note.
				notes.MergeSettingsCustomValue(target, key, managed, custom)
			}
		}
		return true
	})
	return append(out, passthrough...)
}

// userSettingsOverlapShape compares overlapping keys at their common path.
// A flattened child key represents an object at the parent's path.
func userSettingsOverlapShape(managed, custom userSetting) (string, any, any) {
	switch {
	case managed.key == custom.key:
		return managed.key, managed.value, custom.value
	case strings.HasPrefix(custom.key, managed.key+"."):
		return managed.key, managed.value, map[string]any{}
	default:
		return custom.key, map[string]any{}, custom.value
	}
}

// noteIgnoredUserSettings keeps each key the target ignores in user
// settings and names it in a note, counting the specs it comes from.
func noteIgnoredUserSettings(target string, f userSettingsFile, written []userSetting, notes *adapters.Notes) {
	if f.ignored == nil {
		return
	}
	sources := map[string]map[string]bool{}
	reasons := map[string]string{}
	for _, s := range written {
		field, reason, ok := f.ignored(s.key)
		if !ok {
			continue
		}
		if sources[field] == nil {
			sources[field] = map[string]bool{}
		}
		sources[field][s.source] = true
		reasons[field] = reason
	}
	for _, field := range slices.Sorted(maps.Keys(sources)) {
		adapters.NoteSettingsFieldNoOp(target, "x-"+target+"."+field, len(sources[field]), reasons[field], notes)
	}
}

func acceptsUserPermissionMode(value any) bool {
	mode, ok := value.(string)
	return ok && slices.Contains(spec.PermissionModes, mode)
}

func userPermissionSettings(target string, f userSettingsFile, settings []spec.Entry, notes *adapters.Notes) []userSetting {
	var mode userSetting
	present := false
	for _, entry := range settings {
		if !entry.EmitsTo(target) {
			continue
		}
		permissions, ok := entry.Meta["permissions"].(map[string]any)
		if !ok {
			if _, exists := entry.Meta["permissions"]; exists {
				adapters.NoteSettingsFieldNoOp(target, "permissions", 1, "sync --scope user takes a permissions mapping", notes)
			}
			continue
		}
		for _, key := range slices.Sorted(maps.Keys(permissions)) {
			field := "permissions." + key
			if f.permissionLists && slices.Contains(spec.PermissionLists, key) {
				// mergeUserPermissionRules writes the rule lists.
				continue
			}
			if key != "default-mode" || f.permissionMode == "" {
				adapters.NoteSettingsFieldNoOp(target, field, 1, "sync --scope user has no user-level mapping for this permission field", notes)
				continue
			}
			present = true
			mode = userSetting{target: target, key: f.permissionMode, field: field, source: entry.Path, value: permissions[key]}
		}
	}
	if !present {
		return nil
	}
	if !acceptsUserPermissionMode(mode.value) {
		adapters.NoteSettingsFieldNoOp(target, mode.field, 1, fmt.Sprintf("%s does not accept %v; it takes %s", mode.key, mode.value, strings.Join(spec.PermissionModes, ", ")), notes)
		return nil
	}
	return []userSetting{mode}
}

// customUserSettings flattens each spec's x-<target> block into native
// keys, later specs winning key by key and a null removing a key an
// earlier spec set. A JSON object merges field by field, as project
// sync merges x-<target> blocks; TOML takes scalars and arrays only.
func settingsKeysOverlap(a, b, format string) bool {
	if format == flatJSONFormat {
		return a == b
	}
	return a == b || strings.HasPrefix(a, b+".") || strings.HasPrefix(b, a+".")
}

func customUserSettings(target string, f userSettingsFile, settings []spec.Entry, notes *adapters.Notes) []userSetting {
	byKey := map[string]userSetting{}
	for _, entry := range settings {
		block, _ := entry.Meta["x-"+target].(map[string]any)
		flat, dotted := flattenSettings(block, f.format)
		for _, key := range dotted {
			adapters.NoteSettingsFieldNoOp(target, "x-"+target+"."+key, 1, "a key with a dot in its name cannot be told from a nested key here", notes)
		}
		for _, key := range slices.Sorted(maps.Keys(flat)) {
			value := flat[key]
			if f.allowed != nil && f.allowed[key] == "" {
				reason := f.allowedReason
				if reason == "" {
					reason = "sync --scope user owns only default_model, default_plan_mode and telemetry; use an explicit profile for native tables"
				}
				adapters.NoteSettingsFieldNoOp(target, "x-"+target+"."+key, 1, reason, notes)
				continue
			}
			if value != nil && f.allowed[key] == "string" {
				if text, ok := value.(string); !ok || strings.TrimSpace(text) == "" {
					adapters.NoteSettingsFieldNoOp(target, "x-"+target+"."+key, 1, "native field requires a nonempty string", notes)
					continue
				}
			}
			if choices, ok := strings.CutPrefix(f.allowed[key], "enum:"); ok && value != nil {
				if text, _ := value.(string); !slices.Contains(strings.Split(choices, "|"), text) {
					adapters.NoteSettingsFieldNoOp(target, "x-"+target+"."+key, 1, "native field takes one of "+strings.ReplaceAll(choices, "|", ", "), notes)
					continue
				}
			}
			if value != nil && f.allowed[key] == "bool" {
				if _, ok := value.(bool); !ok {
					adapters.NoteSettingsFieldNoOp(target, "x-"+target+"."+key, 1, "native field requires a boolean", notes)
					continue
				}
			}
			if value != nil && f.voice != nil && key == f.voice.language && f.voice.languageValid != nil {
				language, ok := value.(string)
				if !ok || !f.voice.languageValid(language) {
					adapters.NoteSettingsFieldNoOp(target, "x-"+target+"."+key, 1, f.voice.notes["language"], notes)
					continue
				}
			}
			if list, ok := strings.CutPrefix(key, "permissions."); ok && f.permissionLists && slices.Contains(spec.PermissionLists, list) {
				// The rule lists merge rule by rule with the portable ones.
				continue
			}
			reservedKey := key
			if f.format != flatJSONFormat {
				reservedKey = strings.SplitN(key, ".", 2)[0]
			}
			if reason, ok := f.reserved[reservedKey]; ok {
				adapters.NoteSettingsFieldNoOp(target, "x-"+target+"."+key, 1, reason, notes)
				continue
			}
			// A later key replaces what an earlier one set at, under, or
			// above it, so a null or a new shape wins whole.
			for other := range byKey {
				if settingsKeysOverlap(other, key, f.format) {
					delete(byKey, other)
				}
			}
			if value == nil {
				continue
			}
			if f.format == "toml" {
				if _, err := textedit.TOMLValueText(value); err != nil {
					adapters.NoteSettingsFieldNoOp(target, "x-"+target+"."+key, 1, "sync --scope user writes top-level scalars and arrays of config.toml, not tables", notes)
					continue
				}
			}
			byKey[key] = userSetting{target: target, key: key, value: value, field: "x-" + target + "." + key, source: entry.Path}
		}
	}
	out := make([]userSetting, 0, len(byKey))
	for _, key := range slices.Sorted(maps.Keys(byKey)) {
		out = append(out, byKey[key])
	}
	return out
}

// flattenSettings turns nested JSON objects into dotted keys, so each
// leaf is owned on its own and the user's sibling keys stay. TOML keys
// stay whole. A key with a dot in its own name is returned apart, since
// a dotted path could not tell it from a nested one.
func flattenSettings(block map[string]any, format string) (map[string]any, []string) {
	out := map[string]any{}
	var dotted []string
	var walk func(prefix string, m map[string]any)
	walk = func(prefix string, m map[string]any) {
		for key, value := range m {
			path := prefix + key
			if strings.Contains(key, ".") && format != flatJSONFormat {
				dotted = append(dotted, path)
				continue
			}
			if nested, ok := value.(map[string]any); ok && (format == "json" || nestedTOMLFormat(format)) && len(nested) > 0 {
				walk(path+".", nested)
				continue
			}
			out[path] = value
		}
	}
	walk("", block)
	slices.Sort(dotted)
	return out, dotted
}

// lastSettingsSource names the spec file the winning value of field
// comes from.
func lastSettingsSource(settings []spec.Entry, field, target string) string {
	var source string
	for _, entry := range settings {
		one := []spec.Entry{entry}
		if (field == "model" && adapters.DiscardNotes.SettingsModel(one, target) != "") ||
			(field == "effort" && adapters.SettingsEffort(one, target) != nil) {
			source = entry.Path
		}
	}
	return source
}

// userSettingsMerge is the planned change to one user settings file.
type userSettingsMerge struct {
	// data is the new content, nil when the file needs no change.
	data []byte
	// changes lists each key the write sets or removes.
	changes []string
	// adopted lists keys that already held the value sync writes.
	adopted []string
	// conflicts lists keys set outside agnostic-ai to another value;
	// data overwrites them, which only --backup allows.
	conflicts []string
	// owned is the value per key sync owns after the write.
	owned map[string]any
	// parents lists the JSON objects above owned keys that sync created.
	parents []string
	// userMaps is the MCP server map the user wrote, as recorded in
	// userState.MCPUserMaps.
	userMaps map[string]string
}

// jsonParents is what sync knows about the objects above the JSON keys
// it owns. Without it, removal takes away every parent it leaves empty.
type jsonParents struct {
	// created lists the parents sync added; removal keeps the others.
	created []string
	// keep is the text to restore per parent removal leaves empty.
	keep map[string]string
}

// mergeUserSettings sets the managed keys in a user settings file and
// removes the ones an earlier sync wrote that the specs no longer set,
// leaving every other key and line as it is. base is the content to
// start from; nil reads path.
func mergeUserSettings(path, format string, base []byte, want []userSetting, previous map[string]any) (userSettingsMerge, error) {
	return mergeUserSettingsKeeping(path, format, base, want, previous, nil)
}

type userSettingsComparison struct {
	current map[string]any
	equal   func(any, any) bool
}

func mergeUserSettingsKeeping(path, format string, base []byte, want []userSetting, previous map[string]any, parents *jsonParents, comparison ...userSettingsComparison) (userSettingsMerge, error) {
	data := base
	absent := false
	if data == nil {
		read, err := os.ReadFile(path)
		switch {
		case os.IsNotExist(err):
			absent = true
		case err != nil:
			return userSettingsMerge{}, fmt.Errorf("read %s: %w", path, err)
		}
		data = read
	}
	if absent && len(want) == 0 {
		return userSettingsMerge{}, nil
	}
	var current map[string]any
	var err error
	equal := jsonvalue.SameSetting
	if len(comparison) > 0 {
		current, equal = comparison[0].current, comparison[0].equal
	} else {
		current, err = settingsValues(path, format, data)
		if err != nil {
			return userSettingsMerge{}, err
		}
	}
	m := userSettingsMerge{owned: map[string]any{}}
	containerKey := settingsTableContainer(format)
	if containerKey != "" {
		if value, ok := previous[containerKey]; ok {
			m.owned[containerKey] = value
		}
	}
	set := map[string]any{}
	var remove []string
	wanted := map[string]bool{}
	for _, s := range want {
		wanted[s.key] = true
		have, present := settingsLookup(current, s.key, format)
		recorded, owned := previous[s.key]
		switch {
		case !present:
			m.changes = append(m.changes, fmt.Sprintf("set %s = %s", s.key, settingsValueText(s.key, s.value)))
			set[s.key] = s.value
		case equal(have, s.value):
			if !owned || !equal(recorded, s.value) {
				m.adopted = append(m.adopted, s.key)
			}
		case owned && equal(have, recorded):
			m.changes = append(m.changes, fmt.Sprintf("set %s = %s", s.key, settingsValueText(s.key, s.value)))
			set[s.key] = s.value
		default:
			m.changes = append(m.changes, fmt.Sprintf("overwrite %s = %s with %s", s.key, settingsValueText(s.key, have), settingsValueText(s.key, s.value)))
			m.conflicts = append(m.conflicts, fmt.Sprintf("%s is %s, set outside agnostic-ai, and sync writes %s; to keep it, %s in %s",
				s.key, settingsValueText(s.key, have), settingsValueText(s.key, s.value), settingsKeepHint(s, have), s.source))
			set[s.key] = s.value
		}
		m.owned[s.key] = s.value
	}
	for _, key := range slices.Sorted(maps.Keys(previous)) {
		if key == grokModelsContainer || key == tomlTablesContainer {
			continue
		}
		if wanted[key] {
			continue
		}
		if object, ok := previous[key].(map[string]any); ok && len(object) == 0 && format != flatJSONFormat {
			if slices.ContainsFunc(want, func(setting userSetting) bool { return strings.HasPrefix(setting.key, key+".") }) {
				continue
			}
		}
		// A value changed since sync wrote it is the user's now.
		if have, ok := settingsLookup(current, key, format); ok && equal(have, previous[key]) {
			m.changes = append(m.changes, "remove "+key)
			remove = append(remove, key)
		}
	}
	if containerKey != "" {
		if !settingsOwnsTable(m.owned, format) {
			delete(m.owned, containerKey)
		}
	}
	var keep map[string]string
	if parents != nil && format == "json" {
		keep = maps.Clone(parents.keep)
		m.parents, keep = settingsParents(*parents, current, set, remove, m.owned, keep)
	}
	if len(set) == 0 && len(remove) == 0 {
		return m, nil
	}
	order := make([]string, 0, len(set))
	for _, s := range want {
		if _, ok := set[s.key]; ok {
			order = append(order, s.key)
		}
	}
	if nestedTOMLFormat(format) {
		var container any
		edit := editGrokTOML
		if format == tableTOMLFormat {
			edit = editSettingsTOMLTables
		}
		m.data, container, err = edit(path, data, order, set, remove, previous)
		if container != nil {
			if settingsOwnsTable(m.owned, format) {
				m.owned[containerKey] = container
			}
		}
		if err != nil {
			return m, err
		}
		if _, err := toml.Decode(string(m.data), new(map[string]any)); err != nil {
			return m, fmt.Errorf("parse %s after settings table edit: %w", path, err)
		}
		return m, nil
	}
	if format == "toml" {
		if m.data, err = textedit.EditTOMLRoot(path, data, order, set, remove); err != nil {
			return m, err
		}
		// A root key that is also a table name, such as features against
		// [features], would define the key twice and break the file.
		if _, err := toml.Decode(string(m.data), new(map[string]any)); err != nil {
			return m, fmt.Errorf("%s: writing %s would make it invalid TOML; drop the key from the spec or the table from the file: %w", path, strings.Join(order, ", "), err)
		}
		return m, nil
	}
	m.data, err = editJSONRootKeeping(path, data, "", order, set, remove, keep, format == flatJSONFormat)
	return m, err
}

// settingsParents works out which parents of the owned keys sync
// created, adding the ones setting a key creates now, and marks in keep
// every parent of a removed key that the user wrote.
func settingsParents(parents jsonParents, current, set map[string]any, remove []string, owned map[string]any, keep map[string]string) ([]string, map[string]string) {
	created := map[string]bool{}
	for _, parent := range parents.created {
		created[parent] = true
	}
	for key, value := range set {
		if object, ok := value.(map[string]any); ok && len(object) == 0 {
			if _, present := settingsLookup(current, key, "json"); !present {
				created[key] = true
			}
		}
		for _, parent := range jsonParentKeys(key) {
			if _, present := settingsLookup(current, parent, "json"); !present {
				created[parent] = true
			}
		}
	}
	for _, key := range remove {
		for _, parent := range jsonParentKeys(key) {
			if _, present := keep[parent]; !present && !created[parent] {
				if keep == nil {
					keep = map[string]string{}
				}
				keep[parent] = ""
			}
		}
	}
	var out []string
	for key := range owned {
		if created[key] && !slices.Contains(out, key) {
			out = append(out, key)
		}
		for _, parent := range jsonParentKeys(key) {
			if created[parent] && !slices.Contains(out, parent) {
				out = append(out, parent)
			}
		}
	}
	slices.Sort(out)
	return out, keep
}

// joinParents is the sorted union of two parent lists.
func joinParents(a, b []string) []string {
	out := slices.Concat(a, b)
	slices.Sort(out)
	return slices.Compact(out)
}

// jsonParentKeys lists the dotted paths of the objects above key.
func jsonParentKeys(key string) []string {
	parts := strings.Split(key, ".")
	out := make([]string, 0, len(parts)-1)
	for i := 1; i < len(parts); i++ {
		out = append(out, strings.Join(parts[:i], "."))
	}
	return out
}

// settingsLookup reads key from decoded settings: a dotted path into
// nested objects for JSON, the key itself for TOML.
func settingsLookup(values map[string]any, key, format string) (any, bool) {
	if format == "toml" || format == flatJSONFormat {
		v, ok := values[key]
		return v, ok
	}
	var current any = values
	for _, part := range strings.Split(key, ".") {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		if current, ok = object[part]; !ok {
			return nil, false
		}
	}
	return current, true
}

// settingsKeepHint is the spec edit that keeps have as the value.
func settingsKeepHint(s userSetting, have any) string {
	if strings.HasPrefix(s.field, "x-") || s.field == "permissions.default-mode" {
		return fmt.Sprintf("set %s to %s", s.field, settingsValueText(s.key, have))
	}
	if strings.HasPrefix(s.field, voiceField+".") {
		return fmt.Sprintf("set x-%s.%s to %s", s.target, s.key, settingsValueText(s.key, have))
	}
	return fmt.Sprintf("put %s: %s under %s", s.target, settingsValueText(s.key, have), s.field)
}

func settingsValueText(key string, v any) string {
	parts := strings.Split(key, ".")
	value := v
	for _, part := range slices.Backward(parts) {
		value = map[string]any{part: value}
	}
	data, err := json.Marshal(value)
	if err != nil {
		return "[preview withheld]"
	}
	shown := preview.Display("settings.json", string(data))
	if !shown.Hidden {
		return jsonValueText(v, "", "")
	}
	if shown.Withheld {
		return strings.TrimSpace(shown.Text)
	}
	decoder := json.NewDecoder(strings.NewReader(shown.Text))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return "[preview withheld]"
	}
	for _, part := range parts {
		object, ok := value.(map[string]any)
		if !ok {
			return "[preview withheld]"
		}
		value, ok = object[part]
		if !ok {
			return "[preview withheld]"
		}
	}
	return jsonValueText(value, "", "")
}

// settingsValues decodes the top-level keys of a user settings file.
func settingsValues(path, format string, data []byte) (map[string]any, error) {
	out := map[string]any{}
	if len(strings.TrimSpace(string(data))) == 0 {
		return out, nil
	}
	if format == "toml" || nestedTOMLFormat(format) {
		if _, err := toml.Decode(string(data), &out); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		return out, nil
	}
	stripped, _ := adapters.StripJSONC(data)
	if err := json.Unmarshal(stripped, &out); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return out, nil
}

// lintUserSettings reports invalid values that user-level sync would drop with a note.
func lintUserSettings(settings []spec.Entry, targets []string) []validationIssue {
	var out []validationIssue
	for _, entry := range settings {
		for _, target := range slices.Sorted(slices.Values(targets)) {
			f := userTargets[target].settings
			permissions, _ := entry.Meta["permissions"].(map[string]any)
			if mode, present := permissions["default-mode"]; present && entry.EmitsTo(target) && f.permissionMode != "" && !acceptsUserPermissionMode(mode) {
				out = append(out, validationIssue{Path: entry.Path, Field: "permissions.default-mode", Message: fmt.Sprintf("%s: %s does not accept permissions.default-mode %v; it takes %s", target, f.permissionMode, mode, strings.Join(spec.PermissionModes, ", "))})
			}
			if f.path == "" || f.effort == "" || !entry.EmitsTo(target) {
				continue
			}
			effort := adapters.SettingsEffort([]spec.Entry{entry}, target)
			if effort == nil || f.accepts(effort) {
				continue
			}
			out = append(out, validationIssue{
				Path:    entry.Path,
				Field:   "effort",
				Message: fmt.Sprintf("%s: %s does not accept effort %v; it takes %s", target, f.effort, effort, f.levelsText()),
			})
		}
	}
	return out
}

// lintUserSettingsFindings reports the same values as lint findings
// (LINT014, error).
func lintUserSettingsFindings(settings []spec.Entry, targets []string) []lintFinding {
	var out []lintFinding
	for _, issue := range lintUserSettings(settings, targets) {
		out = append(out, lintFinding{Code: "LINT014", Severity: lintError, Path: issue.Path, Message: issue.Message})
	}
	return out
}

func (f userSettingsFile) fileMode() fs.FileMode {
	if f.private {
		return 0600
	}
	return 0644
}
