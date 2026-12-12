package copilot

import (
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// disabledMcpServersKey is the repository-level key Copilot CLI reads
// for servers it should configure but not start. The repository-settings
// table on
// docs.github.com/en/copilot/reference/copilot-cli-reference/cli-config-dir-reference
// rows it as "`disabledMcpServers` | `string[]` | Union—repository can
// add entries, never remove | MCP servers configured but not started",
// under "Only the keys listed in the following table are supported at
// the repository level."
const disabledMcpServersKey = "disabledMcpServers"

// permissionsMDMOnlyReason explains why a portable permission policy
// reaches nothing in `.github/copilot/settings.json`. Copilot's
// repository-settings table is closed: "Only the keys listed in the
// following table are supported at the repository level. Any other
// keys, including keys that are valid in the user configuration file,
// are silently ignored". Its fourteen keys name no `permissions`
// (docs.github.com/en/copilot/reference/copilot-cli-reference/cli-config-dir-reference).
//
// Copilot does publish a deny/ask/allow rule grammar close to this
// project's own (`Bash(...)`, `Read(...)`, `Edit(...)`, `Domain(...)`),
// but only under MDM managed settings, at device paths such as
// `/etc/github-copilot/managed-settings.json`. Those sit outside any
// repository, so a project-tier tool cannot write them. The user-tier
// `~/.copilot/permissions-config.json` is not a fallback either: the
// vendor states it "doesn't support deny rules, 'ask' rules, default
// modes, URL rules, tool filtering, or repository-local shared policy"
// (target-audit 2026-09-19, #917).
//
// The repository table does carry one deny route, though it is not a
// permission rule: `deniedUrls`, "URLs or domains blocked", merged as
// "Union, repository can add entries, never remove". It refuses a tool
// call rather than filtering egress, since the vendor documents
// "accessing URLs" among the actions requiring approval and makes
// `allowedUrls` the persisted "allowed without prompting" list. No
// portable rule reaches it: this project has no domain scope, and the
// nearest spelling, Claude's `WebFetch(domain:...)`, has no confirmed
// form here because the vendor documents wildcard support on
// `allowedUrls` alone. `allowedUrls` is also user-tier only, so allow
// can never reach the repository file. Write it through
// `x-copilot.deniedUrls`, which the settings hatch carries verbatim
// (target-audit 2026-09-20, #959).
const permissionsMDMOnlyReason = "Copilot's deny/ask/allow rule grammar exists only in device-level MDM managed settings; the repository-settings table for .github/copilot/settings.json names no permissions key, though its deniedUrls key does block URLs and domains, reachable with x-copilot.deniedUrls"

func emitSettings(sess *emit.Session, settings, mcps []spec.Entry, dryRun bool) error {
	sess.Notes().FieldNoOp(target, spec.KindSettings, "permissions",
		emit.SpecsWithPermissions(settings), permissionsMDMOnlyReason)
	keys := map[string]any{}
	if model := sess.Notes().SettingsModel(settings, target); model != "" {
		keys["model"] = model
	}
	if level := sess.Notes().SettingsEffortLevel(settings, target, settingsEffortLevels); level != "" {
		keys["effortLevel"] = level
	}
	if names := disabledMCPNames(mcps); len(names) > 0 {
		keys[disabledMcpServersKey] = names
	}
	// The `x-copilot` block on a settings spec carries the repository
	// keys this adapter does not model, `respectGitignore` among the
	// fourteen that table lists. Without it they are unreachable
	// (#949). It merges with the managed keys rather than replacing
	// them, matching how the vendor merges the repository tier itself:
	// `disabledMcpServers` and `deniedUrls` are both "Union, repository
	// can add entries, never remove", so a hatch entry joins the list
	// the MCP specs produced instead of erasing it (#966).
	sess.Notes().MergeSettingsCustomKeys(keys, settings, target)
	mergeDisabledMCPNames(sess, keys, dryRun)
	if len(keys) == 0 {
		return nil
	}
	return sess.MergeJSONFile(defaultSettingsFile, keys, dryRun)
}

func mergeDisabledMCPNames(sess *emit.Session, keys map[string]any, dryRun bool) {
	const key = disabledMcpServersKey
	var planned []any
	switch names := keys[key].(type) {
	case []any:
		planned = names
	case []string:
		for _, name := range names {
			planned = append(planned, name)
		}
	default:
		return
	}
	var existing []any
	// Older versions claimed the entire list. An unchanged list has no user entries.
	if !sess.ClaimsUnchangedValue(defaultSettingsFile, dryRun, key) {
		for _, name := range sess.ExistingStrings(defaultSettingsFile, key, dryRun) {
			existing = append(existing, name)
		}
	}
	if !sess.ClaimsWholeValue(defaultSettingsFile, key) {
		planned = sess.WithoutUserItems(defaultSettingsFile, []string{key}, existing, planned)
	}
	merged, claims := sess.MergeOwnedLists(defaultSettingsFile, nil, map[string][]any{key: existing}, map[string][]any{key: planned})
	switch {
	case len(merged[key]) == 0:
		keys[key] = emit.RemoveJSONKey
	case len(claims[key]) == 0:
		keys[key] = emit.CarriedJSONValue(merged[key])
	default:
		keys[key] = emit.ClaimedJSONItems(merged[key], claims[key])
	}
}

// disabledMCPNames returns the names of every MCP spec carrying
// `disabled: true`, sorted so two syncs of the same specs produce the
// same file.
func disabledMCPNames(mcps []spec.Entry) []string {
	var out []string
	for _, entry := range mcps {
		if entry.Name == "" {
			continue
		}
		if disabled, _ := entry.Meta["disabled"].(bool); disabled {
			out = append(out, entry.Name)
		}
	}
	slices.Sort(out)
	return out
}
