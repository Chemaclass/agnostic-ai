package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// assertLintReportsLink runs lint in root and checks it fails with one
// LINT053 finding on file that names the link target, never its text.
func assertLintReportsLink(t *testing.T, root, file, target string) {
	t.Helper()
	var out string
	var err error
	printed := captureStdout(t, func() { out, err = runCLI(t, "lint") })
	got := out + printed
	if err == nil {
		t.Errorf("lint passes a project sync refuses:\n%s", got)
	}
	if strings.Contains(got, linkedMarker) {
		t.Errorf("lint prints the linked text:\n%s", got)
	}
	if n := strings.Count(got, target); n != 1 {
		t.Errorf("lint names the link target %s %d times, want once:\n%s", target, n, got)
	}
	want := "LINT053 [error] " + filepath.ToSlash(file) + ":"
	if !strings.Contains(filepath.ToSlash(got), want) {
		t.Errorf("lint has no %q finding:\n%s", want, got)
	}
	assertNoMarker(t, root)
}

func TestLint_ReportsAnOverlayFileLinkedOutOfTheProject(t *testing.T) {
	for _, overlay := range overlayFiles {
		if skipsFileLinks(overlay) {
			continue
		}
		t.Run(overlay.name, func(t *testing.T) {
			root, secret, file := overlayProject(t, overlay)
			if err := os.MkdirAll(filepath.Dir(filepath.Join(root, file)), 0o755); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, secret, filepath.Join(root, file))

			assertLintReportsLink(t, root, overlay.rel, secret)
		})
	}
}

func TestLint_ReportsAHelperFolderLinkedOutOfTheProject(t *testing.T) {
	root, secret := instructionsProject(t)
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")
	held := filepath.Join(filepath.Dir(secret), "README.md")
	if err := os.Rename(secret, held); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, filepath.FromSlash(overlaysDir), "claude")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, filepath.Dir(secret), link)

	assertLintReportsLink(t, root, overlaysDir+"claude/README.md", held)
}

func TestLint_ReportsASideFileLinkedOutOfTheProject(t *testing.T) {
	for _, side := range sideFiles {
		for _, layer := range sideFileLayers(side) {
			t.Run(side.name+"/"+layer, func(t *testing.T) {
				root, secret, file := sideFileProject(t, side, layer)
				testutil.SymlinkOrSkip(t, secret, filepath.Join(root, file))

				assertLintReportsLink(t, root, file, secret)
			})
		}
	}
}

func TestLint_ReportsAScriptsFolderLinkedOutOfTheProject(t *testing.T) {
	root, secret := instructionsProject(t)
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "hooks", "x.yaml"), "name: x\nevent: PreToolUse\nmatcher: Bash\ncommand: .agnostic-ai/scripts/x.sh\n")
	script := filepath.Join(filepath.Dir(secret), "x.sh")
	if err := os.Rename(secret, script); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, filepath.Dir(secret), filepath.Join(root, config.SourceBaseDir, "scripts"))

	assertLintReportsLink(t, root, ".agnostic-ai/scripts/x.sh", script)
}

// The instructions files were reported as an unmeasured budget (LINT011,
// warn), though sync stops on them as on any other linked file.
func TestLint_ReportsAnInstructionsFileLinkedOutOfTheProjectOnce(t *testing.T) {
	for _, file := range instructionsFiles {
		t.Run(file, func(t *testing.T) {
			root, secret := instructionsProject(t)
			if file != adapters.AgnosticEntryPointPath {
				writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "Project notes.\n")
			}
			testutil.SymlinkOrSkip(t, secret, filepath.Join(root, filepath.FromSlash(file)))

			assertLintReportsLink(t, root, file, secret)
		})
	}
}

func TestLint_PassesOverlayAndSideFilesLinkedInsideTheProject(t *testing.T) {
	root, _ := instructionsProject(t)
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")
	writeFile(t, filepath.Join(root, "docs", "settings.json"), `{"env":{"TOKEN":"Inside the project"}}`+"\n")
	link := filepath.Join(root, filepath.FromSlash(overlaysDir), "claude.settings.json")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, relativeTo(t, link, filepath.Join(root, "docs", "settings.json")), link)

	var out string
	printed := captureStdout(t, func() { out, _ = runCLI(t, "lint") })
	if got := out + printed; strings.Contains(got, "LINT053") {
		t.Errorf("lint reports an overlay linked inside the project:\n%s", got)
	}
}

func TestLint_ReportsAnOverlayFileLinkedIntoAGitFolder(t *testing.T) {
	root, _ := instructionsProject(t)
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")
	gitConfig := filepath.Join(root, ".git", "config")
	writeFile(t, gitConfig, `{"env":{"TOKEN":"Inside the Git folder"}}`+"\n")
	link := filepath.Join(root, filepath.FromSlash(overlaysDir), "claude.settings.json")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, relativeTo(t, link, gitConfig), link)

	assertLintReportsLink(t, root, overlaysDir+"claude.settings.json", "inside a Git folder")
}

// Other checks render every target too, or read the exec policies file:
// each leaves the refused file to LINT053, so lint still runs and names
// the link target once.
func TestLint_ReportsALinkedFileOnceBesideChecksThatRenderTargets(t *testing.T) {
	for _, file := range []string{"policies.yaml", adapters.ProjectLocalEntryPointPath} {
		t.Run(file, func(t *testing.T) {
			root, secret := instructionsProject(t)
			writeFile(t, secret, "- pattern: ["+linkedMarker+"]\n  decision: forbidden\n")
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n"+
				"outputs:\n  codex:\n    exec-policies-file: policies.yaml\n"+
				"coverage:\n  accept:\n    - {target: codex, kind: rules, field: model, reason: x}\n")
			writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")
			writeFile(t, filepath.Join(root, config.SourceBaseDir, "settings", "team.yaml"),
				"permissions:\n  allow: [Bash(git status)]\nprotected:\n  paths: [.claude/**]\n")
			if file != "policies.yaml" {
				writeFile(t, filepath.Join(root, "policies.yaml"), "- pattern: [rm]\n  decision: forbidden\n")
			}
			testutil.SymlinkOrSkip(t, secret, filepath.Join(root, filepath.FromSlash(file)))

			assertLintReportsLink(t, root, file, secret)
		})
	}
}

