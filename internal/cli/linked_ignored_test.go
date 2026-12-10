package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A cloned repository can commit a spec or an instructions file that
// links to .env, which the user creates later and Git ignores (#4546).
func TestSync_StopsOnASpecLinkedToAFileGitIgnores(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file links need privileges on Windows")
	}
	files := append(slices.Clone(instructionsFiles), ".agnostic-ai/rules/style.md")
	for _, file := range files {
		t.Run(file, func(t *testing.T) {
			root := testutil.TempCwd(t)
			silence(t)
			gitInit(t, root)
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex, junie]\n")
			writeFile(t, filepath.Join(root, ".gitignore"), ".env\n")
			writeFile(t, filepath.Join(root, ".env"), linkedMarker+"\n")
			link := filepath.Join(root, filepath.FromSlash(file))
			testutil.SymlinkOrSkip(t, relativeTo(t, link, filepath.Join(root, ".env")), link)
			// Tracked, as a clone checks it out: sync keeps the personal
			// folder out of Git, yet a tracked file there is not ignored.
			git(t, root, "add", "-f", file)

			err := runSync(t, "--gitignore=off")
			if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok || !strings.Contains(err.Error(), "Git ignores") {
				t.Fatalf("want a refusal saying Git ignores the target, got %v", err)
			}
			if strings.Contains(err.Error(), linkedMarker) {
				t.Errorf("the refusal leaks the linked text: %v", err)
			}
			for _, out := range []string{"AGENTS.md", ".junie/AGENTS.md"} {
				if data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(out))); strings.Contains(string(data), linkedMarker) {
					t.Errorf("%s holds the ignored file's text", out)
				}
			}
		})
	}
}

// On a disk that ignores letter case, a link spelled with a look-alike
// letter, ſ (U+017F) for s, opens the ignored file while Git, asked about
// the name as written, does not ignore it (#4572).
func TestSync_StopsOnALinkToAnIgnoredFileSpelledWithALookAlikeLetter(t *testing.T) {
	root := testutil.TempCwd(t)
	silence(t)
	gitInit(t, root)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex]\n")
	writeFile(t, filepath.Join(root, ".gitignore"), "secrets\n")
	writeFile(t, filepath.Join(root, "secrets"), linkedMarker+"\n")
	if _, err := os.Stat(filepath.Join(root, "ſecrets")); err != nil {
		t.Skip("the disk does not open ſ as s")
	}
	link := filepath.Join(root, filepath.FromSlash(instructionsFiles[0]))
	testutil.SymlinkOrSkip(t, filepath.Join("..", "ſecrets"), link)

	err := runSync(t, "--gitignore=off")
	if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok || !strings.Contains(err.Error(), "Git ignores") {
		t.Fatalf("want a refusal saying Git ignores the target, got %v", err)
	}
	for _, want := range []string{filepath.FromSlash(instructionsFiles[0]), "secrets"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %s: %v", want, err)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(root, "AGENTS.md")); strings.Contains(string(data), linkedMarker) {
		t.Error("AGENTS.md holds the ignored file's text")
	}
}

// A repository made on Linux can commit a link under a decomposed name,
// café.md with the accent as a letter of its own. Git on macOS looks the
// precomposed name up in its index, which does not hold it, so an ignore
// line matching that name makes Git report the tracked link as one it
// ignores, like a link the user made (#4583). Where Git does not
// precompose names, it finds the link in its index itself and sync
// stops all the same.
func TestSync_StopsOnATrackedLinkGitReportsAsIgnored(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file links need privileges on Windows")
	}
	const decomposed, precomposed = "café.md", "café.md"
	for label, line := range map[string]string{"line naming the link": ".agnostic-ai/rules/" + precomposed, "line for the folder": ".agnostic-ai/rules/*"} {
		t.Run(label, func(t *testing.T) {
			root := testutil.TempCwd(t)
			silence(t)
			gitInit(t, root)
			git(t, root, "config", "core.precomposeunicode", "true")
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex]\n")
			writeFile(t, filepath.Join(root, ".gitignore"), ".env\n"+line+"\n")
			writeFile(t, filepath.Join(root, ".env"), linkedMarker+"\n")
			file := ".agnostic-ai/rules/" + decomposed
			testutil.SymlinkOrSkip(t, filepath.Join("..", "..", ".env"), filepath.Join(root, filepath.FromSlash(file)))
			// As a clone checks it out: the index keeps the name as committed.
			git(t, root, "-c", "core.precomposeunicode=false", "add", "-f", file)
			if index := git(t, root, "ls-files", "-z", "--", ".agnostic-ai"); !strings.Contains(index, decomposed) {
				t.Skipf("the disk does not keep the decomposed name: the index holds %q", index)
			}

			err := runSync(t, "--gitignore=off")
			if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok || !strings.Contains(err.Error(), "Git ignores") {
				t.Fatalf("want a refusal saying Git ignores the target, got %v", err)
			}
			if data, _ := os.ReadFile(filepath.Join(root, "AGENTS.md")); strings.Contains(string(data), linkedMarker) {
				t.Error("AGENTS.md holds the ignored file's text")
			}
		})
	}
}

