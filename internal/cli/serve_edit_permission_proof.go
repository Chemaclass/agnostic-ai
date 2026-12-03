package cli

import (
	"errors"
	"net/http"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/chemaclass/agnostic-ai/internal/overview"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const permissionsProofMessage = "This change lets your AI tools do more without asking, so it needs the companion or a page opened with agnostic-ai view --scope user. You can also edit the spec file by hand."

// errPermissionsNeedProof stops a user-level edit that loosens
// permissions when the request carries no proof.
var errPermissionsNeedProof = errors.New("loosening permissions needs proof")

// permissionModeOrder ranks the modes from most to least asking; the
// modes that ask before every change share a rank. dontAsk has none: it
// denies what no rule allows, so any move to or from it counts as
// loosening.
var permissionModeOrder = map[string]int{"plan": 0, "default": 0, "manual": 0, "acceptEdits": 1, "auto": 2, "bypassPermissions": 3}

// trustedRoute is editRoute for an edit that checks itself whether it
// loosens permissions: the action learns whether the request may.
func (h *editHandler) trustedRoute(action func(http.ResponseWriter, []byte, bool)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		trusted := !h.userLevel || h.proven != nil && h.proven(r)
		h.editRoute(func(w http.ResponseWriter, body []byte) { action(w, body, trusted) }, false)(w, r)
	}
}

// permissionModeLoosened says whether moving from one mode to another
// asks less. An empty or unknown mode loosens.
func permissionModeLoosened(before, after string) bool {
	if before == after && before != "" {
		return false
	}
	from, knownFrom := permissionModeOrder[before]
	to, knownTo := permissionModeOrder[after]
	return !knownFrom || !knownTo || to > from
}

// permissionListLoosened says whether replacing a rule list adds an allow
// rule or drops an ask or deny rule.
func permissionListLoosened(key string, before, after []string) bool {
	if key == "permissions.allow" {
		before, after = after, before
	}
	return slices.ContainsFunc(before, func(rule string) bool { return !slices.Contains(after, rule) })
}

// inheritedPermission is the value of key a file falls back to when it
// does not set it: the shared spec's for a personal or extending file,
// none for the shared file itself.
func inheritedPermission(shared *spec.Entry, file, key string) (any, bool) {
	if shared == nil || resolvedAbs(shared.Path) == resolvedAbs(file) {
		return nil, false
	}
	return overview.SettingsFieldValue(shared.Meta, key)
}

// permissionModeLoosens builds the check that an edit of the mode in the
// served permission source loosens it.
func (h *editHandler) permissionModeLoosens(where editAudience, shown string) (func(before, after []byte) bool, error) {
	file, _, _, shared, err := h.permissionSource(where, shown, overview.PermissionModeKey)
	if err != nil {
		return nil, err
	}
	fallback := "default"
	if value, ok := inheritedPermission(shared, file, overview.PermissionModeKey); ok {
		fallback, _ = value.(string)
	}
	modeIn := func(data []byte) string {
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
	return func(before, after []byte) bool { return permissionModeLoosened(modeIn(before), modeIn(after)) }, nil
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
