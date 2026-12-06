package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// treeListing lists every entry under each root with its size, mode,
// modification time and content hash, or link target, one per line.
func treeListing(t *testing.T, roots ...string) []string {
	t.Helper()
	var lines []string
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			detail := ""
			switch {
			case info.Mode()&fs.ModeSymlink != 0:
				target, err := os.Readlink(path)
				if err != nil {
					return err
				}
				detail = "-> " + target
			case info.Mode().IsRegular():
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				sum := sha256.Sum256(data)
				detail = hex.EncodeToString(sum[:])
			}
			lines = append(lines, fmt.Sprintf("%s %d %s %d %s", path, info.Size(), info.Mode(), info.ModTime().UnixNano(), detail))
			return nil
		})
		if err != nil {
			t.Fatalf("list %s: %v", root, err)
		}
	}
	return lines
}

// The preview runs the real flow in a copy of the project; nothing outside
// that copy changes: not the project, its Git folder, the home or the
// personal memory store or the built-ins cache, though the real run
// writes to each (#4657).
func TestUseDryRun_ChangesNothingOutsideThePreviewCopy(t *testing.T) {
	for _, layout := range []string{"repository", "worktree"} {
		t.Run(layout, func(t *testing.T) {
			isolateGit(t)
			repoMemoryProject(t, true)
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
			t.Setenv("LocalAppData", filepath.Join(home, "cache"))
			cache, err := os.UserCacheDir()
			if err != nil {
				t.Fatal(err)
			}
			// The built-ins cache sits in the home, so the listing covers it.
			if err := os.MkdirAll(cache, 0o755); err != nil {
				t.Fatal(err)
			}
			project, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\nbuiltins: [memory]\ngitignore:\n  enabled: true\n")
			writeStore(t, filepath.Join(".agnostic-ai", "local", "memory"), map[string]string{"tabs.md": tabsFact})
			gitDir := filepath.Join(project, ".git")
			if layout == "worktree" {
				git(t, project, "add", "-A")
				git(t, project, "commit", "-q", "-m", "init")
				worktree := filepath.Join(t.TempDir(), "wt")
				git(t, project, "worktree", "add", "-q", worktree)
				writeStore(t, filepath.Join(worktree, ".agnostic-ai", "local", "memory"), map[string]string{"tabs.md": tabsFact})
				t.Chdir(worktree)
				project = worktree
			}
			store := memoryPaths(t)["personal"]
			agnosticHome := os.Getenv("AGNOSTIC_AI_HOME")
			roots := []string{project, gitDir, home, agnosticHome}
			if !strings.HasPrefix(store, agnosticHome) && !strings.HasPrefix(store, project) {
				roots = append(roots, store)
			}
			if out, err := exec.Command("git", "-C", project, "status", "--porcelain").CombinedOutput(); err != nil {
				t.Fatalf("git status: %v\n%s", err, out)
			}
			before := treeListing(t, roots...)

			out, err := useOutput(t, "use", "--dry-run", "claude", "gemini")
			if err != nil {
				t.Fatalf("use --dry-run: %v\n%s", err, out)
			}

			if after := treeListing(t, roots...); !slices.Equal(after, before) {
				t.Errorf("the dry run changed files outside its copy:\n%s", listingDiff(before, after))
			}
			if !strings.Contains(out, "would seed personal memory") || !strings.Contains(out, ".git/info/exclude") {
				t.Fatalf("the layout plans no write outside the project:\n%s", out)
			}
			t.Logf("dry run:\n%s", out)
			if out, err := useOutput(t, "use", "claude", "gemini"); err != nil {
				t.Fatalf("use: %v\n%s", err, out)
			}
			if _, err := os.Stat(filepath.Join(cache, "agnostic-ai", "builtins")); err != nil {
				t.Errorf("the real run left the built-ins cache empty: %v", err)
			}
			after := treeListing(t, roots...)
			if slices.Equal(after, before) {
				t.Error("the real run changed nothing either; the layout proves nothing")
			}
			t.Logf("real run changed:\n%s", listingDiff(before, after))
		})
	}
}

