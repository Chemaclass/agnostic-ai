package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/permrule"
	"github.com/chemaclass/agnostic-ai/internal/preview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// userImportPermissionsSpec is where import --scope user puts the
// permission rules it reads from the user settings file. It is the
// import's own file, so a later import adds the rules it lacks.
const userImportPermissionsSpec = "settings/" + importer.ClaudePermissionsSpec + ".yaml"

// userPermissionRules returns, per list, the rules the settings specs
// give target at user level, in the spelling the target reads: each
// spec's portable permissions, then its x-<target>.permissions, in spec
// order, each rule once.
func userPermissionRules(target string, settings []spec.Entry, mode string, notes *adapters.Notes) (map[string][]string, error) {
	out := map[string][]string{}
	for _, entry := range settings {
		if !entry.EmitsTo(target) {
			continue
		}
		if raw, present := entry.Meta["permissions"]; present {
			if _, err := userNativePermissionLists(entry.Path, "permissions", raw); err != nil {
				return nil, err
			}
		}
		var native map[string][]string
		if raw, present := entry.Meta["x-"+target]; present {
			hatch, ok := raw.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s: x-%s must be a mapping", entry.Path, target)
			}
			if raw, present := hatch["permissions"]; present {
				var err error
				native, err = userNativePermissionLists(entry.Path, "x-"+target+".permissions", raw)
				if err != nil {
					return nil, err
				}
			}
		}
		entry = entry.NativePermissionsFor(target)
		perms, _ := entry.Meta["permissions"].(map[string]any)
		for _, list := range spec.PermissionLists {
			for _, rule := range jsonvalue.StringSlice(perms[list]) {
				if rule == "" {
					continue
				}
				translated := adapters.TranslatePermissionCapability(target, list, rule, nil)
				if !translated.Supported {
					message := fmt.Sprintf("%s: %s: permissions.%s has no native rule", target, entry.Path, list)
					if mode == "error" {
						return nil, fmt.Errorf("%s", message)
					}
					if mode != "silent" {
						adapters.NoteSettingsFieldNoOp(target, "permissions."+list, 1, "capability has no native rule", notes)
					}
					continue
				}
				for _, value := range translated.Native {
					out[list] = permrule.AppendUnique(out[list], value)
				}
			}
			for _, value := range native[list] {
				if value != "" {
					out[list] = permrule.AppendUnique(out[list], value)
				}
			}
		}
	}
	return out, nil
}

func userNativePermissionLists(path, field string, raw any) (map[string][]string, error) {
	perms, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: %s must be a mapping", path, field)
	}
	out := map[string][]string{}
	for _, list := range spec.PermissionLists {
		value, present := perms[list]
		if !present {
			continue
		}
		if values, ok := value.([]string); ok {
			out[list] = values
			continue
		}
		values, ok := value.([]any)
		if !ok {
			return nil, fmt.Errorf("%s: %s.%s must be a list of rules", path, field, list)
		}
		for _, value := range values {
			rule, ok := value.(string)
			if !ok {
				return nil, fmt.Errorf("%s: %s.%s must contain only strings; quote rules that hold a colon followed by a space", path, field, list)
			}
			out[list] = append(out[list], rule)
		}
	}
	return out, nil
}

// userListMerge is the planned change to the rule lists of one
// user settings file.
type userListMerge struct {
	// data is the new content, nil when the lists need no change.
	data []byte
	// changes lists each rule added or removed, adopted each spec rule
	// the file already held.
	changes, adopted []string
	// owned is, per list, the rules sync owns after the write.
	owned map[string][]string
	// parents lists the objects above owned lists that sync created.
	parents []string
}

// mergeUserPermissionRules appends each wanted rule a list lacks,
// after the entries already there, and removes a rule an earlier sync
// recorded once the specs no longer name it. A rule sync never wrote
// stays where it is, so a rule the tool itself added survives. A rule
// already present is adopted, and sync owns it from then on.
func mergeUserPermissionRules(path string, data []byte, want, previous map[string][]string, parents jsonParents) (userListMerge, error) {
	return mergeUserStringLists(path, data, want, previous, spec.PermissionLists, "permissions.", parents)
}

