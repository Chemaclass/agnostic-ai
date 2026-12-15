package importer

import (
	"path/filepath"
	"testing"
)

func TestFlatSkillPaths_SkipsMarkdownBundledWithAncestorSkill(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "ops", "SKILL.md"), "Operations.\n")
	scoped := filepath.Join(root, "ops", "references")
	writeFile(t, filepath.Join(scoped, "notes.md"), "Reference notes.\n")
	if got := flatSkillPaths(scoped, "ops/references"); len(got) != 0 {
		t.Errorf("bundled Markdown matched as a flat skill: %v", got)
	}
}
