package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// treeState records each entry below root by path: its kind and mode,
// its size, its change time and the hash of a file's bytes or a link's
// target (a folder on Windows: its mode only). A folder the user cannot read counts by its name and mode.
func treeState(t *testing.T, root string) map[string]string {
	t.Helper()
	state := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if err != nil {
			if errors.Is(err, fs.ErrPermission) && d != nil && d.IsDir() {
				state[rel] += " unreadable"
				return fs.SkipDir
			}
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		line := fmt.Sprintf("%v %d %d", info.Mode(), info.Size(), info.ModTime().UnixNano())
		// Windows moves a folder's write time late, after the run ends,
		// so a folder counts there by its name and mode; its entries
		// still count by size, time and hash.
		if runtime.GOOS == "windows" && info.IsDir() {
			line = info.Mode().String()
		}
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			line += " -> " + target
		case info.Mode().IsRegular() && info.Mode().Perm()&0o400 != 0:
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			line += " " + hex.EncodeToString(sum[:])
		}
		state[rel] = line
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func diffTreeState(before, after map[string]string) []string {
	var changed []string
	for p, v := range before {
		if got, ok := after[p]; !ok {
			changed = append(changed, "removed "+p)
		} else if got != v {
			changed = append(changed, "changed "+p+": "+v+" => "+got)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			changed = append(changed, "added "+p)
		}
	}
	return changed
}

// A preview runs the real command in a copy of the project that holds
// some folder links as links to the folders they lead to. No preview may
// change a file there, nor in the project, its Git folder, or an ignored
// folder it links to, even where the real run would write through such a
// link (#4597, #4617). It ends as the real run does, which writes in a
// second copy of the layout.
func TestPreviews_WriteNothingThroughAFolderLink(t *testing.T) {
	layouts := []struct {
		name, config string
		// targets replaces the nine targets where some pair of them
		// refuses the layout on its own.
		targets string
		build   func(t *testing.T, root, outside string)
	}{
		{name: "tool folder, ignored folder and spec folder linked", build: func(t *testing.T, root, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(outside, "cursor", "rules", "c.mdc"), "---\nalwaysApply: true\n---\nOutside cursor rule.\n")
			writeFile(t, filepath.Join(outside, "cursor", "skills", "cs", "SKILL.md"), "---\nname: cs\ndescription: d\n---\nOutside skill.\n")
			linkFolder(t, filepath.Join(root, ".cursor"), filepath.Join(outside, "cursor"))
			writeFile(t, filepath.Join(root, "ignored", "prompts", "rev.md"), "Review prompt.\n")
			linkFolder(t, filepath.Join(root, "prompts"), filepath.Join(root, "ignored", "prompts"))
			writeFile(t, filepath.Join(root, ".kiro", "agents", "rev.json"), "{\"name\":\"rev\",\"description\":\"d\",\"prompt\":\"file://../../prompts/rev.md\"}\n")
			writeFile(t, filepath.Join(outside, "rules", "foo.md"), "Old rule foo.\n")
			linkFolder(t, filepath.Join(root, ".agnostic-ai", "rules"), filepath.Join(outside, "rules"))
			writeFile(t, filepath.Join(root, ".claude", "rules", "foo.md"), "Native rule foo.\n")
			writeFile(t, filepath.Join(root, ".claude", "rules", "bar.md"), "Native rule bar.\n")
		}},
		{name: "skill destination behind a link", build: func(t *testing.T, root, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(outside, "skills", "s", "SKILL.md"), "---\nname: s\ndescription: d\n---\nOld skill.\n")
			linkFolder(t, filepath.Join(root, ".agnostic-ai", "skills"), filepath.Join(outside, "skills"))
			for _, tool := range []string{".claude", ".cursor", ".agents", ".gemini"} {
				writeFile(t, filepath.Join(root, tool, "skills", "s", "SKILL.md"), "---\nname: s\ndescription: d\n---\nNative skill.\n")
				writeFile(t, filepath.Join(root, tool, "skills", "n", "SKILL.md"), "---\nname: n\ndescription: d\n---\nNew skill.\n")
			}
		}},
		{name: "whole spec folder linked out", build: func(t *testing.T, root, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(outside, "specs", "AGNOSTIC_AI.md"), "# Old\n")
			linkFolder(t, filepath.Join(root, ".agnostic-ai"), filepath.Join(outside, "specs"))
			writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "Native rule.\n")
			writeFile(t, filepath.Join(root, ".claude", "skills", "s", "SKILL.md"), "---\nname: s\ndescription: d\n---\nNative skill.\n")
		}},
		{name: "rule scope behind a link to an ignored folder", targets: "claude", build: func(t *testing.T, root, _ string) {
			t.Helper()
			writeFile(t, filepath.Join(root, ".agnostic-ai", "rules", "api.md"), "---\nscope: pkg/api\n---\nAPI rule.\n")
			writeFile(t, filepath.Join(root, ".agnostic-ai", "rules", "web", "w.md"), "Web rule.\n")
			writeFile(t, filepath.Join(root, "ignored", "pkg", "api", "keep.go"), "package api\n")
			writeFile(t, filepath.Join(root, "ignored", "web", "keep.go"), "package web\n")
			linkFolder(t, filepath.Join(root, "pkg"), filepath.Join(root, "ignored", "pkg"))
			linkFolder(t, filepath.Join(root, "web"), filepath.Join(root, "ignored", "web"))
			writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "Native rule.\n")
		}},
		{name: "rule paths behind a link to an ignored folder", targets: "claude, codex", build: func(t *testing.T, root, _ string) {
			t.Helper()
			writeFile(t, filepath.Join(root, ".agnostic-ai", "rules", "d.md"), "---\npaths: [\"docs/**\"]\n---\nDocs rule.\n")
			writeFile(t, filepath.Join(root, "ignored", "docs", "keep.md"), "Keep.\n")
			linkFolder(t, filepath.Join(root, "docs"), filepath.Join(root, "ignored", "docs"))
			writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "Native rule.\n")
		}},
		{name: "target block paths behind a link to an ignored folder", targets: "claude, codex", build: func(t *testing.T, root, _ string) {
			t.Helper()
			writeFile(t, filepath.Join(root, ".agnostic-ai", "rules", "d.md"), "---\nx-codex:\n  globs: \"docs/**\"\n---\nDocs rule.\n")
			writeFile(t, filepath.Join(root, "ignored", "docs", "keep.md"), "Keep.\n")
			linkFolder(t, filepath.Join(root, "docs"), filepath.Join(root, "ignored", "docs"))
			writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "Native rule.\n")
		}},
		{name: "linked rules folder scoping through a link to an ignored folder", targets: "claude", build: func(t *testing.T, root, _ string) {
			t.Helper()
			writeFile(t, filepath.Join(root, "shared", "rules", "d.md"), "---\nscope: docs\n---\nDocs rule.\n")
			linkFolder(t, filepath.Join(root, ".agnostic-ai", "rules"), filepath.Join(root, "shared", "rules"))
			writeFile(t, filepath.Join(root, "ignored", "docs", "keep.md"), "Keep.\n")
			linkFolder(t, filepath.Join(root, "docs"), filepath.Join(root, "ignored", "docs"))
			writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "Native rule.\n")
		}},
		{name: "source folder named in another case than its link", config: "sources:\n  rules: docs/rules\n", build: func(t *testing.T, root, outside string) {
			t.Helper()
			linkFolder(t, filepath.Join(root, "DOCS"), filepath.Join(outside, "docs"))
			writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "Native rule.\n")
		}},
		{name: "ignore file behind a link to an ignored folder", config: "gitignore:\n  enabled: true\n  path: sub/.gitignore\n", build: func(t *testing.T, root, _ string) {
			t.Helper()
			writeFile(t, filepath.Join(root, "ignored", "sub", "keep.md"), "Keep.\n")
			linkFolder(t, filepath.Join(root, "sub"), filepath.Join(root, "ignored", "sub"))
			writeFile(t, filepath.Join(root, ".claude", "rules", "r.md"), "Native rule.\n")
		}},
	}
	tools := []string{"claude", "cursor", "codex", "gemini", "kiro", "goose", "windsurf", "copilot", "kimi"}
	for _, layout := range layouts {
		build := func(t *testing.T) (base string) {
			t.Helper()
			base = t.TempDir()
			root, outside := filepath.Join(base, "project"), filepath.Join(base, "outside")
			gitInit(t, root)
			targets := layout.targets
			if targets == "" {
				targets = "claude, cursor, codex, gemini, kiro, goose, windsurf, copilot, kimi"
			}
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: ["+targets+"]\n"+layout.config)
			writeFile(t, filepath.Join(root, ".gitignore"), "ignored/\n")
			writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
			layout.build(t, root, outside)
			testutil.Chdir(t, root)
			return base
		}
		for _, tool := range tools {
			t.Run(layout.name+" "+tool, func(t *testing.T) {
				testutil.SymlinkOrSkip(t, "x", filepath.Join(t.TempDir(), "probe"))
				silence(t)
				isolateGit(t)
				t.Setenv("HOME", t.TempDir())
				t.Setenv("AGNOSTIC_AI_HOME", "")
				// A preview changes nothing, so the three share one layout.
				base := build(t)
				for _, args := range [][]string{
					{"import", tool, "--dry-run", "--diff"},
					{"import", tool, "--dry-run", "--diff", "--overwrite"},
					{"use", tool, "--dry-run"},
				} {
					testutil.Chdir(t, filepath.Join(base, "project"))
					before := treeState(t, base)
					var previewErr error
					_ = captureStdout(t, func() {
						_, previewErr = runCLI(t, args...)
					})
					if changed := diffTreeState(before, treeState(t, base)); len(changed) > 0 {
						t.Errorf("%s changed files:\n  %s", strings.Join(args, " "), strings.Join(changed, "\n  "))
					}
					build(t)
					var realErr error
					_ = captureStdout(t, func() {
						_, realErr = runCLI(t, realRunArgs(args)...)
					})
					if (previewErr == nil) != (realErr == nil) {
						t.Errorf("%s ends with %v, the real run with %v", strings.Join(args, " "), previewErr, realErr)
					}
				}
			})
		}
	}
}

// realRunArgs is args without the preview flags.
func realRunArgs(args []string) []string {
	var out []string
	for _, a := range args {
		if a != "--dry-run" && a != "--diff" {
			out = append(out, a)
		}
	}
	return out
}

func linkFolder(t *testing.T, at, to string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(to, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, relativeTo(t, at, to), at)
}
