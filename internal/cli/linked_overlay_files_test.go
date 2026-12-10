package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// overlayFile is a file sync reads by name from the overlays folder or
// from a path the config names, with the generated file its text
// reaches.
type overlayFile struct {
	name string
	// rel is the file below the project, config what the config adds to
	// make sync read it, and beside the plain files it needs next to it.
	rel     string
	config  string
	beside  map[string]string
	outside string
	inside  string
	output  string
}

const overlaysDir = ".agnostic-ai/overlays/"

var overlayFiles = []overlayFile{
	{
		name:    "the claude settings overlay",
		rel:     overlaysDir + "claude.settings.json",
		outside: `{"env":{"TOKEN":"` + linkedMarker + `"}}` + "\n",
		inside:  `{"env":{"TOKEN":"Inside the project"}}` + "\n",
		output:  ".claude/settings.json",
	},
	{
		name:    "the codex config overlay",
		rel:     overlaysDir + "codex.config.toml",
		outside: `model = "` + linkedMarker + `"` + "\n",
		inside:  `model = "Inside the project"` + "\n",
		output:  ".codex/config.toml",
	},
	{
		name:    "the codex exec policies overlay",
		rel:     overlaysDir + "codex.exec-policies.yaml",
		outside: "- pattern: [" + linkedMarker + "]\n  decision: forbidden\n",
		inside:  "- pattern: [Inside the project]\n  decision: forbidden\n",
		output:  ".codex/rules/default.rules",
	},
	{
		name:    "the codex exec policies header",
		rel:     overlaysDir + "codex.exec-policies-header.txt",
		beside:  map[string]string{overlaysDir + "codex.exec-policies.yaml": "- pattern: [rm]\n  decision: forbidden\n"},
		outside: "# " + linkedMarker + "\n",
		inside:  "# Inside the project\n",
		output:  ".codex/rules/default.rules",
	},
	{
		name:    "the exec policies file the config names",
		rel:     "policies.yaml",
		config:  "outputs:\n  codex:\n    exec-policies-file: policies.yaml\n",
		outside: "- pattern: [" + linkedMarker + "]\n  decision: forbidden\n",
		inside:  "- pattern: [Inside the project]\n  decision: forbidden\n",
		output:  ".codex/rules/default.rules",
	},
	{
		name:    "a helper file",
		rel:     overlaysDir + "claude/README.md",
		outside: linkedMarker + "\n",
		inside:  "Inside the project\n",
		output:  ".claude/README.md",
	},
}

func overlayProject(t *testing.T, overlay overlayFile) (root, secret, file string) {
	t.Helper()
	root, secret = instructionsProject(t)
	writeFile(t, secret, overlay.outside)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n"+overlay.config)
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")
	for rel, body := range overlay.beside {
		writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), body)
	}
	return root, secret, filepath.FromSlash(overlay.rel)
}

// A helper file that is itself a link is skipped, as it was before: sync
// copies only the plain files of a helper folder.
func skipsFileLinks(overlay overlayFile) bool { return overlay.name == "a helper file" }

func TestSync_StopsOnAnOverlayFileLinkedOutOfTheProject(t *testing.T) {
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
			hop := filepath.Join(root, "docs", "hop")
			testutil.SymlinkOrSkip(t, secret, hop)
			testutil.SymlinkOrSkip(t, relativeTo(t, link, hop), link)
		},
	}
	for _, overlay := range overlayFiles {
		for name, makeLink := range shapes {
			t.Run(overlay.name+"/"+name, func(t *testing.T) {
				root, secret, file := overlayProject(t, overlay)
				makeLink(t, root, filepath.Join(root, file), secret)

				err := runSync(t, "--gitignore=off")
				if skipsFileLinks(overlay) {
					if err != nil {
						t.Fatalf("sync with a linked helper file: %v", err)
					}
					assertNoMarker(t, root)
					return
				}
				assertInstructionsRefused(t, err, root, overlay.rel, secret)
			})
		}
	}
}

// Sync copies every plain file of a helper folder, so one linked to a
// folder outside the project would hand over that folder's files. A link
// to a folder below a source folder is never followed.
func TestSync_StopsOnAHelperFolderLinkedOutOfTheProject(t *testing.T) {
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

	assertInstructionsRefused(t, runSync(t, "--gitignore=off"), root, overlaysDir+"claude/README.md", held)
}

// Outside a Git repository, an overlays folder that is itself a link
// loads, as a linked source folder does. Inside one, it must stay in the
// repository or a folder agnostic-ai.local.yaml allows (see
// TestSync_StopsOnAFolderOutsideTheRepository).
func TestSync_KeepsOverlaysInALinkedOverlaysFolderOutsideAGitRepository(t *testing.T) {
	for _, overlay := range overlayFiles {
		if !strings.HasPrefix(overlay.rel, overlaysDir) {
			continue
		}
		t.Run(overlay.name, func(t *testing.T) {
			root, _, file := overlayProject(t, overlay)
			writeFile(t, filepath.Join(root, file), overlay.inside)
			folder := filepath.Join(root, filepath.FromSlash(overlaysDir))
			shared := filepath.Join(t.TempDir(), "shared")
			if err := os.Rename(folder, shared); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, shared, folder)

			if err := runSync(t, "--gitignore=off"); err != nil {
				t.Fatalf("sync with a linked overlays folder: %v", err)
			}
			assertOverlayReached(t, root, overlay)
		})
	}
}

