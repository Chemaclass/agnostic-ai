package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// nativeLinkProject is a Git project whose .env Git ignores and holds the
// linked text, with a secret outside the project too.
func nativeLinkProject(t *testing.T) (root, secret string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("file links need privileges on Windows")
	}
	secret = outsideSecret(t)
	root = testutil.TempCwd(t)
	silence(t)
	isolateGit(t)
	gitInit(t, root)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex, cursor, gemini, copilot, cline]\n")
	writeFile(t, filepath.Join(root, ".gitignore"), ".env\n")
	writeFile(t, filepath.Join(root, ".env"), linkedMarker+"\n")
	return root, secret
}

// An import copies native files into the specs, which the next sync
// ships to every tool. A native file that is a link leading outside the
// project, into a Git folder, or to a file Git ignores stops the import,
// as sync stops on such a spec, and nothing of it reaches the specs
// (#4566).
func TestImport_StopsOnANativeFileLinkedWhereSyncRefuses(t *testing.T) {
	cases := []struct {
		name, source, link string
		// target is "env", "outside", or "git".
		target string
		native map[string]string
		// folder maps folder links to make, project-relative, to their
		// targets. named is the path the refusal names, when not link.
		folder map[string]string
		named  string
	}{
		{name: "claude entry file to an ignored file", source: "claude", link: "CLAUDE.md", target: "env"},
		{name: "claude entry file outside", source: "claude", link: "CLAUDE.md", target: "outside"},
		{name: "claude fallback entry file", source: "claude", link: "AGENTS.md", target: "env"},
		{name: "claude rule outside", source: "claude", link: ".claude/rules/r.md", target: "outside"},
		{name: "claude command to an ignored file", source: "claude", link: ".claude/commands/c.md", target: "env"},
		{name: "claude settings outside", source: "claude", link: ".claude/settings.json", target: "outside"},
		{name: "copilot agent under a linked parent folder", source: "copilot", link: "private/agents/a.agent.md", target: "env", folder: map[string]string{".github": "private"}, named: ".github/agents/a.agent.md", native: map[string]string{"private/copilot-instructions.md": "# Notes\n"}},
		{name: "claude rule under a linked folder", source: "claude", link: "docs/rules/r.md", target: "env", folder: map[string]string{".claude/rules": "docs/rules"}, named: ".claude/rules/r.md"},
		{name: "claude MCP file in the Git folder", source: "claude", link: ".mcp.json", target: "git"},
		{name: "codex entry file outside", source: "codex", link: "AGENTS.md", target: "outside"},
		{name: "codex nested entry file", source: "codex", link: "pkg/AGENTS.md", target: "env", native: map[string]string{"AGENTS.md": "# Root\n"}},
		{name: "cursor rule to an ignored file", source: "cursor", link: ".cursor/rules/r.mdc", target: "env"},
		{name: "gemini entry file in the Git folder", source: "gemini", link: "GEMINI.md", target: "git"},
		{name: "copilot prompt outside", source: "copilot", link: ".github/prompts/p.prompt.md", target: "outside", native: map[string]string{".github/copilot-instructions.md": "# Notes\n"}},
		{name: "cursor rules file to an ignored file", source: "cursor", link: ".cursorrules", target: "env", native: map[string]string{".cursor/rules/a.mdc": "Rule.\n"}},
		{name: "codex shared skill outside", source: "codex", link: ".agents/skills/s/SKILL.md", target: "outside", native: map[string]string{"AGENTS.md": "# Root\n"}},
		{name: "claude rule in another tool's folder", source: "cline", link: ".claude/skills/s/SKILL.md", target: "env", native: map[string]string{".clinerules/a.md": "Rule.\n"}},
	}
	for _, tc := range cases {
		for _, preview := range []bool{false, true} {
			name := tc.name
			if preview {
				name += " preview"
			}
			t.Run(name, func(t *testing.T) {
				root, secret := nativeLinkProject(t)
				for rel, body := range tc.native {
					writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), body)
				}
				target := map[string]string{
					"env":     filepath.Join(root, ".env"),
					"outside": secret,
					"git":     filepath.Join(root, ".git", "description"),
				}[tc.target]
				for rel, to := range tc.folder {
					dir := filepath.Join(root, filepath.FromSlash(rel))
					if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(to)), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
						t.Fatal(err)
					}
					testutil.SymlinkOrSkip(t, relativeTo(t, dir, filepath.Join(root, filepath.FromSlash(to))), dir)
				}
				if tc.target == "git" {
					writeFile(t, target, linkedMarker+"\n")
				}
				link := filepath.Join(root, filepath.FromSlash(tc.link))
				if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
					t.Fatal(err)
				}
				testutil.SymlinkOrSkip(t, relativeTo(t, link, target), link)

				args := []string{"import", tc.source}
				if preview {
					args = append(args, "--dry-run", "--diff")
				}
				var out string
				var err error
				printed := captureStdout(t, func() { out, err = runCLI(t, args...) })
				if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok {
					t.Fatalf("want a link refusal, got %v\n%s%s", err, out, printed)
				}
				named := tc.named
				if named == "" {
					named = tc.link
				}
				for _, want := range []string{filepath.FromSlash(named), filepath.Base(target)} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("the refusal does not name %s: %v", want, err)
					}
				}
				if strings.Contains(out+printed+err.Error(), linkedMarker) {
					t.Errorf("the import printed the linked text:\n%s%s%v", out, printed, err)
				}
				if specs := filepath.Join(root, config.SourceBaseDir); projectfs.DirExists(specs) {
					assertNoMarker(t, specs)
				}
			})
		}
	}
}

