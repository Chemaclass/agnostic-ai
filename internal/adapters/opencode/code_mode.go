package opencode

import (
	"encoding/json"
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
		named, err := namesExecute(path)
		switch {
		case err != nil:
			blockers = append(blockers, filepath.ToSlash(path)+" cannot be read")
		case named:
			blockers = append(blockers, filepath.ToSlash(path)+" has an execute rule")
		}
	}
	return blockers
}

// namesExecute reports a rule in the config at path that names `execute`,
// by itself or by a wildcard other than the bare catch-all.
func namesExecute(path string) (bool, error) {
	data, err := os.ReadFile(path)
	if emit.IsAbsent(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	permission, err := permissionOf(string(data), path)
	if err != nil {
		return false, err
	}
	var keys []string
	var action string
	if permission.legacy != nil && json.Unmarshal(permission.legacy, &action) != nil {
		legacy := emit.NewOrderedJSON()
		if err := json.Unmarshal(permission.legacy, legacy); err != nil {
			return false, fmt.Errorf("parse %s permission: %w", path, err)
		}
		keys = legacy.Keys()
	}
	if permission.native != nil {
		native := &agentProject{path: path}
		if err := native.appendNative(permission.native); err != nil {
			return false, err
		}
		for _, rule := range native.rules {
			keys = append(keys, rule.key)
		}
	}
	for _, key := range keys {
		if strings.Trim(key, catchAllPattern) != "" && wildcardContains(key, codeModeKey, true) {
			return true, nil
		}
	}
	return false, nil
}

func noteExecuteWithheld(notes *emit.Notes, count int, blockers []string) {
	if count == 0 {
		return
	}
	notes.NoteTargetText(target, spec.KindAgent, count, fmt.Sprintf(
		"opencode: left execute out of %d restricted agent(s) with web fetch access, so they cannot fetch on OpenCode 2.7.0, because %s; set x-opencode.permission.execute to decide",
		count, strings.Join(blockers, " and ")))
}
