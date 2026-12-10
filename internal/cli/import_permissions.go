package cli

import (
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// devinScopeToPortable reverses the vocabulary the windsurf adapter
// emits. Devin's `Exec` is a prefix matcher with no exact-command form,
// so it reads back as Claude's prefix spelling `Bash(x:*)` rather than
// the exact `Bash(x)`, which would narrow a rule the project already
// applies more widely.
var devinScopeToPortable = map[string]func(string) string{
	"Read":  func(arg string) string { return "Read(" + arg + ")" },
	"Write": func(arg string) string { return "Write(" + arg + ")" },
	"Fetch": func(arg string) string { return "WebFetch(" + arg + ")" },
	"Exec":  func(arg string) string { return "Bash(" + arg + ":*)" },
}

// devinBareTool reverses the bare tool names Devin's `permissions`
// lists accept. `write` covers both portable Write and Edit on the way
// out, so the import picks Write: it is the wider of the two and
// re-emitting it produces the same Devin rule.
//
// `web_search` joined the accepted names in CLI v3000.10.21
// (2026-09-10) and mirrors the emitter's map in the windsurf adapter
// (#951). `webfetch` is absent from both on purpose: no page about
// `permissions` names it.
var devinBareTool = map[string]string{
	"read": "Read", "edit": "Edit", "grep": "Grep",
	"glob": "Glob", "exec": "Bash", "web_search": "WebSearch",
}

// portableDevinRule turns one Devin rule back into the portable
// spelling, or reports that it has none.
func portableDevinRule(rule string) (string, bool) {
	if strings.HasPrefix(rule, spec.MCPToolPrefix) {
		return rule, true
	}
	if scope, arg, ok := spec.SplitPermissionRule(rule); ok {
		if build, known := devinScopeToPortable[scope]; known {
			return build(arg), true
		}
		return "", false
	}
	if name, ok := devinBareTool[rule]; ok {
		return name, true
	}
	return "", false
}

// importWindsurfPermissions reads the committed project policy from
// `.devin/config.json` and writes it back as one Settings spec. Devin
// documents that file as the shareable half of its permission model
// ("Allow for project | `.devin/config.json` | Yes"), so a team that
// adopted agnostic-ai after writing one keeps it (#872).
//
// Sync grants Write on the stores in syncRoots, each a path on one
// machine, so those rules stay out of the spec.
func importWindsurfPermissions(root, dstDir string, syncRoots adapters.GrantedRoots) (int, error) {
	return importer{}.importWindsurfPermissions(root, dstDir, syncRoots)
}

func (im importer) importWindsurfPermissions(root, dstDir string, syncRoots adapters.GrantedRoots) (int, error) {
	src := filepath.Join(root, ".devin", "config.json")
	doc, found, err := readNativeJSONWithImporter[struct {
		Permissions map[string][]string `json:"permissions"`
	}](im, src, false)
	if err != nil || !found {
		return 0, err
	}
	lists := map[string][]string{}
	for _, list := range []string{"allow", "deny", "ask"} {
		for _, rule := range doc.Permissions[list] {
			if list == "allow" && syncGrantedWrite(rule, syncRoots) {
				continue
			}
			if portable, ok := portableDevinRule(rule); ok {
				lists[list] = appendUnique(lists[list], portable)
			}
		}
	}
	return im.writePermissionsSpec(dstDir, "permissions", lists)
}

// syncGrantedWrite reports whether rule is the Write grant sync writes for
// one of roots.
func syncGrantedWrite(rule string, roots adapters.GrantedRoots) bool {
	scope, arg, ok := spec.SplitPermissionRule(rule)
	if !ok || scope != "Write" {
		return false
	}
	dir, found := strings.CutSuffix(filepath.ToSlash(arg), "/**")
	return found && roots.Has(dir)
}

// augmentBareTool reverses the six tool names Augment publishes. A rule
// matching on `shellInputRegex` has no portable spelling, so it is left
// in place rather than guessed at.
var augmentBareTool = map[string]string{
	"read": "Read", "edit": "Edit", "write": "Write",
	"terminal": "Bash", "web-fetch": "WebFetch", "web-search": "WebSearch",
}

// importAugmentPermissions reads `toolPermissions` from
// `.augment/settings.json`, the file Augment calls "the recommended way
// to enforce an organizational policy ... on every cloud agent that
// runs there", and writes the entries that have a portable spelling,
// plus defaultModel and defaultThinkingLevel as the portable model and
// effort.
// Entries carrying a `shellInputRegex` are skipped: reversing a regex
// into a command rule would invent a boundary the project never wrote.
func importAugmentPermissions(root, dstDir string) (int, error) {
	return importer{}.importAugmentPermissions(root, dstDir)
}

func (im importer) importAugmentPermissions(root, dstDir string) (int, error) {
	src := filepath.Join(root, ".augment", "settings.json")
	doc, found, err := readNativeJSONWithImporter[struct {
		ToolPermissions []struct {
			ToolName   string          `json:"toolName"`
			Permission json.RawMessage `json:"permission"`
			ShellRegex string          `json:"shellInputRegex"`
		} `json:"toolPermissions"`
		DefaultModel         string `json:"defaultModel"`
		DefaultThinkingLevel string `json:"defaultThinkingLevel"`
	}](im, src, true)
	if err != nil || !found {
		return 0, err
	}
	lists := map[string][]string{}
	matched := map[string]bool{}
	for _, entry := range doc.ToolPermissions {
		if entry.ShellRegex != "" {
			continue
		}
		portable, ok := augmentBareTool[entry.ToolName]
		if !ok || matched[entry.ToolName] {
			continue
		}
		// The first rule for a tool decides, so later ones never apply.
		matched[entry.ToolName] = true
		list, ok := augmentPermissionList(entry.Permission)
		if !ok {
			continue
		}
		lists[list] = appendUnique(lists[list], portable)
	}
	own := augmentSettingsSpec + ".yaml"
	others, err := im.otherSettingsSpecsFor("augment", dstDir, filepath.Join(dstDir, own))
	if err != nil {
		return 0, err
	}
	extra := map[string]any{}
	native := map[string]any{}
	switch merged := adapters.SettingsModel(others, "augment"); {
	case doc.DefaultModel == "" || doc.DefaultModel == merged:
	case merged == "":
		extra["model"] = map[string]any{"augment": doc.DefaultModel}
	default:
		native["defaultModel"] = doc.DefaultModel
	}
	plan, level, err := im.planSettingsEffort("augment", doc.DefaultThinkingLevel, dstDir, own)
	if err != nil {
		return 0, err
	}
	switch plan {
	case effortPromote:
		extra["effort"] = level
	case effortOverride:
		native["defaultThinkingLevel"] = level
	}
	if len(native) > 0 {
		extra["x-augment"] = native
	}
	return im.writeSettingsSpecWith(dstDir, augmentSettingsSpec, lists, extra)
}

// augmentSettingsSpec is the settings spec `import augment` writes.
const augmentSettingsSpec = "permissions-augment"

// augmentPermissionList reads the permission type. Augment requires an
// object with a `type` field: "A rule with a bare-string permission is
// malformed and is dropped", so a bare string is not accepted here
// either.
func augmentPermissionList(raw json.RawMessage) (string, bool) {
	var obj struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return "", false
	}
	switch obj.Type {
	case "allow", "deny":
		return obj.Type, true
	case "ask-user":
		return "ask", true
	}
	return "", false
}

