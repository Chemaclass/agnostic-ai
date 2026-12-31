package opencode

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// codeModeKey is the permission OpenCode asks before it runs Code Mode,
// the only place it fetches from since v2.7.0. A tool called from there
// still asks its own permission.
const codeModeKey = "execute"

// grantsFetch reports whether some `webfetch` request is allowed or asked
// once the legacy map and the native rules after it have applied.
func grantsFetch(permission, native any) (bool, error) {
	if native == nil {
		native = []any{}
	}
	front := map[string]any{permissionKey: permission, "permissions": native}
	if err := agentV2Permissions(front, &[]string{}); err != nil {
		return false, err
	}
	node, ok := front["permissions"].(*yaml.Node)
	if !ok {
		return false, nil
	}
	var rules []struct{ Action, Resource, Effect string }
	if err := node.Decode(&rules); err != nil {
		return false, fmt.Errorf("read agent permissions: %w", err)
	}
	reachable := map[string]bool{}
	for _, rule := range rules {
		if !wildcardContains(rule.Action, "webfetch", false) {
			continue
		}
		if rule.Resource == catchAllPattern {
			clear(reachable)
		}
		reachable[rule.Effect] = true
	}
	return reachable["allow"] || reachable["ask"], nil
}

// executeBlockers says why each of files keeps sync from writing
// `execute`. An agent rule comes after every config rule, so it would
// turn back on what a file sync does not replay turned off.
func executeBlockers(files []string) []string {
	var blockers []string
	for _, path := range files {
		reason, err := executeRule(path)
		if err != nil {
			reason = "cannot be read"
		}
		if reason != "" {
			blockers = append(blockers, filepath.ToSlash(path)+" "+reason)
		}
	}
	return blockers
}

// executeRule says how the config at path rules on `execute`: by a rule
// that names it, or by one for all tools that asks or denies and that no
// later allow for all tools undoes.
func executeRule(path string) (string, error) {
	data, err := os.ReadFile(path)
	if emit.IsAbsent(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	permission, err := permissionOf(string(data), path)
	if err != nil {
		return "", err
	}
	config := &agentProject{path: path}
	config.appendTools(permission.tools)
	if err := config.appendLegacy(permission.legacy); err != nil {
		return "", err
	}
	if permission.native != nil {
		if err := config.appendNative(permission.native); err != nil {
			return "", err
		}
	}
	reason := ""
	for _, rule := range config.rules {
		switch {
		case !wildcardContains(rule.key, codeModeKey, true):
		case strings.Trim(rule.key, catchAllPattern) != "":
			return "has an execute rule", nil
		case rule.action != "allow":
			reason = "has an ask or deny rule for all tools"
		case rule.pattern == catchAllPattern:
			reason = ""
		}
	}
	return reason, nil
}

func noteExecuteWithheld(notes *emit.Notes, count int, blockers []string) {
	if count == 0 {
		return
	}
	notes.NoteTargetText(target, spec.KindAgent, count, fmt.Sprintf(
		"opencode: left execute out of %d restricted agent(s) with web fetch access, so they cannot fetch on OpenCode 2.7.0, because %s; set x-opencode.permission.execute to decide",
		count, strings.Join(blockers, " and ")))
}
