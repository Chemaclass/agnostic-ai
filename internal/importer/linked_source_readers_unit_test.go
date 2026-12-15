package importer

import (
	"slices"
	"testing"
)

func TestSpecEntryFiles_LinkedSourceKeepsAssetProvenance(t *testing.T) {
	e, _ := linkedSourceSkill(t)
	got := newSpecFileLister(".").files(e, func(string) bool { return true })
	want := []string{"skill-link/SKILL.md", "skill-link/references/guide.txt"}
	if !slices.Equal(got, want) {
		t.Errorf("spec files = %v, want %v", got, want)
	}
}
