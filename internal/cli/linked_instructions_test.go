package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

var instructionsFiles = []string{adapters.AgnosticEntryPointPath, adapters.ProjectLocalEntryPointPath}

// instructionsProject is a project in the working folder whose config
// enables claude and codex, with the file a link will lead to outside it.
func instructionsProject(t *testing.T) (root, secret string) {
	t.Helper()
	secret = outsideSecret(t)
	root = testutil.TempCwd(t)
	silence(t)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n")
	return root, secret
}

func relativeTo(t *testing.T, link, target string) string {
	t.Helper()
	rel, err := filepath.Rel(filepath.Dir(link), target)
	if err != nil {
		t.Fatal(err)
	}
	return rel
}

func assertInstructionsRefused(t *testing.T, err error, root, file, target string) {
	t.Helper()
	if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok {
		t.Fatalf("want a link refusal, got %v", err)
	}
	for _, want := range []string{filepath.FromSlash(file), target} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %s: %v", want, err)
		}
	}
	if strings.Contains(err.Error(), linkedMarker) {
		t.Errorf("the refusal leaks the linked text: %v", err)
	}
	assertNoMarker(t, root)
}

func TestSync_StopsOnAnInstructionsFileLinkedOutOfTheProject(t *testing.T) {
	shapes := map[string]func(t *testing.T, root, link, secret string){
		"an absolute link": func(t *testing.T, _, link, secret string) {
			t.Helper()
			testutil.SymlinkOrSkip(t, secret, link)
		},
		"a relative link that climbs out": func(t *testing.T, _, link, secret string) {
			t.Helper()
			testutil.SymlinkOrSkip(t, relativeTo(t, link, secret), link)
		},
		"a chain through a link inside the project": func(t *testing.T, root, link, secret string) {
			t.Helper()
			hop := filepath.Join(root, "docs", "hop.md")
			testutil.SymlinkOrSkip(t, secret, hop)
			testutil.SymlinkOrSkip(t, relativeTo(t, link, hop), link)
		},
		"a link through a linked folder inside the project": func(t *testing.T, root, link, secret string) {
			t.Helper()
			testutil.SymlinkOrSkip(t, filepath.Dir(secret), filepath.Join(root, "docs", "out"))
			testutil.SymlinkOrSkip(t, relativeTo(t, link, filepath.Join(root, "docs", "out", "creds")), link)
		},
	}
	for _, file := range instructionsFiles {
		for name, makeLink := range shapes {
			t.Run(file+"/"+name, func(t *testing.T) {
				root, secret := instructionsProject(t)
				makeLink(t, root, filepath.Join(root, filepath.FromSlash(file)), secret)

				assertInstructionsRefused(t, runSync(t, "--gitignore=off"), root, file, secret)
			})
		}
	}
}

func TestSync_StopsOnAnInstructionsFileLinkedIntoAGitFolder(t *testing.T) {
	for _, file := range instructionsFiles {
		t.Run(file, func(t *testing.T) {
			root, _ := instructionsProject(t)
			gitConfig := filepath.Join(root, ".git", "config")
			writeFile(t, gitConfig, linkedMarker+"\n")
			link := filepath.Join(root, filepath.FromSlash(file))
			testutil.SymlinkOrSkip(t, relativeTo(t, link, gitConfig), link)

			err := runSync(t, "--gitignore=off")
			if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok || !strings.Contains(err.Error(), "Git folder") {
				t.Fatalf("want a refusal that names the Git folder, got %v", err)
			}
			for _, out := range []string{"AGENTS.md", "CLAUDE.md"} {
				if data, _ := os.ReadFile(filepath.Join(root, out)); strings.Contains(string(data), linkedMarker) {
					t.Errorf("%s holds the linked text", out)
				}
			}
		})
	}
}

func TestSync_KeepsAnInstructionsFileLinkedInsideTheProject(t *testing.T) {
	for _, file := range instructionsFiles {
		t.Run(file, func(t *testing.T) {
			root, _ := instructionsProject(t)
			notes := filepath.Join(root, "docs", "notes.md")
			writeFile(t, notes, "Project notes.\n")
			link := filepath.Join(root, filepath.FromSlash(file))
			testutil.SymlinkOrSkip(t, relativeTo(t, link, notes), link)

			if err := runSync(t, "--gitignore=off"); err != nil {
				t.Fatalf("sync with %s linked inside the project: %v", file, err)
			}
			if got, err := os.ReadFile(filepath.Join(root, "AGENTS.md")); err != nil || !strings.Contains(string(got), "Project notes.") {
				t.Errorf("AGENTS.md misses the text linked inside the project: %q, %v", got, err)
			}
		})
	}
}

