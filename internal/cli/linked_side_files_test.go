package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// sideFile is a file sync reads by name next to the specs, with the
// generated file its text reaches.
type sideFile struct {
	name string
	// rel is the file below a layer folder (.agnostic-ai or
	// .agnostic-ai/local), and specs the files that make sync read it.
	rel     string
	specs   map[string]string
	outside string
	inside  string
	output  string
}

var sideFiles = []sideFile{
	{
		name: "a skill's agents/openai.yaml",
		rel:  "skills/foo/agents/openai.yaml",
		specs: map[string]string{
			"skills/foo/SKILL.md": "---\nname: foo\ndescription: Foo skill\ndisable-model-invocation: true\n---\nBody\n",
		},
		outside: "interface:\n  display_name: " + linkedMarker + "\n",
		inside:  "interface:\n  display_name: Inside the project\n",
		output:  ".agents/skills/foo/agents/openai.yaml",
	},
	{
		name: "a hook script kept per tool",
		rel:  "scripts/claude/x.sh",
		specs: map[string]string{
			"hooks/x.yaml": "name: x\nevent: PreToolUse\nmatcher: Bash\ncommand: .claude/hooks/x.sh\n",
		},
		outside: "#!/bin/sh\necho " + linkedMarker + "\n",
		inside:  "#!/bin/sh\necho Inside the project\n",
		output:  ".claude/hooks/x.sh",
	},
	{
		name: "a hook script kept for every tool",
		rel:  "scripts/x.sh",
		specs: map[string]string{
			"hooks/x.yaml": "name: x\nevent: PreToolUse\nmatcher: Bash\ncommand: .claude/hooks/x.sh\n",
		},
		outside: "#!/bin/sh\necho " + linkedMarker + "\n",
		inside:  "#!/bin/sh\necho Inside the project\n",
		output:  ".claude/hooks/x.sh",
	},
}

// sideFileProject is a project whose specs make sync read side.rel, and
// the path of that file in the project layer. The hook script folder
// exists only there, so the personal layer is covered by the skill.
func sideFileProject(t *testing.T, side sideFile, layer string) (root, secret, file string) {
	t.Helper()
	root, secret = instructionsProject(t)
	writeFile(t, secret, side.outside)
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")
	for rel, body := range side.specs {
		writeFile(t, filepath.Join(root, layer, filepath.FromSlash(rel)), body)
	}
	return root, secret, filepath.Join(layer, filepath.FromSlash(side.rel))
}

func sideFileLayers(side sideFile) []string {
	if strings.HasPrefix(side.rel, "scripts/") {
		return []string{config.SourceBaseDir}
	}
	return []string{config.SourceBaseDir, defaultProjectUser}
}

func TestSync_StopsOnASideFileLinkedOutOfTheProject(t *testing.T) {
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
		"a linked folder that holds the file": func(t *testing.T, _, link, secret string) {
			t.Helper()
			if err := os.Rename(secret, filepath.Join(filepath.Dir(secret), filepath.Base(link))); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, filepath.Dir(secret), filepath.Dir(link))
		},
	}
	for _, side := range sideFiles {
		for _, layer := range sideFileLayers(side) {
			for name, makeLink := range shapes {
				t.Run(side.name+"/"+layer+"/"+name, func(t *testing.T) {
					root, secret, file := sideFileProject(t, side, layer)
					makeLink(t, root, filepath.Join(root, file), secret)
					target := secret
					if name == "a linked folder that holds the file" {
						target = filepath.Join(filepath.Dir(secret), filepath.Base(file))
					}

					assertInstructionsRefused(t, runSync(t, "--gitignore=off"), root, filepath.ToSlash(file), target)
				})
			}
		}
	}
}

func TestSync_KeepsASideFileLinkedInsideTheProject(t *testing.T) {
	for _, side := range sideFiles {
		for _, layer := range sideFileLayers(side) {
			t.Run(side.name+"/"+layer, func(t *testing.T) {
				root, _, file := sideFileProject(t, side, layer)
				kept := filepath.Join(root, "docs", filepath.Base(file))
				writeFile(t, kept, side.inside)
				link := filepath.Join(root, file)
				testutil.SymlinkOrSkip(t, relativeTo(t, link, kept), link)

				if err := runSync(t, "--gitignore=off"); err != nil {
					t.Fatalf("sync with %s linked inside the project: %v", file, err)
				}
				if got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(side.output))); err != nil || !strings.Contains(string(got), "Inside the project") {
					t.Errorf("%s misses the text linked inside the project: %q, %v", side.output, got, err)
				}
			})
		}
	}
}

// A spec folder, a personal folder or a source folder that is itself a
// link is how a worktree or a second checkout shares one set of specs.
func TestSync_KeepsSideFilesInALinkedFolderOutsideTheProject(t *testing.T) {
	for _, side := range sideFiles {
		folders := map[string]string{config.SourceBaseDir: config.SourceBaseDir}
		if !strings.HasPrefix(side.rel, "scripts/") {
			folders[filepath.Join(config.SourceBaseDir, "skills")] = config.SourceBaseDir
			folders[defaultProjectUser] = defaultProjectUser
		}
		for folder, layer := range folders {
			t.Run(side.name+"/"+folder, func(t *testing.T) {
				root, _, file := sideFileProject(t, side, layer)
				writeFile(t, filepath.Join(root, file), side.inside)
				shared := filepath.Join(t.TempDir(), "shared")
				if err := os.Rename(filepath.Join(root, folder), shared); err != nil {
					t.Fatal(err)
				}
				testutil.SymlinkOrSkip(t, shared, filepath.Join(root, folder))

				if err := runSync(t, "--gitignore=off"); err != nil {
					t.Fatalf("sync with %s linked to a shared folder: %v", folder, err)
				}
				if got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(side.output))); err != nil || !strings.Contains(string(got), "Inside the project") {
					t.Errorf("%s misses the text of the linked folder: %q, %v", side.output, got, err)
				}
			})
		}
	}
}