// listingDiff names the lines only one listing holds.
func listingDiff(before, after []string) string {
	var b strings.Builder
	for _, line := range before {
		if !slices.Contains(after, line) {
			b.WriteString("- " + line + "\n")
		}
	}
	for _, line := range after {
		if !slices.Contains(before, line) {
			b.WriteString("+ " + line + "\n")
		}
	}
	return b.String()
}

// The pass in the preview copy finds the project's personal block in
// info/exclude under the project's name, so a block the run leaves as it
// is plans no change (#4657).
func TestUseDryRun_PlansNoChangeToAPersonalBlockTheRunKeeps(t *testing.T) {
	isolateGit(t)
	dir, _ := useDryRunProject(t)
	gitInit(t, dir)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\ngitignore:\n  enabled: true\n")
	writeFile(t, "agnostic-ai.local.yaml", "builtins: [memory]\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n")
	if out, err := useOutput(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	exclude := filepath.Join(dir, ".git", "info", "exclude")
	before, _ := os.ReadFile(exclude)
	if !strings.Contains(string(before), "agnostic-ai (personal)") {
		t.Skipf("the sync wrote no personal block:\n%s", before)
	}

	out, err := useOutput(t, "use", "--dry-run", "codex")
	if err != nil {
		t.Fatalf("use --dry-run: %v\n%s", err, out)
	}
	if out, err := useOutput(t, "use", "codex"); err != nil {
		t.Fatalf("use: %v\n%s", err, out)
	}
	after, _ := os.ReadFile(exclude)
	if planned := strings.Contains(out, "would change .git/info/exclude"); planned != (string(after) != string(before)) {
		t.Errorf("the plan says info/exclude changes: %v; the real run changed it: %v\n%s\nbefore:\n%s\nafter:\n%s", planned, string(after) != string(before), out, before, after)
	}
	again, err := useOutput(t, "use", "--dry-run", "codex")
	if err != nil {
		t.Fatalf("use --dry-run again: %v\n%s", err, again)
	}
	if strings.Contains(again, "info/exclude") {
		t.Errorf("a run with nothing to change plans an info/exclude change:\n%s", again)
	}
}

// A writer of the sync pass that leads outside the project fails the
// preview instead of writing: here a planted one, the managed .gitignore
// writer aimed at an outside folder, which the real run lets write (#4657).
func TestUseDryRun_RefusesAWriteThatLeadsOutsideThePreviewCopy(t *testing.T) {
	isolateGit(t)
	dir, _ := useDryRunProject(t)
	gitInit(t, dir)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n")
	outside := t.TempDir()
	planted := filepath.Join(outside, ".gitignore")
	flush := flushOutputs
	t.Cleanup(func() { flushOutputs = flush })
	flushOutputs = func(paths []string) error {
		if err := ensureManagedGitignore(outside); err != nil {
			return err
		}
		return flush(paths)
	}

	out, err := useOutput(t, "use", "--dry-run", "codex")
	if err == nil || !strings.Contains(err.Error(), "outside the preview copy") {
		t.Fatalf("the dry run ends with %v, want a refusal of the write outside its copy\n%s", err, out)
	}
	if !strings.Contains(err.Error(), planted) && !strings.Contains(err.Error(), ".gitignore") {
		t.Errorf("the refusal does not name the path: %v", err)
	}
	if _, err := os.Lstat(planted); err == nil {
		t.Fatalf("the dry run wrote %s", planted)
	}
	if out, err := useOutput(t, "use", "codex"); err != nil {
		t.Fatalf("use: %v\n%s", err, out)
	}
	if _, err := os.Lstat(planted); err != nil {
		t.Errorf("the planted writer wrote nothing in the real run either; the test proves nothing: %v", err)
	}
}