// A native file linked to another file of the project still imports.
func TestImport_FollowsANativeFileLinkedInsideTheProject(t *testing.T) {
	root, _ := nativeLinkProject(t)
	writeFile(t, filepath.Join(root, "docs", "claude.md"), "# Team notes\n\nKeep it short.\n")
	writeFile(t, filepath.Join(root, "docs", "rule.md"), "---\ndescription: Style.\n---\nUse tabs.\n")
	testutil.SymlinkOrSkip(t, filepath.Join("docs", "claude.md"), filepath.Join(root, "CLAUDE.md"))
	if err := os.MkdirAll(filepath.Join(root, ".claude", "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, filepath.Join("..", "..", "docs", "rule.md"), filepath.Join(root, ".claude", "rules", "style.md"))

	if out, err := runCLI(t, "import", "claude"); err != nil {
		t.Fatalf("import claude: %v\n%s", err, out)
	}
	if got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(importer.AgnosticMainFile))); err != nil || !strings.Contains(string(got), "Keep it short.") {
		t.Errorf("the linked entry file was not imported: %q, %v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(root, config.SourceBaseDir, "rules", "style.md")); err != nil || !strings.Contains(string(got), "Use tabs.") {
		t.Errorf("the linked rule was not imported: %q, %v", got, err)
	}
}

// A whole tool folder linked from elsewhere, such as dotfiles, is the
// folder the user chose: its files still import, the entry files the
// importer reads by name included.
func TestImport_FollowsAToolFolderLinkedFromOutside(t *testing.T) {
	withoutUserAllowList(t)
	root, _ := nativeLinkProject(t)
	dot := filepath.Join(t.TempDir(), "claude")
	writeFile(t, filepath.Join(dot, "README.md"), "# Claude helpers\n")
	writeFile(t, filepath.Join(dot, "rules", "r.md"), "---\ndescription: Style.\n---\nUse tabs.\n")
	testutil.SymlinkOrSkip(t, dot, filepath.Join(root, ".claude"))

	if out, err := runCLI(t, "import", "claude"); err != nil {
		t.Fatalf("import claude: %v\n%s", err, out)
	}
	if got, err := os.ReadFile(filepath.Join(root, config.SourceBaseDir, "rules", "r.md")); err != nil || !strings.Contains(string(got), "Use tabs.") {
		t.Errorf("a rule of the linked tool folder was not imported: %q, %v", got, err)
	}
}

// Below a tool folder, the check leaves out what the importer skips: a
// worktree checkout, with its installed packages linked anywhere.
func TestImport_IgnoresLinksInANestedRepositoryOfAToolFolder(t *testing.T) {
	root, secret := nativeLinkProject(t)
	writeFile(t, filepath.Join(root, "CLAUDE.md"), "# Notes\n")
	worktree := filepath.Join(root, ".claude", "worktrees", "feat")
	writeFile(t, filepath.Join(worktree, ".git"), "gitdir: elsewhere\n")
	link := filepath.Join(worktree, "node_modules", "f.js")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, secret, link)
	nested := filepath.Join(root, ".cursor", "pkg")
	writeFile(t, filepath.Join(nested, ".git"), "gitdir: elsewhere\n")
	testutil.SymlinkOrSkip(t, secret, filepath.Join(nested, "x.md"))

	for _, source := range []string{"claude", "cursor"} {
		if out, err := runCLI(t, "import", source); err != nil {
			t.Fatalf("import %s: %v\n%s", source, err, out)
		}
	}
}