func TestSync_KeepsAnOverlayFileLinkedInsideTheProject(t *testing.T) {
	for _, overlay := range overlayFiles {
		if skipsFileLinks(overlay) {
			continue
		}
		t.Run(overlay.name, func(t *testing.T) {
			root, _, file := overlayProject(t, overlay)
			kept := filepath.Join(root, "docs", filepath.Base(file))
			writeFile(t, kept, overlay.inside)
			link := filepath.Join(root, file)
			if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, relativeTo(t, link, kept), link)

			if err := runSync(t, "--gitignore=off"); err != nil {
				t.Fatalf("sync with %s linked inside the project: %v", file, err)
			}
			assertOverlayReached(t, root, overlay)
		})
	}
}

// A spec folder that is itself a link is how a worktree or a second
// checkout shares one set of specs, overlays included.
func TestSync_KeepsOverlaysInALinkedSpecFolderOutsideTheProject(t *testing.T) {
	for _, overlay := range overlayFiles {
		if !strings.HasPrefix(overlay.rel, overlaysDir) {
			continue
		}
		t.Run(overlay.name, func(t *testing.T) {
			root, _, file := overlayProject(t, overlay)
			writeFile(t, filepath.Join(root, file), overlay.inside)
			shared := filepath.Join(t.TempDir(), "shared")
			if err := os.Rename(filepath.Join(root, config.SourceBaseDir), shared); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, shared, filepath.Join(root, config.SourceBaseDir))

			if err := runSync(t, "--gitignore=off"); err != nil {
				t.Fatalf("sync with a linked spec folder: %v", err)
			}
			assertOverlayReached(t, root, overlay)
		})
	}
}

func TestSync_StopsOnAnOverlayFileLinkedOutOfALinkedSpecFolder(t *testing.T) {
	for _, overlay := range overlayFiles {
		if !strings.HasPrefix(overlay.rel, overlaysDir) || skipsFileLinks(overlay) {
			continue
		}
		t.Run(overlay.name, func(t *testing.T) {
			root, secret, file := overlayProject(t, overlay)
			shared := filepath.Join(t.TempDir(), "shared")
			if err := os.Rename(filepath.Join(root, config.SourceBaseDir), shared); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, shared, filepath.Join(root, config.SourceBaseDir))
			if err := os.MkdirAll(filepath.Dir(filepath.Join(root, file)), 0o755); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, secret, filepath.Join(root, file))

			assertInstructionsRefused(t, runSync(t, "--gitignore=off"), root, overlay.rel, secret)
		})
	}
}

func TestCommands_ReportAnOverlayFileLinkedOutOfTheProject(t *testing.T) {
	commands := map[string][]string{
		"check":   {"sync", "--check"},
		"dry run": {"sync", "--dry-run"},
	}
	for _, overlay := range overlayFiles {
		if skipsFileLinks(overlay) {
			continue
		}
		for name, args := range commands {
			t.Run(overlay.name+"/"+name, func(t *testing.T) {
				root, secret, file := overlayProject(t, overlay)
				if err := os.MkdirAll(filepath.Dir(filepath.Join(root, file)), 0o755); err != nil {
					t.Fatal(err)
				}
				testutil.SymlinkOrSkip(t, secret, filepath.Join(root, file))

				var out string
				var err error
				printed := captureStdout(t, func() { out, err = runCLI(t, args...) })
				assertInstructionsRefused(t, err, root, overlay.rel, secret)
				if strings.Contains(out+printed, linkedMarker) {
					t.Errorf("%s printed the linked text:\n%s%s", name, out, printed)
				}
			})
		}
	}
}

// A file the config names through a folder that is a link is no file of
// the project: sync does not follow a link to a folder below it.
func TestSync_StopsOnAnExecPoliciesFileInAFolderLinkedOutOfTheProject(t *testing.T) {
	root, secret := instructionsProject(t)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex]\noutputs:\n  codex:\n    exec-policies-file: shared/policies.yaml\n")
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")
	held := filepath.Join(filepath.Dir(secret), "policies.yaml")
	writeFile(t, held, "- pattern: ["+linkedMarker+"]\n  decision: forbidden\n")
	testutil.SymlinkOrSkip(t, filepath.Dir(secret), filepath.Join(root, "shared"))

	assertInstructionsRefused(t, runSync(t, "--gitignore=off"), root, "shared/policies.yaml", held)
}

