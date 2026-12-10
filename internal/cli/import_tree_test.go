package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const importTreeTestConfig = "version: 1\nsources:\n  rules: .agnostic-ai/rules\n  agents: .agnostic-ai/agents\n  skills: .agnostic-ai/skills\n  hooks: .agnostic-ai/hooks\n  mcps: .agnostic-ai/mcps\n  commands: .agnostic-ai/commands\ntargets: [codex, cursor, windsurf, gemini]\n"

// importTreeProject builds a git repository holding the project's own
// config plus copies that are not the project's: a gitignored clone, a
// gitignored agent worktree without its .git, a nested repository that
// is not ignored, and packages in a node_modules git does not ignore.
func importTreeProject(t *testing.T) string {
	t.Helper()
	dir, _ := gitRepo(t)
	testutil.Chdir(t, dir)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), importTreeTestConfig)
	writeFile(t, filepath.Join(dir, ".gitignore"), "/other-repo/\n/.claude/worktrees/\n")
	skill := func(rel string) {
		name := filepath.Base(rel)
		writeFile(t, filepath.Join(dir, rel, "SKILL.md"), "---\nname: "+name+"\ndescription: Test.\n---\n\nBody.\n")
	}
	skill(".cursor/skills/real")
	skill("services/api/.cursor/skills/scoped")
	writeFile(t, filepath.Join(dir, "services/api/AGENTS.md"), "# API\n\nUse integer minor units.\n")

	writeFile(t, filepath.Join(dir, "other-repo/AGENTS.md"), "# Other repo\n\nRules for another repository.\n")
	skill(".claude/worktrees/w1/.cursor/skills/leaked")
	writeFile(t, filepath.Join(dir, ".claude/worktrees/w1/services/api/AGENTS.md"), "# Worktree\n\nLeaked copy.\n")

	writeFile(t, filepath.Join(dir, "clone/.git"), "gitdir: /elsewhere\n")
	writeFile(t, filepath.Join(dir, "clone/AGENTS.md"), "# Clone\n\nNested repository.\n")
	skill("clone/.cursor/skills/cloned")
	writeFile(t, filepath.Join(dir, "clone/.devin/rules/cloned.md"), "Nested repository rule.\n")
	writeFile(t, filepath.Join(dir, "clone/GEMINI.md"), "# Clone\n\nNested repository.\n")
	writeFile(t, filepath.Join(dir, "other-repo/GEMINI.md"), "# Other\n\nIgnored.\n")
	writeFile(t, filepath.Join(dir, "other-repo/.devin/rules/other.md"), "Ignored rule.\n")

	for _, pkg := range []string{"node_modules/pkg", "services/web/node_modules/@scope/pkg"} {
		skill(pkg + "/.cursor/skills/packaged")
		writeFile(t, filepath.Join(dir, pkg, "AGENTS.md"), "# Package\n\nPackage rules.\n")
		writeFile(t, filepath.Join(dir, pkg, "GEMINI.md"), "# Package\n\nPackage rules.\n")
		writeFile(t, filepath.Join(dir, pkg, ".devin/rules/packaged.md"), "Package rules.\n")
	}
	return dir
}

// specFilesUnder lists every file below dir, slash-form and relative to it.
func specFilesUnder(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

func assertNoForeignImport(t *testing.T, paths []string, contents map[string]string) {
	t.Helper()
	for _, p := range paths {
		for _, leak := range []string{"leaked", "cloned", ".claude/worktrees", "other", "packaged", "node_modules"} {
			if strings.Contains(p, leak) {
				t.Errorf("imported %s from a directory that is not the project's", p)
			}
		}
	}
	for p, body := range contents {
		for _, leak := range []string{"other-repo", "Rules for another repository", "Nested repository", "Leaked copy", "Ignored", "Package rules"} {
			if strings.Contains(body, leak) {
				t.Errorf("%s holds %q from a directory that is not the project's", p, leak)
			}
		}
	}
}

func TestImport_SkipsGitignoredDirectoriesAndNestedRepositories(t *testing.T) {
	dir := importTreeProject(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "codex", "cursor", "windsurf", "gemini"})
	_ = captureStdout(t, func() {
		if err := root.Execute(); err != nil {
			t.Fatalf("import: %v", err)
		}
	})

	src := filepath.Join(dir, ".agnostic-ai")
	paths := specFilesUnder(t, src)
	contents := map[string]string{}
	for _, p := range paths {
		data, err := os.ReadFile(filepath.Join(src, p))
		if err != nil {
			t.Fatal(err)
		}
		contents[p] = string(data)
	}
	assertNoForeignImport(t, paths, contents)
	for _, want := range []string{"skills/real/SKILL.md", "skills/services/api/scoped/SKILL.md"} {
		if _, ok := contents[want]; !ok {
			t.Errorf("missing %s, got %v", want, paths)
		}
	}
	found := false
	for _, body := range contents {
		if strings.Contains(body, "Use integer minor units.") {
			found = true
		}
	}
	if !found {
		t.Errorf("services/api/AGENTS.md was not imported, got %v", paths)
	}
}

func TestImport_DryRunListsNothingFromGitignoredDirectoriesOrNestedRepositories(t *testing.T) {
	importTreeProject(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "codex", "cursor", "windsurf", "gemini", "--dry-run"})
	stdout := captureStdout(t, func() {
		if err := root.Execute(); err != nil {
			t.Fatalf("import --dry-run: %v", err)
		}
	})

	var paths []string
	for line := range strings.SplitSeq(stdout, "\n") {
		if p, ok := strings.CutPrefix(strings.TrimSpace(line), "would write "); ok {
			paths = append(paths, filepath.ToSlash(p))
		}
	}
	assertNoForeignImport(t, paths, nil)
	if !slices.Contains(paths, ".agnostic-ai/skills/real/SKILL.md") {
		t.Errorf("dry-run lost the project's own skill:\n%s", stdout)
	}
}

