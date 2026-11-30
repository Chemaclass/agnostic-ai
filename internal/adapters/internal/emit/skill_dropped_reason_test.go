package emit

import (
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/spec"
)

// Copilot documents `allowed-tools` in SKILL.md, so "the skill file has
// no allowed-tools field" was false. The note must name the way through.
func TestNoteDroppedSkillFields_CopilotAllowedToolsNamesTheOverride(t *testing.T) {
	buf := &strings.Builder{}
	prev := Warner()
	SetWarner(buf)
	t.Cleanup(func() { SetWarner(prev) })
	ResetCoverageNotes()
	t.Cleanup(ResetCoverageNotes)

	skill := spec.Entry{Kind: spec.KindSkill, Name: "img", Body: "Resize images.", Meta: map[string]any{
		"description": "Resize images", "allowed-tools": []any{"Bash", "Read"},
	}}
	plain := SkillFieldCoverage{Markdown: func(spec.Entry) string { return "---\nname: img\ndescription: Resize images\n---\n" }}
	NoteDroppedSkillFields("copilot", []spec.Entry{skill}, plain)
	FlushCoverageNotes()
	got := buf.String()
	if strings.Contains(got, "has no allowed-tools field") || !strings.Contains(got, "x-copilot.allowed-tools") {
		t.Errorf("want the note to name x-copilot.allowed-tools, got: %s", got)
	}
}