// writePermissionsSpec writes one Settings spec holding the three
// lists, or nothing when every list is empty.
func writePermissionsSpec(dstDir, name string, lists map[string][]string) (int, error) {
	return importer{}.writePermissionsSpec(dstDir, name, lists)
}

func (im importer) writePermissionsSpec(dstDir, name string, lists map[string][]string) (int, error) {
	return im.writeSettingsSpecWith(dstDir, name, lists, nil)
}

// writeSettingsSpecWith writes one Settings spec holding the three lists
// and the extra keys, or nothing when both are empty.
func (im importer) writeSettingsSpecWith(dstDir, name string, lists map[string][]string, extra map[string]any) (int, error) {
	permissions := map[string][]string{}
	for list, rules := range lists {
		if len(rules) > 0 {
			neutral := make([]string, len(rules))
			for i, rule := range rules {
				neutral[i] = importNeutralPermissionRule(rule)
			}
			permissions[list] = neutral
		}
	}
	doc := maps.Clone(extra)
	if doc == nil {
		doc = map[string]any{}
	}
	if len(permissions) > 0 {
		doc["permissions"] = permissions
	}
	if len(doc) == 0 {
		return 0, nil
	}
	body, err := yaml.Marshal(doc)
	if err != nil {
		return 0, err
	}
	if err := im.importMkdirAll(dstDir); err != nil {
		return 0, err
	}
	path := filepath.Join(dstDir, name+".yaml")
	if err := im.importWriteFile(path, body, 0o644); err != nil {
		return 0, fmt.Errorf("write %s: %w", path, err)
	}
	return 1, nil
}

// appendUnique keeps source order and drops a repeat, so two native
// rules that collapse onto one portable spelling write it once.
func appendUnique(list []string, value string) []string {
	if slices.Contains(list, value) {
		return list
	}
	return append(list, value)
}