// A spec folder, or the personal folder, that is itself a link is how a
// worktree or a second checkout shares one set of specs.
func TestSync_KeepsInstructionsInALinkedSpecFolderOutsideTheProject(t *testing.T) {
	for _, folder := range []string{config.SourceBaseDir, defaultProjectUser} {
		t.Run(folder, func(t *testing.T) {
			root, _ := instructionsProject(t)
			shared := filepath.Join(t.TempDir(), "shared")
			writeFile(t, filepath.Join(shared, "AGNOSTIC_AI.md"), "Shared notes.\n")
			if folder == defaultProjectUser {
				writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "Project notes.\n")
			}
			testutil.SymlinkOrSkip(t, shared, filepath.Join(root, folder))

			if err := runSync(t, "--gitignore=off"); err != nil {
				t.Fatalf("sync with %s linked to a shared folder: %v", folder, err)
			}
			if got, err := os.ReadFile(filepath.Join(root, "AGENTS.md")); err != nil || !strings.Contains(string(got), "Shared notes.") {
				t.Errorf("AGENTS.md misses the text of the linked folder: %q, %v", got, err)
			}
		})
	}
}

func TestSync_StopsOnAnInstructionsFileLinkedOutOfALinkedSpecFolder(t *testing.T) {
	for _, folder := range []string{config.SourceBaseDir, defaultProjectUser} {
		t.Run(folder, func(t *testing.T) {
			root, secret := instructionsProject(t)
			shared := filepath.Join(t.TempDir(), "shared")
			if folder == defaultProjectUser {
				writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "Project notes.\n")
			}
			testutil.SymlinkOrSkip(t, secret, filepath.Join(shared, "AGNOSTIC_AI.md"))
			testutil.SymlinkOrSkip(t, shared, filepath.Join(root, folder))

			assertInstructionsRefused(t, runSync(t, "--gitignore=off"), root, folder+"/AGNOSTIC_AI.md", secret)
		})
	}
}

// Every command that reads an instructions file reads it under the rule
// sync uses, so none shows or measures a file outside the project.
func TestInstructionsReaders_RefuseAFileLinkedOutOfTheProject(t *testing.T) {
	cfg := &config.Config{Version: 1, Targets: []string{"claude", "codex"}}
	fenced := "::target nosuchtool\nx\n::end\n" + linkedMarker + "\n"
	for _, file := range instructionsFiles {
		t.Run(file, func(t *testing.T) {
			root, secret := instructionsProject(t)
			writeFile(t, secret, fenced)
			if file != adapters.AgnosticEntryPointPath {
				writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "Project notes.\n")
			}
			testutil.SymlinkOrSkip(t, secret, filepath.Join(root, filepath.FromSlash(file)))
			body, err := resolveAgnosticBody(adapters.NewPredictingSession(), true)
			if file == adapters.AgnosticEntryPointPath {
				assertInstructionsRefused(t, err, root, file, secret)
			} else if err != nil {
				t.Fatal(err)
			}

			if _, err := renderEntryPointFiles(cfg, spec.Bundle{}, cfg.Targets, body, adapters.DiscardNotes); file != adapters.AgnosticEntryPointPath {
				assertInstructionsRefused(t, err, root, file, secret)
			}
			_, err = collectEntryPointDrift(cfg, spec.Bundle{}, cfg.Targets)
			assertInstructionsRefused(t, err, root, file, secret)
			if files := overviewEntryPoints(cfg, spec.Bundle{}, adapters.DiscardNotes); len(files) != 0 {
				t.Errorf("the overview rendered %d entry points from the link", len(files))
			}
			if held, err := heldInstructions(""); file != adapters.AgnosticEntryPointPath && (err == nil || held != "") {
				t.Errorf("the held instructions read the link: %q, %v", held, err)
			}
			if uncapturedInstructions(cfg, "codex") {
				t.Error("use compared the instructions with the link")
			}
			issues := lintEntryPointFences(root, cfg)
			if len(issues) != 1 || issues[0].Path != file || !strings.Contains(issues[0].Message, secret) || strings.Contains(issues[0].Message, file) {
				t.Errorf("validate does not report the link once, under its path: %v", issues)
			}
			for _, issue := range issues {
				if strings.Contains(issue.Message, "nosuchtool") {
					t.Errorf("validate read the fences of the link: %v", issue)
				}
			}
			for _, doc := range projectInstructionDocuments() {
				if doc.Words > 0 && doc.Path == file {
					t.Errorf("the overview measured the link: %+v", doc)
				}
			}
			if kept := keptLocalSpecs(cfg, spec.Bundle{}, cfg.Targets); len(kept) != 0 {
				t.Errorf("the kept personal specs list the link: %v", kept)
			}
		})
	}
}

