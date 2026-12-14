package emit

import (
	"slices"
	"sync"
)

// modelAliases maps a target to the model aliases agnostic-ai resolves
// for it, for vendors that document only exact ids. Each release pins
// the ids, so a project that pins `requires` writes the same ones on
// every machine. Claude Code resolves its own aliases and has no entry.
var modelAliases = map[string]map[string]string{
	// learn.chatgpt.com/docs/models
	"codex": {
		"sol":   "gpt-6.2-sol",
		"luna":  "gpt-6-luna",
		"astra": "gpt-6.3-astra",
		"terra": "gpt-6.1-terra",
	},
}

// earlierModelIDs lists, per alias, each id an earlier release resolved
// it to. Native files a release wrote still hold that id until the next
// sync, so an import that reads one back keeps the alias.
var earlierModelIDs = map[string]map[string][]string{
	"codex": {
		"sol":   {"gpt-6.1-sol"},
		"astra": {"gpt-6-astra"},
		"terra": {"gpt-5.6-terra"},
	},
}

// ModelAliasNames reports whether alias names model for target today, or
// named it in an earlier release.
func ModelAliasNames(target, alias, model string) bool {
	current, ok := ModelAlias(target, alias)
	return ok && (current == model || slices.Contains(earlierModelIDs[target][alias], model))
}

// ModelAlias returns the id alias names for target, and whether it is one.
func ModelAlias(target, alias string) (string, bool) {
	model, ok := modelAliases[target][alias]
	return model, ok
}

// ModelAliasIn returns the alias the model target gets from meta
// resolves through, or "" when it gets an exact id. `x-<target>.model`
// is literal, so it never names an alias.
func ModelAliasIn(meta map[string]any, target string) string {
	if literalTargetModel(meta, target) {
		return ""
	}
	picked := map[string]any{"model": meta["model"]}
	keys := []string{"model"}
	collapseTargetMap(picked, &keys, "model", target)
	alias, _ := picked["model"].(string)
	if _, ok := ModelAlias(target, alias); !ok {
		return ""
	}
	return alias
}

// resolvedAliases records each alias a render resolved, by target, so a
// sync can tell when an upgrade moved one.
type aliasBuffer struct {
	mu       sync.Mutex
	byTarget map[string]map[string]string
}

// resolveModelAlias swaps an alias under out["model"] for target's id.
func resolveModelAlias(out map[string]any, target string, n *Notes) {
	if alias, ok := out["model"].(string); ok {
		if model, ok := ModelAlias(target, alias); ok {
			out["model"] = model
			n.recordResolvedAlias(target, alias, model)
		}
	}
}

func (collector *Notes) recordResolvedAlias(target, alias, model string) {
	if !collector.Records() {
		return
	}
	aliases := &collector.aliases
	aliases.mu.Lock()
	defer aliases.mu.Unlock()
	if aliases.byTarget == nil {
		aliases.byTarget = map[string]map[string]string{}
	}
	if aliases.byTarget[target] == nil {
		aliases.byTarget[target] = map[string]string{}
	}
	aliases.byTarget[target][alias] = model
}

// TakeResolvedAliases returns the aliases resolved since the last call,
// by target, and clears the record.
func (collector *Notes) TakeResolvedAliases() map[string]map[string]string {
	if !collector.Records() {
		return nil
	}
	aliases := &collector.aliases
	aliases.mu.Lock()
	defer aliases.mu.Unlock()
	taken := aliases.byTarget
	aliases.byTarget = nil
	return taken
}

func literalTargetModel(meta map[string]any, target string) bool {
	custom, _ := meta[XPrefix+target].(map[string]any)
	_, set := custom["model"]
	return set
}
