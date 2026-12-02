package opencode

import (
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func (Adapter) SkillMarkdown(skill spec.Entry) string {
	return emit.SkillMarkdownWith(skill, target, emit.SkillMarkdownOptions{
		Fields: []string{"license", "disable-model-invocation", "metadata"},
	})
}