// The config may name a file outside the project by its full path, and
// no link in the project puts it there, so it loads as before, link or
// not.
func TestSync_KeepsAnExecPoliciesFileNamedByAFullPathOutsideTheProject(t *testing.T) {
	for name, linked := range map[string]bool{"a plain file": false, "a link": true} {
		t.Run(name, func(t *testing.T) {
			root, secret := instructionsProject(t)
			writeFile(t, secret, "- pattern: [Inside the project]\n  decision: forbidden\n")
			named := secret
			if linked {
				named = filepath.Join(t.TempDir(), "policies.yaml")
				testutil.SymlinkOrSkip(t, secret, named)
			}
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex]\noutputs:\n  codex:\n    exec-policies-file: "+named+"\n")
			writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")

			if err := runSync(t, "--gitignore=off"); err != nil {
				t.Fatalf("sync with a full path outside the project: %v", err)
			}
			assertOverlayReached(t, root, overlayFile{output: ".codex/rules/default.rules"})
		})
	}
}

func TestSync_StopsOnAnOverlayFileLinkedIntoAGitFolder(t *testing.T) {
	overlay := overlayFiles[0]
	root, _, file := overlayProject(t, overlay)
	gitConfig := filepath.Join(root, ".git", "config")
	writeFile(t, gitConfig, overlay.outside)
	link := filepath.Join(root, file)
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, relativeTo(t, link, gitConfig), link)

	err := runSync(t, "--gitignore=off")
	if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok || !strings.Contains(err.Error(), "Git folder") {
		t.Fatalf("want a refusal that names the Git folder, got %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(overlay.output))); strings.Contains(string(data), linkedMarker) {
		t.Errorf("%s holds the linked text", overlay.output)
	}
}

func assertOverlayReached(t *testing.T, root string, overlay overlayFile) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(overlay.output)))
	if err != nil || !strings.Contains(string(got), "Inside the project") {
		t.Errorf("%s misses the text kept inside the project: %q, %v", overlay.output, got, err)
	}
}

func TestDoctor_SkipsAPerToolHookScriptLinkedOutOfTheProject(t *testing.T) {
	root, secret := instructionsProject(t)
	mustWriteHookScript(t, root, "codex", "x.sh", "echo codex\n")
	link := filepath.Join(root, config.SourceBaseDir, "scripts", "claude", "x.sh")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, secret, link)

	divergent, captured, err := collectDivergentHookScripts(root)
	if err != nil {
		t.Fatal(err)
	}
	if !captured || len(divergent) != 0 {
		t.Errorf("doctor compared the linked script: captured=%v divergent=%v", captured, divergent)
	}
}

func TestDoctor_LeavesAClaudeOverlayLinkedOutOfTheProjectUnread(t *testing.T) {
	root, secret := instructionsProject(t)
	writeFile(t, secret, `{"skillOverrides":{"a":"off"}}`+"\n")
	link := filepath.Join(root, filepath.FromSlash(overlaysDir), "claude.settings.json")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, secret, link)

	if got := claudeOverlaySkillOverrides(); got != nil {
		t.Errorf("doctor read the linked overlay: %v", got)
	}
}

// A full path inside the project is a project file like its relative
// spelling, so a link there that leads outside stops sync too.
func TestSync_StopsOnAnExecPoliciesFileNamedByAFullPathLinkedOutOfTheProject(t *testing.T) {
	root, secret := instructionsProject(t)
	writeFile(t, secret, "- pattern: ["+linkedMarker+"]\n  decision: forbidden\n")
	link := filepath.Join(root, "policies.yaml")
	testutil.SymlinkOrSkip(t, secret, link)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex]\noutputs:\n  codex:\n    exec-policies-file: "+link+"\n")
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")

	assertInstructionsRefused(t, runSync(t, "--gitignore=off"), root, link, secret)
}

// A personal folder linked outside the project loads, as its spec files
// do, so a policies file the config names in it loads too.
func TestSync_KeepsAnExecPoliciesFileInALinkedLocalFolder(t *testing.T) {
	root, _ := instructionsProject(t)
	shared := filepath.Join(t.TempDir(), "local")
	writeFile(t, filepath.Join(shared, "policies.yaml"), "- pattern: [Inside the project]\n  decision: forbidden\n")
	testutil.SymlinkOrSkip(t, shared, filepath.Join(root, config.SourceBaseDir, "local"))
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex]\noutputs:\n  codex:\n    exec-policies-file: .agnostic-ai/local/policies.yaml\n")
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")

	if err := runSync(t, "--gitignore=off"); err != nil {
		t.Fatalf("sync with a linked local folder: %v", err)
	}
	assertOverlayReached(t, root, overlayFile{output: ".codex/rules/default.rules"})
}

func TestSync_KeepsAnExecPoliciesFileNamedByAFullPathInsideTheProject(t *testing.T) {
	root, _ := instructionsProject(t)
	named := filepath.Join(root, "policies.yaml")
	writeFile(t, named, "- pattern: [Inside the project]\n  decision: forbidden\n")
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex]\noutputs:\n  codex:\n    exec-policies-file: "+named+"\n")
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")

	if err := runSync(t, "--gitignore=off"); err != nil {
		t.Fatalf("sync with a full path inside the project: %v", err)
	}
	assertOverlayReached(t, root, overlayFile{output: ".codex/rules/default.rules"})
}
