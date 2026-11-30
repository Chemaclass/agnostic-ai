package cursor

import (
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// emitSkill writes the native Cursor skill layout:
//
//	<skillsDir>/<name>/
//	  SKILL.md         (required, frontmatter `name` + `description` + body)
//	  <attached files> (any sibling files / subdirs from the source skill)
//
// Cursor discovers skills from `.cursor/skills/<name>/SKILL.md` (one
// folder per skill, the Agent Skills layout it shares with Claude and
// Codex) and supports bundled asset files, so the source skill folder
// propagates byte-for-byte. Beyond the two required fields, the
// Agent Skills `license` and the documented optional `paths`,
// `disable-model-invocation`, `icon`, `color`, and `metadata`
// frontmatter keys pass through when the spec
// declares them; arbitrary `x-cursor` keys pass through as well.
func emitSkill(sess *emit.Session, s spec.Entry, skillsDir string, dryRun bool) error {
	folder := filepath.Join(skillsDir, s.Name)
	path := filepath.Join(folder, "SKILL.md")
	sess.RecordEntryDestination(path, s)
	if err := sess.WriteFile(path, emit.WithHeader(skillMarkdown(s), emit.FormatMarkdown), dryRun); err != nil {
		return err
	}
	return sess.PropagateSkillAssets(s, folder, emit.SkipSKILLMd, dryRun)
}

func skillMarkdown(s spec.Entry) string {
	resolved := emit.ResolveMeta(s.Meta, target)
	desc, _ := resolved["description"].(string)
	if desc == "" {
		desc = s.Name
	}
	meta := map[string]any{
		"name":        s.Name,
		"description": desc,
	}
	keys := []string{"name", "description"}
	for _, k := range []string{"license", "paths", "disable-model-invocation", "icon", "color", "metadata"} {
		if v, ok := resolved[k]; ok {
			meta[k] = v
			keys = append(keys, k)
		}
	}
	exclude := append(append([]string(nil), keys...), "model", "effort")
	emit.MergeCustomTargetMeta(meta, &keys, s.Meta, target, exclude...)
	front := emit.FrontmatterOrdered(meta, keys)
	body := strings.TrimSpace(s.Body)
	if body == "" {
		return front + "\n"
	}
	return front + "\n" + body + "\n"
}

func (Adapter) SkillMarkdown(skill spec.Entry) string {
	return skillMarkdown(skill)
}