// The use preview loads the specs in a copy of the project, which has
// no .git, and which holds a plain file where a link leads into a folder
// it leaves out. Each read must be checked in the project, or a link the
// real run refuses passes the preview, or is refused under the copy's
// name (#4591).
func TestUseDryRun_StopsOnASpecLinkTheRealRunRefuses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file links need privileges on Windows")
	}
	cases := []struct {
		name, ignore, target, want string
	}{
		{"ignored file", ".env", ".env", "Git ignores"},
		{"ignored file in a tool folder", ".claude/local-secret.md", ".claude/local-secret.md", "Git ignores"},
		{"file in an ignored folder", "secrets/", "secrets/token.md", "Git ignores"},
		{"file in the Git folder", "", ".git/config", "inside a Git folder"},
	}
	for _, tc := range cases {
		for _, tracked := range []bool{true, false} {
			name := tc.name + "/untracked link"
			if tracked {
				name = tc.name + "/tracked link"
			}
			t.Run(name, func(t *testing.T) {
				root, home := useDryRunProject(t)
				silence(t)
				gitInit(t, root)
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude]\n")
				if tc.ignore != "" {
					writeFile(t, filepath.Join(root, ".gitignore"), tc.ignore+"\n")
				}
				target := filepath.Join(root, filepath.FromSlash(tc.target))
				if _, err := os.Stat(target); err != nil {
					writeFile(t, target, linkedMarker+"\n")
				}
				writeFile(t, filepath.Join(root, ".agnostic-ai/rules/base.md"), "---\ndescription: Base\n---\nBase rule.\n")
				link := filepath.Join(root, ".agnostic-ai/rules/linked.md")
				testutil.SymlinkOrSkip(t, relativeTo(t, link, target), link)
				if tracked {
					git(t, root, "add", "-f", ".agnostic-ai/rules/linked.md")
				}
				before := useStateSnapshot(t, root, home)

				out, err := useOutput(t, "use", "claude", "--dry-run")

				if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("want a refusal saying %q, got %v\n%s", tc.want, err, out)
				}
				if strings.Contains(out+err.Error(), linkedMarker) {
					t.Errorf("the preview prints the refused file's text:\n%s\n%v", out, err)
				}
				assertUnchanged(t, before, useStateSnapshot(t, root, home))
				_, realErr := useOutput(t, "use", "claude")
				if realErr == nil || realErr.Error() != err.Error() {
					t.Errorf("the dry run error %q differs from the real run's %v", err, realErr)
				}
			})
		}
	}
}

