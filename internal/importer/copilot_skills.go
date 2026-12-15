package importer

import (
	"fmt"
	"path/filepath"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/textedit"
)

func (im Importer) importCopilotSkills(root string, src config.Sources, cfg *config.Config) (int, error) {
	dirs := copilotSkillsDirs
	if cfg != nil && cfg.Outputs["copilot"].SkillsDir != "" {
		dirs = append([]string{cfg.Outputs["copilot"].SkillsDir}, dirs...)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return 0, fmt.Errorf("resolve %s: %w", root, err)
	}
	original := im.importOriginalSourcePath(absRoot)
	writers := map[string][]string{}
	for dir, owners := range adapters.SkillDirectoryWriters(cfg) {
		key := config.ProjectPathKey(original, dir)
		writers[key] = append(writers[key], owners...)
	}
	seen := map[string]bool{}
	total := 0
	for _, dir := range dirs {
		path := filepath.Join(root, dir)
		if filepath.IsAbs(dir) {
			var inside bool
			path, _, inside = im.importProjectSourcePath(root, dir)
			if !inside {
				return 0, fmt.Errorf("refusing to import skills folder outside the project or inside .git: %s", dir)
			}
		}
		fields := copilotSkillFields
		owners := writers[config.ProjectPathKey(original, dir)]
		slices.Sort(owners)
		if !slices.ContainsFunc(owners, func(writer string) bool { return writer != "copilot" }) {
			fields.preserve = preserveCopilotSkillTools
		} else {
			fields.preserve = func(existing, imported *yaml.Node) {
				preserveCopilotSkillOwners(existing, imported, owners)
			}
		}
		n, err := im.importSkillFoldersWith(root, path, im.importSourcePath(root, src.Skills), skillFolderImportOpts{
			SkipNames: seen, Fields: &fields, TransformSkill: func(data []byte) ([]byte, error) {
				return scopeCopilotSkillFields(data, owners)
			},
		})
		if err != nil {
			return 0, err
		}
		total += n
	}
	return total, nil
}

// The native file already gives its pre-approvals to Copilot and any
// other target writing that directory. Keep their exact names for each.
func scopeCopilotSkillFields(data []byte, owners []string) ([]byte, error) {
	const key = "allowed-tools"
	mapping, rest, ok := textedit.FrontmatterNode(data)
	if !ok {
		return data, nil
	}
	if err := expandYAMLAliases(mapping); err != nil {
		return nil, err
	}
	value := textedit.MappingValue(mapping, key)
	if value == nil {
		return data, nil
	}
	textedit.RemoveMappingKey(mapping, key)
	setScopedKey(mapping, key, "copilot", value)
	for _, owner := range owners {
		if owner != "copilot" {
			setScopedKey(mapping, key, owner, detachImportOverride(value))
		}
	}
	return encodeFrontmatter(mapping, rest, "copilot")
}

// Update only the grant in each other writer's override. A deleted
// override must not expose grants from a portable list on the next sync.
func preserveCopilotSkillOwners(existing, imported *yaml.Node, owners []string) {
	const key = "allowed-tools"
	for _, owner := range owners {
		if owner == "copilot" {
			continue
		}
		block := "x-" + owner
		prior := textedit.MappingValue(existing, block)
		hadGrant := textedit.MappingValue(prior, key) != nil
		value := textedit.MappingValue(textedit.MappingValue(imported, block), key)
		if value != nil {
			if prior != nil {
				removeScopedKeys(existing, block, key)
				setScopedKey(existing, key, owner, value)
				textedit.RemoveMappingKey(imported, block)
			}
			continue
		}
		removeScopedKeys(existing, block, key)
		if !hadGrant && (len(owners) != 1 || portableSkillGrant(existing, owner) == nil) {
			continue
		}
		if len(owners) == 1 {
			// Copilot also reads this sole writer's native file.
			preserveCopilotSkillTools(existing, imported)
		}
		if textedit.MappingValue(existing, key) != nil {
			markKeyDeleted(existing, key, owner)
		}
	}
}

// A generated list needs no override on import. Removing it in the native
// file revokes the approval for Copilot while keeping other tools' grants.
func preserveCopilotSkillTools(existing, imported *yaml.Node) {
	const key = "allowed-tools"
	want := portableSkillGrant(existing, "copilot")
	if want == nil {
		return
	}
	native := textedit.MappingValue(textedit.MappingValue(imported, "x-copilot"), key)
	if native == nil {
		markKeyDeleted(imported, key, "copilot")
		return
	}
	if textedit.MappingValue(textedit.MappingValue(existing, "x-copilot"), key) == nil && sameYAMLValue(want, native) {
		removeScopedKeys(imported, "x-copilot", key)
	}
}

// A missing native field is a deletion only when the dedicated renderer
// would have written the portable grant.
func portableSkillGrant(existing *yaml.Node, target string) *yaml.Node {
	const key = "allowed-tools"
	portable := textedit.MappingValue(existing, key)
	var raw any
	if portable == nil || portable.Decode(&raw) != nil {
		return nil
	}
	skill := spec.Entry{Kind: spec.KindSkill, Meta: map[string]any{key: raw}}
	skill, problem := skill.NativeAllowedToolsFor(target)
	if problem != "" {
		return nil
	}
	body, err := adapters.RenderSkillMarkdown(target, skill, false, adapters.DiscardNotes)
	if err != nil {
		return nil
	}
	meta, _, _ := textedit.FrontmatterNode([]byte(body))
	return textedit.MappingValue(meta, key)
}
