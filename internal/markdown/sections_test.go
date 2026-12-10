package markdown

import "testing"

const listFence = "- Example\n\n    ~~~\n    @AGENTS.md\n  ~~~\n\n"

func TestFoldText_KeepsTheSectionAfterAListFence(t *testing.T) {
	const section = "## Code Review Rules\n\nCheck errors.\n"
	body := listFence + section
	got, added, _ := FoldText(body, body, section)
	if got != body || len(added) != 0 {
		t.Errorf("fold duplicated a section already present: %q, added %v", got, added)
	}
}
