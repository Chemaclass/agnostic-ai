package cursor

import (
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
	return sess.WriteSkillFolderWith(s, skillsDir, skillMarkdown(s), dryRun)
}

func skillMarkdown(s spec.Entry) string {
	return emit.SkillMarkdownWith(s, target, emit.SkillMarkdownOptions{
		Fields: []string{"license", "paths", "disable-model-invocation", "icon", "color", "metadata"},
	})
}

func (Adapter) SkillMarkdown(skill spec.Entry) string {
	return skillMarkdown(skill)
}
