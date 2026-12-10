package filealias

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

func TestResolveSymlinks_ResolvesTheNearestExistingParent(t *testing.T) {
	t.Parallel()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(root, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	uncleanPath := strings.Join([]string{link, "missing", "..", "other"}, string(filepath.Separator))
	cases := map[string]string{
		link:                           real,
		filepath.Join(link, "missing"): filepath.Join(real, "missing"),
		filepath.Join(link, "missing", "deeper", "x"): filepath.Join(real, "missing", "deeper", "x"),
		uncleanPath:                        filepath.Join(real, "other"),
		filepath.Join(root, "absent", "x"): filepath.Join(root, "absent", "x"),
	}
	for in, want := range cases {
		if got := ResolveSymlinks(in); got != want {
			t.Errorf("ResolveSymlinks(%q) = %q, want %q", in, got, want)
		}
	}
}
