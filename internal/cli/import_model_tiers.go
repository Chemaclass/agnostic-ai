package cli

import (
	"bytes"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/jsonvalue"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

// importModelTiers returns the tiers of the project config in root, or
// nil when it has none or does not load. Import only compares against
// them, so a broken config means no tier to keep.
func (im importer) importModelTiers(root string) map[string]config.ModelTier {
	cfg, _, err := config.LoadWithAccess(root, projectfs.Access{Git: im.files.Git})
	if err != nil {
		return nil
	}
	return cfg.Models
}

// tierModelFor returns the model and effort that meta's tier gives target,
// and false when meta's `model` names no tier.
func tierModelFor(meta map[string]any, tiers map[string]config.ModelTier, target string) (string, any, bool) {
	b := spec.Bundle{Agents: []spec.Entry{{Kind: spec.KindAgent, Meta: meta}}}
	b.ApplyModelTiers(tiers)
	if b.Agents[0].ModelTier == "" {
		return "", nil, false
	}
	resolved := adapters.ResolveMeta(b.Agents[0].Meta, target)
	model, _ := resolved["model"].(string)
	return model, resolved["effort"], true
}

// tierAliasNames reports whether the tier meta names gives target a
// vendor alias that names model today or named it in an earlier release.
func tierAliasNames(meta map[string]any, tiers map[string]config.ModelTier, target, model string) bool {
	b := spec.Bundle{Agents: []spec.Entry{{Kind: spec.KindAgent, Meta: meta}}}
	b.ApplyModelTiers(tiers)
	return adapters.ModelAliasNames(target, adapters.ModelAliasIn(b.Agents[0].Meta, target), model)
}

// keepClaudeTierModel puts the existing spec's `model` and `effort` back
// into an imported Claude agent when the imported values are the ones the
// spec's tier gives Claude, so a sync then import round trip keeps the
// tier. doc is the imported file with its frontmatter.
func keepClaudeTierModel(doc string, existing map[string]any, tiers map[string]config.ModelTier) string {
	model, effort, ok := tierModelFor(existing, tiers, "claude")
	if !ok {
		return doc
	}
	rest, end, imported := textedit.ClaudeFrontmatter(doc)
	if imported == nil {
		return doc
	}
	importedModel, _ := imported["model"].(string)
	if scoped, isMap := imported["model"].(map[string]any); isMap && len(scoped) == 1 {
		importedModel, _ = scoped["claude"].(string)
	}
	if importedModel != model || !jsonvalue.SameScalar(imported["effort"], effort) {
		return doc
	}
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(rest[:end]), &node); err != nil || len(node.Content) == 0 {
		return doc
	}
	mapping := node.Content[0]
	textedit.SetMappingValue(mapping, "model", existing["model"])
	if value, set := existing["effort"]; set {
		textedit.SetMappingValue(mapping, "effort", value)
	} else {
		textedit.RemoveMappingKey(mapping, "effort")
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(mapping); err != nil {
		return doc
	}
	if err := enc.Close(); err != nil {
		return doc
	}
	return "---\n" + buf.String() + rest[end+1:]
}