func mergeUserStringLists(path string, data []byte, want, previous map[string][]string, lists []string, prefix string, parents jsonParents) (userListMerge, error) {
	m := userListMerge{owned: map[string][]string{}}
	values, err := settingsValues(path, "json", data)
	if err != nil {
		return m, err
	}
	created := map[string]bool{}
	for _, parent := range parents.created {
		created[parent] = true
	}
	for _, list := range lists {
		for _, parent := range jsonParentKeys(prefix + list) {
			if _, present := settingsLookup(values, parent, "json"); !present && len(want[list]) > 0 {
				created[parent] = true
			}
		}
	}
	out := data
	if len(bytes.TrimSpace(out)) == 0 {
		out = []byte("{}\n")
	}
	changed := false
	for _, list := range lists {
		key := prefix + list
		if len(want[list]) == 0 && len(previous[list]) == 0 {
			continue
		}
		var native []any
		if raw, present := settingsLookup(values, key, "json"); present {
			items, ok := raw.([]any)
			if !ok {
				return m, fmt.Errorf("%s: %s is not a list of rules; fix it by hand, then sync", path, key)
			}
			native = items
		}
		holds := func(rule string) bool {
			return slices.ContainsFunc(native, func(item any) bool { return item == rule })
		}
		next := make([]any, 0, len(native))
		edited := false
		for _, item := range native {
			if rule, ok := item.(string); ok && slices.Contains(previous[list], rule) && !slices.Contains(want[list], rule) {
				m.changes = append(m.changes, fmt.Sprintf("remove %s from %s", userPermissionPreview(key, rule), key))
				edited = true
				continue
			}
			next = append(next, item)
		}
		for _, rule := range want[list] {
			if holds(rule) {
				if !slices.Contains(previous[list], rule) {
					m.adopted = append(m.adopted, key+" "+userPermissionPreview(key, rule))
				}
				continue
			}
			m.changes = append(m.changes, fmt.Sprintf("add %s to %s", userPermissionPreview(key, rule), key))
			next = append(next, rule)
			edited = true
		}
		if len(want[list]) > 0 {
			m.owned[list] = slices.Clone(want[list])
		}
		if !edited {
			continue
		}
		changed = true
		// Remove the empty parent objects sync created along with the
		// emptied list.
		if len(next) == 0 {
			keep := map[string]string{}
			for _, parent := range jsonParentKeys(key) {
				if !created[parent] {
					keep[parent] = ""
				}
			}
			out, err = editJSONRootKeeping(path, out, "", nil, nil, []string{key}, keep)
		} else {
			out, err = editJSONArray(path, out, key, next)
		}
		if err != nil {
			return m, err
		}
	}
	if changed {
		m.data = out
	}
	for list := range m.owned {
		for _, parent := range jsonParentKeys(prefix + list) {
			if created[parent] && !slices.Contains(m.parents, parent) {
				m.parents = append(m.parents, parent)
			}
		}
	}
	slices.Sort(m.parents)
	if len(m.owned) == 0 {
		m.owned = nil
	}
	return m, nil
}

func userPermissionPreview(key, rule string) string {
	if preview.CredentialInRule(rule) {
		return "\"<redacted>\""
	}
	return settingsValueText(key, rule)
}

// stageUserPermissions writes the permission rules of the Claude Code
// user settings file into one settings spec. A rule a home spec already
// gives Claude is left out, and so is one the ownership state records
// as written by sync: either would come back as a second copy. A rule
// holding a credential stays in the user file, with a warning, since
// the home is meant to be committed. Only ~/.claude/settings.json is
// read, never managed or project settings.
func stageUserPermissions(home, stage string, targets []string, have []spec.Entry, state userState, warn io.Writer) error {
	const target = "claude"
	g := userTargets[target]
	if !slices.Contains(targets, target) || !g.settings.permissionLists {
		return nil
	}
	path := g.path(home, g.settings.path)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	values, err := settingsValues(path, g.settings.format, data)
	if err != nil {
		return err
	}
	provided, err := userPermissionRules(target, have, "silent", adapters.DiscardNotes)
	if err != nil {
		return err
	}
	var recorded map[string][]string
	if samePath(state.SettingsPaths[target], path) {
		recorded = state.PermissionRules[target]
	}
	var native map[string][]string
	if raw, present := values["permissions"]; present {
		native, err = userNativePermissionLists(path, "permissions", raw)
		if err != nil {
			return err
		}
	}
	lists := map[string][]string{}
	for _, list := range spec.PermissionLists {
		for _, rule := range native[list] {
			if rule == "" || slices.Contains(provided[list], rule) || slices.Contains(recorded[list], rule) {
				continue
			}
			if preview.CredentialInRule(rule) {
				if _, err := fmt.Fprintf(warn, "warning: %s: left out a permissions.%s rule in %s: it holds a credential or cannot be checked safely; add it under local/settings by hand\n", target, list, path); err != nil {
					return fmt.Errorf("write import warning: %w", err)
				}
				continue
			}
			lists[list] = permrule.AppendUnique(lists[list], rule)
		}
	}
	im := importer.Importer{Files: cliImportFiles()}
	_, err = im.WritePermissionsSpec(filepath.Join(stage, "settings"), importer.ClaudePermissionsSpec, lists)
	return err
}