// A refused link stops `import all` before any tool writes a spec, so no
// other tool's specs land beside a half import.
func TestImportAll_RefusedLinkStopsEveryTool(t *testing.T) {
	root, secret := nativeLinkProject(t)
	writeFile(t, filepath.Join(root, ".cursor", "rules", "c.mdc"), "---\ndescription: Cursor.\n---\nCursor rule.\n")
	link := filepath.Join(root, ".claude", "rules", "a.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, secret, link)

	var err error
	captureStdout(t, func() { _, err = runCLI(t, "import", "all") })
	if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok {
		t.Fatalf("want a link refusal, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, config.SourceBaseDir, "rules", "c.md")); !os.IsNotExist(err) {
		t.Errorf("import all wrote another tool's spec: %v", err)
	}
}

// A folder link may lead outside the project, but not into a Git folder,
// nor to a folder Git ignores, as a file link may not.
func TestImport_StopsOnAToolFolderLinkedIntoGitOrAnIgnoredFolder(t *testing.T) {
	for _, target := range []string{".git", "private"} {
		t.Run(target, func(t *testing.T) {
			root, _ := nativeLinkProject(t)
			writeFile(t, filepath.Join(root, ".gitignore"), ".env\nprivate/\n")
			writeFile(t, filepath.Join(root, target, "k.md"), "---\ndescription: K.\n---\n"+linkedMarker+"\n")
			writeFile(t, filepath.Join(root, "CLAUDE.md"), "# Notes\n")
			if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o755); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, filepath.Join("..", target), filepath.Join(root, ".claude", "commands"))

			_, err := runCLI(t, "import", "claude")
			if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok {
				t.Fatalf("want a link refusal, got %v", err)
			}
			if specs := filepath.Join(root, config.SourceBaseDir); projectfs.DirExists(specs) {
				assertNoMarker(t, specs)
			}
		})
	}
}

// Where the file system ignores case, a tool folder spelled `.Claude` is
// the one the importer reads, so its links are checked too.
func TestImport_ChecksAToolFolderSpelledInAnotherCase(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("the file system tells case apart")
	}
	root, secret := nativeLinkProject(t)
	writeFile(t, filepath.Join(root, "CLAUDE.md"), "# Notes\n")
	link := filepath.Join(root, ".Claude", "rules", "r.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, secret, link)
	if _, err := os.Stat(filepath.Join(root, ".claude", "rules")); err != nil {
		t.Skip("the file system tells case apart")
	}

	_, err := runCLI(t, "import", "claude")
	if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok {
		t.Fatalf("want a link refusal, got %v", err)
	}
}