// The real use writes its fixed runtime lines into .gitignore before it
// loads the specs, so Git then ignores what they name. The preview asks
// Git with those lines too, and ends as the real run does. The real
// import writes them first as well (#4603).
func TestDryRun_AsksGitWithTheGitignoreLinesTheRealRunWritesFirst(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file links need privileges on Windows")
	}
	rule := func(target string) func(t *testing.T, root string) {
		return func(t *testing.T, root string) {
			t.Helper()
			writeFile(t, filepath.Join(root, filepath.FromSlash(target)), linkedMarker+"\n")
			link := filepath.Join(root, ".agnostic-ai/rules/t.md")
			testutil.SymlinkOrSkip(t, relativeTo(t, link, filepath.Join(root, filepath.FromSlash(target))), link)
			git(t, root, "add", "-f", ".agnostic-ai/rules/t.md")
		}
	}
	cases := []struct {
		name string
		// block is the managed .gitignore block the project already has.
		block bool
		build func(t *testing.T, root string)
	}{
		{name: "link into .agnostic-ai/local", build: rule(".agnostic-ai/local/notes.md")},
		{name: "link into .agnostic-ai/packs", build: rule(".agnostic-ai/packs/notes.md")},
		{name: "link to the command lock", build: rule(".agnostic-ai/.command-lock")},
		{name: "review including a local file", build: func(t *testing.T, root string) {
			t.Helper()
			writeFile(t, filepath.Join(root, ".agnostic-ai/local/inc.md"), linkedMarker+"\n")
			writeFile(t, filepath.Join(root, ".agnostic-ai/reviews/rev.md"), "---\nname: rev\ndescription: Review code\n---\n@.agnostic-ai/local/inc.md\n")
		}},
		{name: "local rule linked to an ignored file", build: func(t *testing.T, root string) {
			t.Helper()
			writeFile(t, filepath.Join(root, ".gitignore"), "ignored/\n")
			writeFile(t, filepath.Join(root, "ignored/x.md"), linkedMarker+"\n")
			link := filepath.Join(root, ".agnostic-ai/local/rules/x.md")
			testutil.SymlinkOrSkip(t, relativeTo(t, link, filepath.Join(root, "ignored/x.md")), link)
		}},
		{name: "link into .agnostic-ai/local, block already there", block: true, build: rule(".agnostic-ai/local/notes.md")},
	}
	for _, command := range []string{"use", "import"} {
		for _, tc := range cases {
			t.Run(command+"/"+tc.name, func(t *testing.T) {
				var errs [2]string
				for i, args := range [][]string{{command, "claude", "--dry-run"}, {command, "claude"}} {
					root, home := useDryRunProject(t)
					silence(t)
					gitInit(t, root)
					writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [codex]\n")
					writeFile(t, filepath.Join(root, ".agnostic-ai/AGNOSTIC_AI.md"), "# P\n")
					tc.build(t, root)
					if tc.block {
						writeFile(t, filepath.Join(root, ".gitignore"), withRuntimeIgnores(""))
					}
					before := useStateSnapshot(t, root, home)
					out, err := useOutput(t, args...)
					if note, ok := errors.AsType[*useRollbackNote](err); ok {
						err = note.err
					}
					if err != nil {
						errs[i] = rootless(err.Error(), root, root)
					}
					if i == 0 {
						assertUnchanged(t, before, useStateSnapshot(t, root, home))
						if err != nil && strings.Contains(out+err.Error(), linkedMarker) {
							t.Errorf("the preview prints the refused file's text:\n%s\n%v", out, err)
						}
					}
				}
				if errs[0] != errs[1] {
					t.Errorf("the dry run ends with %q, the real run with %q", errs[0], errs[1])
				}
			})
		}
	}
}

// A review's `@path` line naming a file Git ignores is read during the
// spec load, so the preview asks Git about the file in the project, as
// the real run does (#4591).
func TestUseDryRun_StopsOnAReviewIncludeOfAFileGitIgnores(t *testing.T) {
	for _, ignore := range []string{".env", "secrets/"} {
		t.Run(ignore, func(t *testing.T) {
			root, home := useDryRunProject(t)
			silence(t)
			gitInit(t, root)
			ref := strings.TrimSuffix(ignore, "/")
			if strings.HasSuffix(ignore, "/") {
				ref += "/token.md"
			}
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude]\n")
			writeFile(t, filepath.Join(root, ".gitignore"), ignore+"\n")
			writeFile(t, filepath.Join(root, filepath.FromSlash(ref)), linkedMarker+"\n")
			writeFile(t, filepath.Join(root, ".agnostic-ai/reviews/rev.md"), "---\nname: rev\ndescription: Review code\n---\n@"+ref+"\n")
			before := useStateSnapshot(t, root, home)

			out, err := useOutput(t, "use", "claude", "--dry-run")

			if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok || !strings.Contains(err.Error(), "Git ignores") {
				t.Fatalf("want a refusal saying Git ignores the file, got %v\n%s", err, out)
			}
			if strings.Contains(out+err.Error(), linkedMarker) {
				t.Errorf("the preview prints the refused file's text:\n%s\n%v", out, err)
			}
			assertUnchanged(t, before, useStateSnapshot(t, root, home))
			_, realErr := useOutput(t, "use", "claude")
			if realErr == nil || realErr.Error() != err.Error() {
				t.Errorf("the dry run error %q differs from the real run's %v", err, realErr)
			}
		})
	}
}

