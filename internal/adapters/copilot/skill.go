package copilot

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// skillFields are the portable SKILL.md fields Copilot reads beside name
// and description: `argument-hint` shows in the chat input, and
// `disable-model-invocation: true` leaves the skill to the `/` menu
// (code.visualstudio.com/docs/copilot/customization/agent-skills).
var skillFields = []string{"license", "argument-hint", "disable-model-invocation"}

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
	resolved := emit.ResolveMeta(s.Meta, target)
	desc, _ := resolved["description"].(string)
	if desc == "" {
		desc = s.Name
	}
	meta := map[string]any{"name": s.Name, "description": desc}
	keys := []string{"name", "description"}
	for _, k := range skillFields {
		if v, ok := resolved[k]; ok {
			meta[k] = v
			keys = append(keys, k)
		}
	}
	if tools, _ := (Adapter{}).SkillAllowedTools(s); len(tools) > 0 {
		meta["allowed-tools"] = tools
		keys = append(keys, "allowed-tools")
	}
	emit.MergeCustomTargetMeta(meta, &keys, s.Meta, target, append(append([]string(nil), keys...), "model", "effort")...)
	front := emit.FrontmatterOrdered(meta, keys)
	body := strings.TrimSpace(s.Body)
	if body == "" {
		return front + "\n"
	}
	return front + "\n" + body + "\n"
}

// writeSkillFolders writes skills into dir. A directory another target
// also writes gets the common SKILL.md, so the shared files agree.
func writeSkillFolders(sess *emit.Session, skills []spec.Entry, dir string, dryRun bool) error {
	render := skillMarkdown
	if sess.SkillsDirWrittenByOthers(dir, target) {
		render = sharedSkillMarkdown
	}
	for _, s := range skills {
		folder := filepath.Join(dir, s.Name)
		path := filepath.Join(folder, "SKILL.md")
		sess.RecordEntryDestination(path, s)
		if err := sess.WriteFile(path, emit.WithHeader(render(s), emit.FormatMarkdown), dryRun); err != nil {
			return err
		}
		if err := sess.PropagateSkillAssets(s, folder, emit.SkipSKILLMd, dryRun); err != nil {
			return err
		}
	}
	return nil
}
