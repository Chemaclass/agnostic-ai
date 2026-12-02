package qwen

import (
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// skillFields are the portable SKILL.md keys Qwen Code reads as written
// (qwenlm.github.io/qwen-code-docs/en/users/features/skills/). It reads
// `allowedTools` as a permission grant and ignores `allowed-tools`, so
// that one stays out.
var skillFields = []string{"license", "paths", "disable-model-invocation", "user-invocable"}

// sharedSkillFields is what Qwen writes into a skills folder another
// target writes too, where every writer must agree on the bytes.
var sharedSkillFields = []string{"license"}

func (Adapter) SkillMarkdown(skill spec.Entry) string {
	return skillMarkdown(skill, skillFields)
}

func sharedSkillMarkdown(skill spec.Entry) string {
	return skillMarkdown(skill, sharedSkillFields)
}

func skillMarkdown(skill spec.Entry, fields []string) string {
	return emit.SkillMarkdownWith(skill, target, emit.SkillMarkdownOptions{
		Fields: fields, ExcludeCustom: fields, KeepNativeModel: true,
		EditFields: func(resolved map[string]any) {
			// Qwen requires a list even when the spec uses comma-separated paths.
			if globs := spec.GlobList(resolved["paths"]); len(globs) > 0 {
				resolved["paths"] = globs
			} else {
				delete(resolved, "paths")
			}
		},
	})
}