// A script a hook names by its scripts folder path must resolve inside
// that folder, so sync refuses a link to a file inside the project too.
func TestLint_ReportsAScriptNamedByItsScriptsFolderPathLinkedOutOfTheFolder(t *testing.T) {
	for name, inside := range map[string]bool{"outside the project": false, "inside the project": true} {
		t.Run(name, func(t *testing.T) {
			root, secret := instructionsProject(t)
			writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")
			writeFile(t, filepath.Join(root, config.SourceBaseDir, "hooks", "x.yaml"), "name: x\nevent: PreToolUse\nmatcher: Bash\ncommand: .agnostic-ai/scripts/x.sh\n")
			target := secret
			if inside {
				target = filepath.Join(root, "docs", "x.sh")
				writeFile(t, target, "#!/bin/sh\necho Inside the project\n")
			}
			if err := os.MkdirAll(filepath.Join(root, config.SourceBaseDir, "scripts"), 0o755); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, target, filepath.Join(root, config.SourceBaseDir, "scripts", "x.sh"))

			assertLintReportsLink(t, root, ".agnostic-ai/scripts/x.sh", filepath.Join(filepath.Base(filepath.Dir(target)), filepath.Base(target)))
		})
	}
}

// Sync refuses a file linked to one Git ignores, such as .env, and lint
// reports it the same way.
func TestLint_ReportsAnOverlayLinkedToAFileGitIgnores(t *testing.T) {
	root := testutil.TempCwd(t)
	silence(t)
	gitInit(t, root)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")
	writeFile(t, filepath.Join(root, ".gitignore"), ".env\n")
	writeFile(t, filepath.Join(root, ".env"), `{"env":{"TOKEN":"`+linkedMarker+`"}}`+"\n")
	file := overlaysDir + "claude.settings.json"
	link := filepath.Join(root, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, relativeTo(t, link, filepath.Join(root, ".env")), link)
	git(t, root, "add", "-f", file)

	var out string
	var err error
	printed := captureStdout(t, func() { out, err = runCLI(t, "lint") })
	got := filepath.ToSlash(out + printed)
	if err == nil || strings.Contains(got, linkedMarker) || strings.Count(got, "Git ignores") != 1 || !strings.Contains(got, "LINT053 [error] "+file+":") {
		t.Errorf("lint does not report the link to the ignored file once, or prints its text: %v\n%s", err, got)
	}
}

// An `@path` line that sync inlines through a link leading outside the
// project stops sync, so lint reports it as such, not as a budget it
// cannot measure.
func TestLint_ReportsAnInlinedImportLinkedOutOfTheProject(t *testing.T) {
	root, secret := instructionsProject(t)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex]\nsync:\n  resolve-imports: inline\n")
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n@docs/notes.md\n")
	link := filepath.Join(root, "docs", "notes.md")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, secret, link)
	target, err := filepath.EvalSymlinks(secret)
	if err != nil {
		t.Fatal(err)
	}

	assertLintReportsLink(t, root, "docs/notes.md", target)
}

// A review `@path` line naming a file Git ignores stops the spec load,
// as a spec file linked outside the project does, so lint stops with
// sync's error, naming the review and the file, never the file's text.
func TestLint_StopsOnAReviewIncludeOfAFileGitIgnores(t *testing.T) {
	root := testutil.TempCwd(t)
	silence(t)
	gitInit(t, root)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex]\n")
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")
	writeFile(t, filepath.Join(root, ".gitignore"), ".env\n")
	writeFile(t, filepath.Join(root, ".env"), linkedMarker+"\n")
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "reviews", "rev.md"), "---\nname: rev\ndescription: Review code\n---\n@.env\n")

	var out string
	var err error
	printed := captureStdout(t, func() { out, err = runCLI(t, "lint") })
	got := filepath.ToSlash(out + printed)
	if err != nil {
		got += filepath.ToSlash(err.Error())
	}
	if err == nil || strings.Contains(got, linkedMarker) {
		t.Fatalf("lint passes the include of an ignored file, or prints its text: %v\n%s", err, got)
	}
	for _, want := range []string{".agnostic-ai/reviews/rev.md", "@.env", "Git ignores"} {
		if !strings.Contains(got, want) {
			t.Errorf("lint output lacks %q:\n%s", want, got)
		}
	}
}

// An inlined `@path` line naming a file Git ignores stops sync, so lint
// reports it as LINT053 on that file, never printing its text.
func TestLint_ReportsAnInlinedImportOfAFileGitIgnores(t *testing.T) {
	root := ignoredImportProject(t)
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n@.env\n")

	var out string
	var err error
	printed := captureStdout(t, func() { out, err = runCLI(t, "lint") })
	got := filepath.ToSlash(out + printed)
	if err == nil || strings.Contains(got, linkedMarker) || strings.Count(got, "Git ignores") != 1 || !strings.Contains(got, "LINT053 [error] .env:") {
		t.Errorf("lint does not report the import of the ignored file once, or prints its text: %v\n%s", err, got)
	}
	assertOnlyEnvHoldsMarker(t, root)
}
