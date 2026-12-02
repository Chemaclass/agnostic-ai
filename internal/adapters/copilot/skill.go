package copilot

import (
	"slices"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// skillFields are the portable SKILL.md fields Copilot reads beside name
// and description: `argument-hint` shows in the chat input, and
// `disable-model-invocation: true` leaves the skill to the `/` menu
// (code.visualstudio.com/docs/copilot/customization/agent-skills).
var skillFields = []string{"license", "argument-hint", "disable-model-invocation", "allowed-tools"}

// SkillMarkdown renders s with the fields Copilot reads.
func (Adapter) SkillMarkdown(s spec.Entry) string { return skillMarkdown(s) }

// sharedSkillMarkdown is the SKILL.md every target writing one folder
// agrees on.
func sharedSkillMarkdown(s spec.Entry) string { return emit.SkillMarkdown(s, target) }

// SkillAllowedTools translates only whole-tool pre-approvals. Removing a
// path or command pattern would approve more than the author requested.
func (Adapter) SkillAllowedTools(s spec.Entry) (mapped, skipped []string) {
	custom, _ := s.Meta["x-copilot"].(map[string]any)
	if _, set := custom["allowed-tools"]; set {
		return nil, nil
	}
	for _, name := range emit.ToolNames(s.Meta["allowed-tools"]) {
		var native string
		switch name {
		case "Read":
			native = "view"
		case "Grep":
			native = "grep"
		case "Bash":
			native = "bash"
		default:
			skipped = append(skipped, name)
			continue
		}
		if !slices.Contains(mapped, native) {
			mapped = append(mapped, native)
		}
	}
	return mapped, skipped
}

func skillMarkdown(s spec.Entry) string {
	return emit.SkillMarkdownWith(s, target, emit.SkillMarkdownOptions{
		Fields: skillFields,
		EditFields: func(resolved map[string]any) {
			delete(resolved, "allowed-tools")
			if tools, _ := (Adapter{}).SkillAllowedTools(s); len(tools) > 0 {
				resolved["allowed-tools"] = tools
			}
		},
	})
}

// writeSkillFolders writes skills into dir. A directory another target
// also writes gets the common SKILL.md, so the shared files agree.
func writeSkillFolders(sess *emit.Session, skills []spec.Entry, dir string, dryRun bool) error {
	render := skillMarkdown
	if sess.SkillsDirWrittenByOthers(dir, target) {
		render = sharedSkillMarkdown
	}
	for _, s := range skills {
		if err := sess.WriteSkillFolderWith(s, dir, render(s), dryRun); err != nil {
			return err
		}
	}
	return nil
}