// A link the real run loads, to a file Git tracks, previews as the real
// run writes it (#4591).
func TestUseDryRun_PlansASpecLinkedToATrackedFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file links need privileges on Windows")
	}
	root, _ := useDryRunProject(t)
	silence(t)
	gitInit(t, root)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(root, ".gitignore"), ".env\n")
	writeFile(t, filepath.Join(root, "docs/style.md"), "---\ndescription: Style\n---\nStyle rule.\n")
	git(t, root, "add", "docs/style.md")
	link := filepath.Join(root, ".agnostic-ai/rules/style.md")
	testutil.SymlinkOrSkip(t, relativeTo(t, link, filepath.Join(root, "docs/style.md")), link)
	git(t, root, "add", "-f", ".agnostic-ai/rules/style.md")

	out := assertDryRunMatchesRealRun(t, root, "claude")

	if !strings.Contains(out, filepath.FromSlash(".claude/rules/style.md")) {
		t.Errorf("the plan does not list the linked rule:\n%s", out)
	}
}

// A link Git ignores too, as one in the personal folder, is the user's
// own: the real run loads it, and the preview lists what it writes
// (#4591).
func TestUseDryRun_PlansAnIgnoredLinkToAnIgnoredFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file links need privileges on Windows")
	}
	root, _ := useDryRunProject(t)
	silence(t)
	gitInit(t, root)
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude]\n")
	writeFile(t, filepath.Join(root, ".gitignore"), ".env.md\n.agnostic-ai/local/\n")
	writeFile(t, filepath.Join(root, ".env.md"), "---\ndescription: Mine\n---\nMy rule.\n")
	link := filepath.Join(root, ".agnostic-ai/local/rules/mine.md")
	testutil.SymlinkOrSkip(t, relativeTo(t, link, filepath.Join(root, ".env.md")), link)

	out := assertDryRunMatchesRealRun(t, root, "claude")

	if !strings.Contains(out, "mine.md") {
		t.Errorf("the plan does not list the linked rule:\n%s", out)
	}
}

// A hook script must resolve inside the scripts folder. The copy holds a
// plain file where the script links into a folder it leaves out, and a
// link it keeps resolves in the copy, so the folder check is asked at
// the project's script, as the real run asks it (#4591).
func TestUseDryRun_RefusesAHookScriptOutsideTheScriptsFolderAsTheRealRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file links need privileges on Windows")
	}
	for _, folder := range []string{"private", "other"} {
		t.Run(folder, func(t *testing.T) {
			root, home := useDryRunProject(t)
			silence(t)
			gitInit(t, root)
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude]\n")
			writeFile(t, filepath.Join(root, ".gitignore"), "private/\n")
			writeFile(t, filepath.Join(root, ".agnostic-ai/hooks/h.yaml"), "name: h\ndescription: A hook.\non: session-start\ncommand: '\"$CLAUDE_PROJECT_DIR/.agnostic-ai/scripts/s.sh\"'\n")
			script := filepath.Join(root, folder, "s.sh")
			writeFile(t, script, "#!/bin/sh\necho "+linkedMarker+"\n")
			link := filepath.Join(root, ".agnostic-ai/scripts/s.sh")
			testutil.SymlinkOrSkip(t, relativeTo(t, link, script), link)
			git(t, root, "add", "-f", ".agnostic-ai/scripts/s.sh")
			before := useStateSnapshot(t, root, home)

			out, err := useOutput(t, "use", "claude", "--dry-run")

			if _, ok := errors.AsType[*projectfs.LinkRefusal](err); !ok || !strings.Contains(err.Error(), "outside the scripts directory") {
				t.Fatalf("want a refusal saying the script is outside the scripts folder, got %v\n%s", err, out)
			}
			if strings.Contains(out+err.Error(), linkedMarker) {
				t.Errorf("the preview prints the refused file's text:\n%s\n%v", out, err)
			}
			assertUnchanged(t, before, useStateSnapshot(t, root, home))
			_, realErr := useOutput(t, "use", "claude")
			if realErr == nil || realErr.Error() != err.Error() {
				t.Errorf("the dry run error %q differs from the real run's %v", err, realErr)
			}
		})
	}
}
