package importer

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/permrule"
)

// kiloToolToPortable reverses the vocabulary the kilo adapter emits
// into `kilo.jsonc`'s `permission` map. Kilo's own keys outside this
// table (`external_directory`, `lsp`, `doom_loop`, `agent_manager`,
// and any namespaced `{server}_{tool}` MCP key) have no portable
// spelling and are left where they are rather than guessed at: the
// MCP form especially, since `github_list_issues` gives no way to tell
// where the server name ends and the tool name starts.
var kiloToolToPortable = map[string]string{
	"read":      "Read",
	"edit":      "Edit",
	"write":     "Write",
	"bash":      "Bash",
	"glob":      "Glob",
	"grep":      "Grep",
	"task":      "Task",
	"skill":     "Skill",
	"webfetch":  "WebFetch",
	"websearch": "WebSearch",
	"todoread":  "TodoRead",
	"todowrite": "TodoWrite",
}

// importKiloPermissions reads the committed `permission` map from
// `kilo.jsonc` and writes it back as one Settings spec. Kilo documents
// that file as the shared project config: "Permissions are configured
// under the `permission` key in `kilo.jsonc`"
// (kilo.ai/docs/getting-started/settings/auto-approving-actions), so a
// team that wrote one before adopting agnostic-ai keeps it (#890).
func (im Importer) importKiloPermissions(root, dstDir string) (int, error) {
	return im.importPermissionMap(filepath.Join(root, "kilo.jsonc"), kiloToolToPortable, portableKiloRule, "permissions-kilo", dstDir)
}

// importPermissionMap reads the `permission` map of the JSON or JSONC
// file at src, keeps the tools toolToPortable names and the actions
// that name a portable list, spells each pattern with rule, and writes
// the lists as the Settings spec specName. A missing file writes
// nothing.
func (im Importer) importPermissionMap(src string, toolToPortable map[string]string, rule func(scope, pattern string) string, specName, dstDir string) (int, error) {
	doc, found, err := readNativeJSONWithImporter[struct {
		Permission map[string]json.RawMessage `json:"permission"`
	}](im, src, true)
	if err != nil || !found {
		return 0, err
	}
	return im.writeImportedPermissionMap(doc.Permission, toolToPortable, rule, specName, dstDir)
}

func (im Importer) writeImportedPermissionMap(permission map[string]json.RawMessage, toolToPortable map[string]string, rule func(scope, pattern string) string, specName, dstDir string) (int, error) {
	lists := map[string][]string{}
	for _, tool := range sortedPermissionTools(permission) {
		scope, known := toolToPortable[tool]
		if !known {
			continue
		}
		for pattern, action := range permissionToolRules(permission[tool]) {
			if !isPortablePermissionList(action) {
				continue
			}
			lists[action] = permrule.AppendUnique(lists[action], rule(scope, pattern))
		}
	}
	for list := range lists {
		slices.Sort(lists[list])
	}
	return im.WritePermissionsSpec(dstDir, specName, lists)
}

// permissionToolRules normalizes one tool's value into pattern-to-action
// pairs. Kilo accepts both shapes: "You can write each permission as
// one action for the whole tool or as a pattern map".
func permissionToolRules(raw json.RawMessage) map[string]string {
	var action string
	if err := json.Unmarshal(raw, &action); err == nil {
		return map[string]string{"*": action}
	}
	var patterns map[string]string
	if err := json.Unmarshal(raw, &patterns); err != nil {
		return nil
	}
	return patterns
}

// portableKiloRule spells one Kilo pattern in the portable vocabulary.
// A `*` pattern covers the whole tool, which is the bare tool name.
// A trailing ` *` on a shell pattern is Kilo's prefix form, which maps
// onto Claude's `:*` suffix; anything else is an exact or glob target
// and passes through inside the scope call.
func portableKiloRule(scope, pattern string) string {
	if pattern == "*" {
		return scope
	}
	if scope == "Bash" {
		if prefix, ok := strings.CutSuffix(pattern, " *"); ok && prefix != "" {
			return "Bash(" + prefix + ":*)"
		}
	}
	return scope + "(" + pattern + ")"
}

// isPortablePermissionList reports whether a Kilo action names one of
// the three portable lists. Kilo publishes exactly those three.
func isPortablePermissionList(action string) bool {
	switch action {
	case "allow", "deny", "ask":
		return true
	}
	return false
}

// sortedPermissionTools returns the permission map's tool keys in a stable
// order so two imports of the same file produce the same spec.
func sortedPermissionTools(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
