package cli

import (
	"errors"
	"net/http"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/chemaclass/agnostic-ai/internal/overview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const permissionsProofMessage = "This change can let your AI tools do more without asking, so it needs a tab opened with agnostic-ai view --scope user or the companion's Dashboard. You can also edit the spec file by hand."

// errPermissionsNeedProof stops a user-level edit that loosens
// permissions when the request carries no proof.
var errPermissionsNeedProof = errors.New("loosening permissions needs proof")

// permissionModeRuns is, per mode, what Claude Code runs without asking
// beyond reads, as https://code.claude.com/docs/en/permission-modes
// lists it. manual is an alias of default, and dontAsk denies what
// would ask. plan runs shell commands the auto mode checker approves.
// https://www.codebuddy.ai/docs/cli/permission-modes agrees for every
// mode but two: CodeBuddy has no manual, and its plan keeps the mode it
// started from, so ranking plan as Claude Code does only asks for proof
// more often there.
var permissionModeRuns = map[string][]string{
	"default":           nil,
	"manual":            nil,
	"dontAsk":           nil,
	"acceptEdits":       {"edits"},
	"plan":              {"commands"},
	"auto":              {"edits", "commands"},
	"bypassPermissions": {"edits", "commands", "unchecked"},
}

// trustedRoute is editRoute for an edit that checks itself whether it
// loosens permissions: the action learns whether the request may.
func (h *editHandler) trustedRoute(action func(http.ResponseWriter, []byte, bool)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		trusted := !h.userLevel || h.proven != nil && h.proven(r)
		h.editRoute(func(w http.ResponseWriter, body []byte) { action(w, body, trusted) }, false)(w, r)
	}
}

// permissionModeLoosened says whether moving from one mode to another
// runs something without asking that the first mode did not. An empty
// or unknown mode loosens.
func permissionModeLoosened(before, after string) bool {
	if before == after && before != "" {
		return false
	}
	from, knownFrom := permissionModeRuns[before]
	to, knownTo := permissionModeRuns[after]
	return !knownFrom || !knownTo || slices.ContainsFunc(to, func(run string) bool { return !slices.Contains(from, run) })
}

// permissionListLoosened says whether replacing a rule list adds an allow
// rule or drops an ask or deny rule.
func permissionListLoosened(key string, before, after []string) bool {
	if key == "permissions.allow" {
		before, after = after, before
	}
	return slices.ContainsFunc(before, func(rule string) bool { return !slices.Contains(after, rule) })
}

// sharedSettingsSpec is the shared spec a loaded settings spec is or
// overlays, nil for a personal spec with no shared one.
func sharedSettingsSpec(loaded *spec.Entry) *spec.Entry {
	switch {
	case loaded == nil:
		return nil
	case loaded.Base != nil:
		return loaded.Base
	case !overview.LocalLayer(*loaded):
		return loaded
	}
	return nil
}

// inheritedPermission is the value of key a file falls back to when it
// does not set it: the shared spec's for a personal or extending file,
// none for the shared file itself.
func inheritedPermission(loaded *spec.Entry, file, key string) (any, bool) {
	shared := sharedSettingsSpec(loaded)
	if shared == nil || resolvedAbs(shared.Path) == resolvedAbs(file) {
		return nil, false
	}
	return overview.SettingsFieldValue(shared.Meta, key)
}

// overlaidPermission is the value of key a personal file sets over the
// shared file, which sync then writes whatever the shared file holds.
func overlaidPermission(loaded *spec.Entry, file, key string) (any, bool) {
	if loaded == nil || loaded.Base == nil || resolvedAbs(loaded.Path) == resolvedAbs(file) || !overview.LocalSets(*loaded, key) {
		return nil, false
	}
	return overview.SettingsFieldValue(loaded.LocalMeta, key)
}

// permissionModeLoosens builds the check that an edit of the mode in the
// served permission source loosens it. An unset mode stands for what
// sync then writes: the shared spec's for a personal file, else the mode
// the other loaded specs give each tool.
func (h *editHandler) permissionModeLoosens(where editAudience, shown string) (func(before, after []byte) bool, error) {
	file, _, _, loaded, err := h.permissionSource(where, shown, overview.PermissionModeKey)
	if err != nil {
		return nil, err
	}
	fallbacks, err := h.otherPermissionModes(file)
	if err != nil {
		return nil, err
	}
	if value, ok := inheritedPermission(loaded, file, overview.PermissionModeKey); ok {
		mode, _ := value.(string)
		for target := range fallbacks {
			fallbacks[target] = mode
		}
	}
	modeIn := func(data []byte, fallback string) string {
		var doc map[string]any
		if yaml.Unmarshal(data, &doc) != nil {
			return ""
		}
		perms, _ := doc["permissions"].(map[string]any)
		value, set := perms["default-mode"]
		switch {
		case !set:
			return fallback
		case value == nil:
			return "default"
		}
		mode, _ := value.(string)
		return mode
	}
	return func(before, after []byte) bool {
		for _, fallback := range fallbacks {
			if permissionModeLoosened(modeIn(before, fallback), modeIn(after, fallback)) {
				return true
			}
		}
		return false
	}, nil
}

