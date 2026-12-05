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
			if _, ok := errors.AsType[*config.LinkRefusal](err); !ok || !strings.Contains(err.Error(), "Git ignores") {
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
	if _, ok := errors.AsType[*config.LinkRefusal](err); !ok || !strings.Contains(err.Error(), "Git ignores") {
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
			if _, ok := errors.AsType[*config.LinkRefusal](err); !ok || !strings.Contains(err.Error(), "Git ignores") {
				t.Fatalf("want a refusal saying Git ignores the target, got %v", err)
			}
			if data, _ := os.ReadFile(filepath.Join(root, "AGENTS.md")); strings.Contains(string(data), linkedMarker) {
				t.Error("AGENTS.md holds the ignored file's text")
			}
		})
	}
}
