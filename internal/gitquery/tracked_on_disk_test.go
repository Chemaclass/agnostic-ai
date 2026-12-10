package gitquery

import (
	"os"
	"path/filepath"
	"testing"
)

func isTrackedOnDisk(t *testing.T, path string) bool {
	t.Helper()
	yes, err := TrackedOnDisk(path)
	if err != nil {
		t.Fatalf("TrackedOnDisk(%q): %v", path, err)
	}
	return yes
}

func TestTrackedOnDisk_AnswersForTheInnermostRepository(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	git(t, dir, "init", "-q", "pack")
	for _, name := range []string{"docs/kept.md", "docs/loose.md", "kept.md", "pack/docs/loose.md", "pack/kept.md"} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		must(t, os.MkdirAll(filepath.Dir(path), 0o755))
		must(t, os.WriteFile(path, []byte(name), 0o644))
	}
	git(t, dir, "add", "docs/kept.md", "kept.md")
	git(t, filepath.Join(dir, "pack"), "add", "kept.md")

	for name, want := range map[string]bool{
		"docs/kept.md":       true,
		"kept.md":            true,
		"pack/kept.md":       true,
		"docs/loose.md":      false,
		"pack/docs/loose.md": false,
		"docs/missing.md":    false,
	} {
		if got := isTrackedOnDisk(t, filepath.Join(dir, filepath.FromSlash(name))); got != want {
			t.Errorf("%s: tracked %v, want %v", name, got, want)
		}
	}
	outside := t.TempDir()
	if _, err := TrackedOnDisk(filepath.Join(outside, "kept.md")); err == nil && !inWorkTree(outside) {
		t.Error("outside a repository there is no index to answer")
	}
}

// Git on macOS looks a decomposed name up in its precomposed form, and
// a disk that ignores letter case opens a name the index spells another
// way, so the disk says whether an entry is the file.
func TestTrackedOnDisk_MatchesAnEntrySpelledAnotherWay(t *testing.T) {
	const decomposed, precomposed = "café.md", "café.md"
	for _, tc := range []struct{ label, folder, held, asked string }{
		{"decomposed entry", "docs", decomposed, precomposed},
		{"precomposed entry", "docs", precomposed, decomposed},
		{"decomposed folder", "résumé", "kept.md", "kept.md"},
		{"letter case", "docs", "Kept.md", "kept.md"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			Reset()
			t.Cleanup(Reset)
			dir := t.TempDir()
			git(t, dir, "init", "-q")
			git(t, dir, "config", "core.precomposeunicode", "true")
			git(t, dir, "config", "core.ignorecase", "false")
			held := filepath.Join(dir, tc.folder, tc.held)
			must(t, os.MkdirAll(filepath.Dir(held), 0o755))
			must(t, os.WriteFile(held, []byte("x"), 0o644))
			loose := filepath.Join(dir, tc.folder, "loose.md")
			must(t, os.WriteFile(loose, []byte("x"), 0o644))
			// The index keeps the name as written, as a clone does.
			git(t, dir, "-c", "core.precomposeunicode=false", "add", tc.folder+"/"+tc.held)

			if !isTrackedOnDisk(t, held) {
				t.Error("the entry as the index spells it is not tracked")
			}
			if isTrackedOnDisk(t, loose) {
				t.Error("a file the index does not hold is tracked")
			}
			asked := filepath.Join(dir, tc.folder, tc.asked)
			if _, err := os.Lstat(asked); err != nil {
				t.Skipf("the disk does not open %q as %q", tc.asked, tc.held)
			}
			if !isTrackedOnDisk(t, asked) {
				t.Errorf("%q is the tracked %q on this disk", tc.asked, tc.held)
			}
		})
	}
}

// A link is the entry the index holds for it, not the file it leads to.
func TestTrackedOnDisk_ComparesALinkNotItsTarget(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	must(t, os.WriteFile(filepath.Join(dir, "kept.md"), []byte("x"), 0o644))
	link := filepath.Join(dir, "linké.md")
	if err := os.Symlink("kept.md", link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	git(t, dir, "add", "kept.md")
	if isTrackedOnDisk(t, link) {
		t.Error("a loose link to a tracked file counts as tracked")
	}
	git(t, dir, "add", "linké.md")
	Reset()
	if !isTrackedOnDisk(t, link) {
		t.Error("a tracked link does not count as tracked")
	}
}

// An import preview asks about its copy as the project.
func TestTrackedOnDisk_AnswersForAProjectCopy(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	project := t.TempDir()
	git(t, project, "init", "-q")
	must(t, os.MkdirAll(filepath.Join(project, "docs"), 0o755))
	must(t, os.WriteFile(filepath.Join(project, "docs", "kept.md"), []byte("x"), 0o644))
	git(t, project, "add", "docs/kept.md")
	copyRoot := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(copyRoot, "docs"), 0o755))
	queries := (&Query{}).WithCopy(copyRoot, project)
	kept, err := queries.TrackedOnDisk(filepath.Join(copyRoot, "docs", "kept.md"))
	if err != nil || !kept {
		t.Errorf("tracked copy file = %v, %v; want true", kept, err)
	}
	added, err := queries.TrackedOnDisk(filepath.Join(copyRoot, "docs", "new.md"))
	if err != nil || added {
		t.Errorf("untracked copy file = %v, %v; want false", added, err)
	}
}

// A name with letters outside ASCII is compared with every entry at its
// depth, so the disk is asked about each entry once per run, not once
// per name: a pack can hold many such links in a large repository.
func TestTrackedOnDisk_AsksTheDiskAboutEachEntryOncePerRun(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	entries := []string{"a.md", "b.md", "c.md"}
	for _, name := range append([]string{"one\u00e9.md", "two\u00e9.md", "three\u00e9.md"}, entries...) {
		must(t, os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644))
	}
	git(t, dir, append([]string{"add"}, entries...)...)
	asked := 0
	lstatEntry = func(name string) (os.FileInfo, error) {
		asked++
		return os.Lstat(name)
	}
	t.Cleanup(func() { lstatEntry = os.Lstat })

	for _, name := range []string{"one\u00e9.md", "two\u00e9.md", "three\u00e9.md", "one\u00e9.md"} {
		if isTrackedOnDisk(t, filepath.Join(dir, name)) {
			t.Errorf("%s: a file the index does not hold is tracked", name)
		}
	}
	if asked != len(entries) {
		t.Errorf("the disk was asked about index entries %d times, want %d", asked, len(entries))
	}
}

func TestTrackedOnDisk_AnswerHoldsUntilReset(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	file := filepath.Join(dir, "kept.md")
	must(t, os.WriteFile(file, []byte("x"), 0o644))
	if isTrackedOnDisk(t, file) {
		t.Fatal("a file the index does not hold is tracked")
	}
	git(t, dir, "add", "kept.md")
	if isTrackedOnDisk(t, file) {
		t.Error("the answer changed within one run")
	}
	Reset()
	if !isTrackedOnDisk(t, file) {
		t.Error("the answer was kept past Reset")
	}
}