// otherPermissionModes is, per tool that applies the mode and that file
// reaches, the mode the loaded settings specs other than file give it,
// or default. A file not loaded yet may reach every tool.
func (h *editHandler) otherPermissionModes(file string) (map[string]string, error) {
	scope, err := loadCheckScope(h.userLevel, h.output.orDefault())
	if err != nil {
		return nil, err
	}
	others := slices.DeleteFunc(slices.Clone(scope.bundle.Settings), func(e spec.Entry) bool { return h.settingsEntryReads(e, file) })
	at := slices.IndexFunc(scope.bundle.Settings, func(e spec.Entry) bool { return h.settingsEntryReads(e, file) })
	modes := map[string]string{"": "default"}
	for _, target := range scope.targets {
		f := userTargets[target].settings
		if f.permissionMode == "" || at >= 0 && !scope.bundle.Settings[at].EmitsTo(target) {
			continue
		}
		delete(modes, "")
		modes[target] = "default"
		if set := userPermissionSettings(target, f, others); len(set) > 0 {
			modes[target], _ = set[0].value.(string)
		}
	}
	return modes, nil
}

// refuseLoosening wraps edit so it fails when the result loosens.
func refuseLoosening(edit func([]byte) ([]byte, error), loosens func(before, after []byte) bool) func([]byte) ([]byte, error) {
	return func(data []byte) ([]byte, error) {
		out, err := edit(data)
		if err == nil && loosens(data, out) {
			return nil, errPermissionsNeedProof
		}
		return out, err
	}
}

// targetsLoosen builds the check that a user-level targets edit turns on
// a tool the loaded specs let do more without asking: a settings mode
// that runs more than default, an allow rule, or a native key under
// x-<tool>, or a hook, MCP server, or agent that userSpecsActUnasked
// counts. The edited file's list falls back to the default list for
// the shared config and to the shared list for the personal one.
// Specs load only when a tool turns on, and specs that fail to load
// count as loosening.
func (h *editHandler) targetsLoosen(where editAudience) (func(before, after []byte) bool, error) {
	fallback := h.defaultTargets()
	if where == audiencePersonal {
		var err error
		if fallback, _, err = h.teamTargets(); err != nil {
			return nil, err
		}
	}
	listIn := func(data []byte) []string {
		if list, err := configList(data, "targets"); err == nil && list != nil {
			return *list
		}
		return fallback
	}
	return func(before, after []byte) bool {
		was := listIn(before)
		added := slices.DeleteFunc(listIn(after), func(target string) bool { return slices.Contains(was, target) })
		if len(added) == 0 {
			return false
		}
		scope, err := loadCheckScope(h.userLevel, h.output.orDefault())
		if err != nil {
			return true
		}
		return slices.ContainsFunc(added, func(target string) bool {
			return userSettingsLoosen(target, scope.bundle.Settings) || userSpecsActUnasked(target, scope.bundle)
		})
	}, nil
}

// userSettingsLoosen says whether settings give target, at user level, a
// mode that runs more than default, an allow rule, or a native key.
func userSettingsLoosen(target string, settings []spec.Entry) bool {
	g, ok := userTargets[target]
	if !ok {
		return false
	}
	f := g.settings
	for _, mode := range userPermissionSettings(target, f, settings) {
		if text, _ := mode.value.(string); permissionModeLoosened("default", text) {
			return true
		}
	}
	if f.permissionLists {
		if rules, err := userPermissionRules(target, settings, "silent"); err != nil || len(rules["allow"]) > 0 {
			return true
		}
	}
	reaching := slices.DeleteFunc(slices.Clone(settings), func(e spec.Entry) bool { return !e.EmitsTo(target) })
	return len(customUserSettings(target, f, reaching)) > 0
}

// userSpecsActUnasked says whether a hook, an MCP server, or an agent with
// its own hooks or a mode that runs more than default reaches target at
// user level. Built-in specs do not count.
func userSpecsActUnasked(target string, bundle spec.Bundle) bool {
	g, ok := userTargets[target]
	if !ok {
		return false
	}
	reaches := func(e spec.Entry) bool { return e.Layer != layerNameBuiltin && e.EmitsTo(target) }
	if (g.hooks != "" || g.hooksDir != "") && slices.ContainsFunc(bundle.Hooks, reaches) {
		return true
	}
	if g.mcp.path != "" && g.mcp.retired == "" && slices.ContainsFunc(bundle.MCPs, reaches) {
		return true
	}
	return g.agents != "" && slices.ContainsFunc(bundle.Agents, func(e spec.Entry) bool { return reaches(e) && agentActsUnasked(e.Meta, target) })
}

// agentActsUnasked says whether agent fields, portable or under
// x-<target>, give the agent hooks or a mode that runs more than default.
func agentActsUnasked(meta map[string]any, target string) bool {
	fields := []map[string]any{meta}
	if native, ok := meta["x-"+target].(map[string]any); ok {
		fields = append(fields, native)
	}
	for _, f := range fields {
		if _, ok := f["hooks"]; ok {
			return true
		}
		if mode, ok := f["permissionMode"]; ok {
			if text, _ := mode.(string); permissionModeLoosened("default", text) {
				return true
			}
		}
	}
	return false
}