// A project that ignores its generated output, as the managed .gitignore
// block does, still imports it when asked: at the root and in a scope.
func TestImport_ReadsGitignoredToolFoldersAtTheRootAndInScopes(t *testing.T) {
	dir, _ := gitRepo(t)
	testutil.Chdir(t, dir)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), importTreeTestConfig)
	writeFile(t, filepath.Join(dir, ".gitignore"),
		"/.cursor/\n/services/api/AGENTS.md\n/services/api/.cursor/skills/scoped/\n/services/api/.devin/rules/\n")
	skill := "---\nname: %s\ndescription: Test.\n---\n\nBody.\n"
	writeFile(t, filepath.Join(dir, ".cursor/skills/real/SKILL.md"), strings.ReplaceAll(skill, "%s", "real"))
	writeFile(t, filepath.Join(dir, "services/api/.cursor/skills/scoped/SKILL.md"), strings.ReplaceAll(skill, "%s", "scoped"))
	writeFile(t, filepath.Join(dir, "services/api/AGENTS.md"), "# API\n\nUse integer minor units.\n")
	writeFile(t, filepath.Join(dir, "services/api/.devin/rules/money.md"), "Round half to even.\n")
	writeFile(t, filepath.Join(dir, "services/api/main.go"), "package main\n")

	root := NewRootCmd("test")
	root.SetArgs([]string{"import", "cursor", "codex", "windsurf"})
	_ = captureStdout(t, func() {
		if err := root.Execute(); err != nil {
			t.Fatalf("import: %v", err)
		}
	})
	src := filepath.Join(dir, ".agnostic-ai")
	for _, want := range []string{"skills/real/SKILL.md", "skills/services/api/scoped/SKILL.md", "rules/services/api/money.md"} {
		if _, err := os.Stat(filepath.Join(src, want)); err != nil {
			t.Errorf("gitignored generated output not imported: %v", err)
		}
	}
	found := false
	for _, p := range specFilesUnder(t, filepath.Join(src, "rules")) {
		data, _ := os.ReadFile(filepath.Join(src, "rules", p))
		found = found || strings.Contains(string(data), "Use integer minor units.")
	}
	if !found {
		t.Error("gitignored services/api/AGENTS.md not imported")
	}
}

// Sync ignores its scoped output through the managed .gitignore block;
// importing it back must still find every scoped spec.
func TestImport_ReadsScopedOutputTheManagedGitignoreBlockIgnores(t *testing.T) {
	dir, _ := gitRepo(t)
	testutil.Chdir(t, dir)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"),
		"version: 1\nsources:\n  rules: .agnostic-ai/rules\n  agents: .agnostic-ai/agents\n  skills: .agnostic-ai/skills\n  hooks: .agnostic-ai/hooks\n  mcps: .agnostic-ai/mcps\n  commands: .agnostic-ai/commands\ntargets: [cursor]\ngitignore:\n  enabled: true\n")
	writeFile(t, filepath.Join(dir, "services/api/main.go"), "package main\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai/skills/services/api/review/SKILL.md"),
		"---\nname: review\ndescription: Review API changes.\n---\n\nCheck the money math.\n")

	run := func(args ...string) {
		t.Helper()
		root := NewRootCmd("test")
		root.SetArgs(args)
		_ = captureStdout(t, func() {
			if err := root.Execute(); err != nil {
				t.Fatalf("%v: %v", args, err)
			}
		})
	}
	run("sync")
	ignore, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil || !strings.Contains(string(ignore), "services/api/.cursor") {
		t.Fatalf("sync did not ignore the scoped output (%v):\n%s", err, ignore)
	}
	if err := os.RemoveAll(filepath.Join(dir, ".agnostic-ai/skills")); err != nil {
		t.Fatal(err)
	}
	run("import", "cursor")
	if _, err := os.Stat(filepath.Join(dir, ".agnostic-ai/skills/services/api/review/SKILL.md")); err != nil {
		t.Errorf("scoped skill the managed block ignores was not imported back: %v", err)
	}
}

func TestImportTree_ParallelWalksKeepTheirOwnIgnoreDecisions(t *testing.T) {
	checkRoot := func(kept, ignored string) {
		t.Run(kept, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			const nativeDir = ".cursor/skills"
			for _, scope := range []string{kept, ignored} {
				if err := os.MkdirAll(filepath.Join(root, scope, nativeDir), 0o755); err != nil {
					t.Fatal(err)
				}
			}

			im := importer{tree: &importTree{root: root, ignored: map[string]bool{ignored: true}}}
			tree := im.importTreeFor(root)
			if tree.root != root || !tree.skipsDir(ignored) || tree.skipsDir(kept) {
				t.Errorf("tree for %s: root %s, skips %s = %v, skips %s = %v", root, tree.root, ignored, tree.skipsDir(ignored), kept, tree.skipsDir(kept))
			}
			dirs, err := im.findScopedSkillDirs(root, nativeDir)
			if err != nil {
				t.Fatal(err)
			}
			want := []scopedSkillDir{{path: filepath.Join(root, kept, nativeDir), scope: kept}}
			if !slices.Equal(dirs, want) {
				t.Errorf("scoped skill directories = %v, want %v", dirs, want)
			}
		})
	}
	checkRoot("app", "docs")
	checkRoot("docs", "app")
}
