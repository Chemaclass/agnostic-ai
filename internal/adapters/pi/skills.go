package pi

import (
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

func (Adapter) SkillMarkdown(entry spec.Entry) string {
	return emit.SkillMarkdownWith(entry, target, emit.SkillMarkdownOptions{
		Fields:          []string{"license", "compatibility", "metadata", "allowed-tools", "disable-model-invocation"},
		OnlyNamedFields: true, KeepEmptyBodyLine: true,
	})
}

func writeSkills(sess *emit.Session, entries []spec.Entry, dir string, dryRun bool) error {
	for _, entry := range entries {
		if err := sess.WriteSkillFolderWith(entry, dir, (Adapter{}).SkillMarkdown(entry), dryRun); err != nil {
			return err
		}
	}
	return nil
}