// appendPermissionsSpec adds to an existing permissions spec each rule
// of the staged one it lacks, after the rules already there, and keeps
// everything else in it. It returns the new content and how many rules
// it added.
func appendPermissionsSpec(path string, existing, staged []byte) ([]byte, int, error) {
	var add struct {
		Permissions map[string][]string `yaml:"permissions"`
	}
	if err := yaml.Unmarshal(staged, &add); err != nil {
		return nil, 0, fmt.Errorf("parse staged %s: %w", path, err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(existing, &doc); err != nil {
		return nil, 0, fmt.Errorf("parse %s: %w", path, err)
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	root := doc.Content[0]
	if doc.Kind != yaml.DocumentNode || root.Kind != yaml.MappingNode {
		return nil, 0, fmt.Errorf("%s: expected a mapping; add the rules by hand", path)
	}
	perms, err := yamlMappingChild(path, root, "permissions", yaml.MappingNode)
	if err != nil {
		return nil, 0, err
	}
	added := 0
	for _, list := range spec.PermissionLists {
		if len(add.Permissions[list]) == 0 {
			continue
		}
		rules, err := yamlMappingChild(path, perms, list, yaml.SequenceNode)
		if err != nil {
			return nil, 0, err
		}
		for _, rule := range add.Permissions[list] {
			if slices.ContainsFunc(rules.Content, func(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.Value == rule }) {
				continue
			}
			rules.Content = append(rules.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: rule})
			added++
		}
	}
	if added == 0 {
		return existing, 0, nil
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(yamlIndentOf(existing))
	if err := enc.Encode(&doc); err != nil {
		return nil, 0, fmt.Errorf("marshal %s: %w", path, err)
	}
	if err := enc.Close(); err != nil {
		return nil, 0, fmt.Errorf("marshal %s: %w", path, err)
	}
	return buf.Bytes(), added, nil
}

// yamlMappingChild returns the value under key in mapping, adding an
// empty one of kind when the key is missing or null.
func yamlMappingChild(path string, mapping *yaml.Node, key string, kind yaml.Kind) (*yaml.Node, error) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value != key {
			continue
		}
		value := mapping.Content[i+1]
		if value.Tag == "!!null" {
			*value = yaml.Node{Kind: kind}
		}
		if value.Kind != kind {
			return nil, fmt.Errorf("%s: %s has an unexpected shape; add the rules by hand", path, key)
		}
		// A flow list such as [Read] grows one line per rule instead.
		value.Style = 0
		return value, nil
	}
	value := &yaml.Node{Kind: kind}
	mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
	return value, nil
}

// yamlIndentOf is the indent width the first indented line of data
// uses, or the width yaml.Marshal writes.
func yamlIndentOf(data []byte) int {
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if n := len(line) - len(trimmed); n > 0 && trimmed != "" && !strings.HasPrefix(trimmed, "- ") {
			return n
		}
	}
	return 4
}

// withUserPermissionRules applies the rule list merge on top of the
// key merge m of the same file, starting from m's content, then base,
// then the disk. It returns the combined merge and the rules sync owns.
func withUserPermissionRules(path string, m userSettingsMerge, base []byte, want, previous map[string][]string, parents jsonParents) (userSettingsMerge, map[string][]string, error) {
	if len(want) == 0 && len(previous) == 0 {
		return m, nil, nil
	}
	data := m.data
	if data == nil {
		data = base
	}
	if data == nil {
		read, err := os.ReadFile(path)
		switch {
		case os.IsNotExist(err):
			if len(want) == 0 {
				return m, nil, nil
			}
		case err != nil:
			return m, nil, fmt.Errorf("read %s: %w", path, err)
		}
		data = read
	}
	parents.created = joinParents(parents.created, m.parents)
	rules, err := mergeUserPermissionRules(path, data, want, previous, parents)
	if err != nil {
		return m, nil, err
	}
	m.parents = joinParents(m.parents, rules.parents)
	if rules.data != nil {
		m.data = rules.data
	}
	m.changes = append(m.changes, rules.changes...)
	m.adopted = append(m.adopted, rules.adopted...)
	return m, rules.owned, nil
}
