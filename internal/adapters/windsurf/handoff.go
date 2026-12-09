package windsurf

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
)

const (
	writeRulePrefix = "Write("
	writeRuleSuffix = "/**)"
)

var handoffGrantFormat = emit.HandoffGrantFormat{
	UnsafeCharacters: "*?[]{}()",
	SharedConfig:     true,
	NativeEntry:      writeRule,
	HasEntry: func(contents []byte, dir string) bool {
		return slices.Contains(handoffAllowRules(contents), writeRule(dir))
	},
	UserGrants: userHandoffGrants,
	OwnsConfig: ownsHandoffConfig,
}

func writeRule(dir string) string {
	return writeRulePrefix + filepath.ToSlash(dir) + writeRuleSuffix
}

func handoffAllowRules(contents []byte) []string {
	contents, _ = emit.StripJSONC(contents)
	var doc struct {
		Permissions struct {
			Allow []string `json:"allow"`
		} `json:"permissions"`
	}
	if json.Unmarshal(contents, &doc) != nil {
		return nil
	}
	return doc.Permissions.Allow
}

func handoffRuleDir(rule string) (string, bool) {
	dir, ok := strings.CutPrefix(rule, writeRulePrefix)
	if !ok {
		return "", false
	}
	dir, ok = strings.CutSuffix(dir, writeRuleSuffix)
	return dir, ok && strings.HasSuffix(dir, emit.HandoffStoreSuffix)
}

func userHandoffGrants(sess *emit.Session, path string, contents []byte, except string) []string {
	claimed := sess.PriorClaimedItems(path, []string{permissionsKey, "allow"})
	var dirs []string
	for _, rule := range handoffAllowRules(contents) {
		if dir, ok := handoffRuleDir(rule); ok && dir != except && !slices.Contains(claimed, emit.ContentSum(rule)) {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

func ownsHandoffConfig(sess *emit.Session, path string, contents []byte) bool {
	claimed := sess.PriorClaimedItems(path, []string{permissionsKey, "allow"})
	for _, rule := range handoffAllowRules(contents) {
		if _, ok := handoffRuleDir(rule); ok && slices.Contains(claimed, emit.ClaimedItemSum(rule)) {
			return true
		}
	}
	return false
}