func TestCommands_ReportAnInstructionsFileLinkedOutOfTheProject(t *testing.T) {
	commands := map[string][]string{
		"check":   {"sync", "--check"},
		"dry run": {"sync", "--dry-run"},
	}
	for _, file := range instructionsFiles {
		for name, args := range commands {
			t.Run(file+"/"+name, func(t *testing.T) {
				root, secret := instructionsProject(t)
				if file != adapters.AgnosticEntryPointPath {
					writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "Project notes.\n")
				}
				testutil.SymlinkOrSkip(t, secret, filepath.Join(root, filepath.FromSlash(file)))

				var out string
				var err error
				printed := captureStdout(t, func() { out, err = runCLI(t, args...) })
				assertInstructionsRefused(t, err, root, file, secret)
				if strings.Contains(out+printed, linkedMarker) {
					t.Errorf("%s printed the linked text:\n%s%s", name, out, printed)
				}
			})
		}
	}
}

func TestLint_ReportsAnInstructionsFileLinkedOutOfTheProject(t *testing.T) {
	for _, file := range instructionsFiles {
		t.Run(file, func(t *testing.T) {
			root, secret := instructionsProject(t)
			if file != adapters.AgnosticEntryPointPath {
				writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "Project notes.\n")
			}
			testutil.SymlinkOrSkip(t, secret, filepath.Join(root, filepath.FromSlash(file)))

			var out string
			printed := captureStdout(t, func() { out, _ = runCLI(t, "lint") })
			if got := out + printed; !strings.Contains(got, secret) || strings.Contains(got, linkedMarker) {
				t.Errorf("lint does not report the link to %s, or prints its text:\n%s", secret, got)
			}
			assertNoMarker(t, root)
		})
	}
}

func TestImportClaude_StopsOnAnInstructionsFileLinkedOutOfTheProject(t *testing.T) {
	root, secret := instructionsProject(t)
	testutil.SymlinkOrSkip(t, secret, filepath.Join(root, filepath.FromSlash(adapters.AgnosticEntryPointPath)))
	writeFile(t, filepath.Join(root, "CLAUDE.md"), "# Claude notes\n\nKeep it short.\n")

	_, err := runCLI(t, "import", "claude")
	assertInstructionsRefused(t, err, root, adapters.AgnosticEntryPointPath, secret)
	if got, err := os.ReadFile(secret); err != nil || string(got) != linkedMarker+"\n" {
		t.Errorf("import wrote through the link: %q, %v", got, err)
	}
}

func TestImportAll_StopsOnAnInstructionsFileLinkedOutOfTheProject(t *testing.T) {
	root, secret := instructionsProject(t)
	testutil.SymlinkOrSkip(t, secret, filepath.Join(root, filepath.FromSlash(adapters.AgnosticEntryPointPath)))
	writeFile(t, filepath.Join(root, "AGENTS.md"), "# Team notes\n\nKeep it short.\n")

	_, err := runCLI(t, "import", "all")
	assertInstructionsRefused(t, err, root, adapters.AgnosticEntryPointPath, secret)
	if strings.Count(err.Error(), filepath.FromSlash(adapters.AgnosticEntryPointPath)) != 1 {
		t.Errorf("the refusal names the file more than once: %v", err)
	}
	if got, err := os.ReadFile(secret); err != nil || string(got) != linkedMarker+"\n" {
		t.Errorf("import wrote through the link: %q, %v", got, err)
	}
}

func TestWhyAndValidate_StopOnAnInstructionsFileLinkedOutOfTheProject(t *testing.T) {
	for _, file := range instructionsFiles {
		t.Run(file, func(t *testing.T) {
			root, secret := instructionsProject(t)
			if file != adapters.AgnosticEntryPointPath {
				writeFile(t, filepath.Join(root, adapters.AgnosticEntryPointPath), "Project notes.\n")
			}
			testutil.SymlinkOrSkip(t, secret, filepath.Join(root, filepath.FromSlash(file)))

			_, err := runCLI(t, "why", "AGENTS.md")
			assertInstructionsRefused(t, err, root, file, secret)
			out, err := runCLI(t, "validate")
			if err == nil || !strings.Contains(out, secret) || strings.Contains(out, linkedMarker) {
				t.Errorf("validate passes or does not name the link target: %v\n%s", err, out)
			}
		})
	}
}
