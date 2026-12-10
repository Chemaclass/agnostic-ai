package filealias

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestPathBelow_LexicalContainment(t *testing.T) {
	t.Parallel()
	base := filepath.Join("workspace", "project")
	cases := []struct {
		path  string
		below bool
	}{
		{".", true},
		{"..", false},
		{"../x", false},
		{"..x", true},
		{"a/..b", true},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			want := filepath.FromSlash(tc.path)
			rel, below := PathBelow(base, filepath.Join(base, want))
			if rel != want || below != tc.below {
				t.Errorf("PathBelow = %q, %t; want %q, %t", rel, below, want, tc.below)
			}
		})
	}
}

func TestPathBelow_RejectsAnotherWindowsVolume(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("Windows volume paths")
	}
	if rel, below := PathBelow("C:\\work", "D:\\work"); below {
		t.Errorf("path on another volume was accepted as %q", rel)
	}
}

func TestLexicallyUnder_MatchesOnlyPathsStrictlyInsideTheFolder(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("workspace", "skills")
	if !LexicallyUnder(filepath.Join(dir, "a", "SKILL.md"), dir) {
		t.Fatal("a file below the folder should be under it")
	}
	if LexicallyUnder(dir, dir) || LexicallyUnder(dir+"-other", dir) {
		t.Fatal("the folder itself and a sibling sharing its prefix should not be under it")
	}
}