func TestSync_StopsOnASideFileLinkedOutOfALinkedFolder(t *testing.T) {
	for _, side := range sideFiles {
		t.Run(side.name, func(t *testing.T) {
			root, secret, file := sideFileProject(t, side, config.SourceBaseDir)
			shared := filepath.Join(t.TempDir(), "shared")
			if err := os.Rename(filepath.Join(root, config.SourceBaseDir), shared); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, shared, filepath.Join(root, config.SourceBaseDir))
			testutil.SymlinkOrSkip(t, secret, filepath.Join(root, file))

			assertInstructionsRefused(t, runSync(t, "--gitignore=off"), root, filepath.ToSlash(file), secret)
		})
	}
}

func TestCommands_ReportASideFileLinkedOutOfTheProject(t *testing.T) {
	commands := map[string][]string{
		"check":   {"sync", "--check"},
		"dry run": {"sync", "--dry-run"},
	}
	for _, side := range sideFiles {
		for name, args := range commands {
			t.Run(side.name+"/"+name, func(t *testing.T) {
				root, secret, file := sideFileProject(t, side, config.SourceBaseDir)
				testutil.SymlinkOrSkip(t, secret, filepath.Join(root, file))

				var out string
				var err error
				printed := captureStdout(t, func() { out, err = runCLI(t, args...) })
				assertInstructionsRefused(t, err, root, filepath.ToSlash(file), secret)
				if strings.Contains(out+printed, linkedMarker) {
					t.Errorf("%s printed the linked text:\n%s%s", name, out, printed)
				}
			})
		}
	}
}

// The scripts folder is no source folder: a hook command names any file
// below it, so one linked to a folder outside the project would hand
// over that folder's files by name.
func TestSync_StopsOnAScriptsFolderLinkedOutOfTheProject(t *testing.T) {
	for name, command := range map[string]string{
		"a script kept per tool":       ".claude/hooks/x.sh",
		"a script kept for every tool": ".agnostic-ai/scripts/x.sh",
	} {
		t.Run(name, func(t *testing.T) {
			root, secret := instructionsProject(t)
			writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")
			writeFile(t, filepath.Join(root, config.SourceBaseDir, "hooks", "x.yaml"), "name: x\nevent: PreToolUse\nmatcher: Bash\ncommand: "+command+"\n")
			script := filepath.Join(filepath.Dir(secret), "x.sh")
			if err := os.Rename(secret, script); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, filepath.Dir(secret), filepath.Join(root, config.SourceBaseDir, "scripts"))

			assertInstructionsRefused(t, runSync(t, "--gitignore=off"), root, ".agnostic-ai/scripts/x.sh", script)
		})
	}
}

func TestSync_KeepsAScriptForEveryToolInALinkedSpecFolder(t *testing.T) {
	root, _ := instructionsProject(t)
	shared := filepath.Join(t.TempDir(), "shared")
	writeFile(t, filepath.Join(shared, "AGNOSTIC_AI.md"), "Project notes.\n")
	writeFile(t, filepath.Join(shared, "hooks", "x.yaml"), "name: x\nevent: PreToolUse\nmatcher: Bash\ncommand: .agnostic-ai/scripts/x.sh\n")
	writeFile(t, filepath.Join(shared, "scripts", "x.sh"), "#!/bin/sh\necho Inside the shared folder\n")
	testutil.SymlinkOrSkip(t, shared, filepath.Join(root, config.SourceBaseDir))

	if err := runSync(t, "--gitignore=off"); err != nil {
		t.Fatalf("sync with a linked spec folder: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(root, ".claude", "hooks", "x.sh")); err != nil || !strings.Contains(string(got), "Inside the shared folder") {
		t.Errorf(".claude/hooks/x.sh misses the script of the linked folder: %q, %v", got, err)
	}
}

// A command that names its script by the scripts folder path keeps the
// older, stricter rule: the script must resolve inside that folder, so
// a link is an error even when it stays inside the project.
func TestSync_StopsOnALinkedScriptNamedByItsScriptsFolderPath(t *testing.T) {
	for name, inside := range map[string]bool{"outside the project": false, "inside the project": true} {
		t.Run(name, func(t *testing.T) {
			root, secret := instructionsProject(t)
			writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n")
			writeFile(t, filepath.Join(root, config.SourceBaseDir, "hooks", "x.yaml"), "name: x\nevent: PreToolUse\nmatcher: Bash\ncommand: .agnostic-ai/scripts/x.sh\n")
			target := secret
			if inside {
				target = filepath.Join(root, "docs", "x.sh")
				writeFile(t, target, "#!/bin/sh\necho "+linkedMarker+"\n")
			}
			if err := os.MkdirAll(filepath.Join(root, config.SourceBaseDir, "scripts"), 0o755); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, target, filepath.Join(root, config.SourceBaseDir, "scripts", "x.sh"))

			err := runSync(t, "--gitignore=off")
			if err == nil || !strings.Contains(err.Error(), "resolves outside the scripts directory") {
				t.Fatalf("sync error = %v, want the scripts folder rule", err)
			}
			if _, statErr := os.Stat(filepath.Join(root, ".claude", "hooks", "x.sh")); !os.IsNotExist(statErr) {
				t.Errorf(".claude/hooks/x.sh exists after the refusal: %v", statErr)
			}
		})
	}
}
