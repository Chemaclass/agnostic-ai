package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

const relativeOutsideNote = "Note from beside the project."

// relativeOutsideImportProject makes a project whose instructions inline
// `@../notes/n.md`, a file beside the project, and returns the project
// and the notes folder.
func relativeOutsideImportProject(t *testing.T, base string) (root, notes string) {
	t.Helper()
	root = filepath.Join(base, "proj")
	notes = filepath.Join(base, "notes")
	writeFile(t, filepath.Join(notes, "n.md"), relativeOutsideNote+"\n")
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\nsync:\n  resolve-imports: inline\n")
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n\n@../notes/n.md\n")
	return root, notes
}

// A use preview runs in a temp copy, but a relative `@../` line still
// reads beside the project, so the preview plans what sync writes
// (#4843).
func TestUseDryRun_ReadsARelativeImportBesideTheProject(t *testing.T) {
	for name, inRepository := range map[string]bool{"no repository": false, "tracked in the repository": true} {
		t.Run(name, func(t *testing.T) {
			isolateGit(t)
			base := t.TempDir()
			root, notes := relativeOutsideImportProject(t, base)
			useDryRunProject(t)
			if inRepository {
				git(t, base, "init", "-q")
				git(t, base, "add", "notes")
			} else {
				testutil.AllowInUserConfig(t, notes)
			}
			testutil.Chdir(t, root)
			silence(t)

			out, err := useOutput(t, "use", "codex", "--dry-run")
			if err != nil {
				t.Fatalf("use codex --dry-run: %v\n%s", err, out)
			}
			if !strings.Contains(out, "would create AGENTS.md") {
				t.Errorf("the preview does not plan AGENTS.md:\n%s", out)
			}
			if err := runSync(t); err != nil {
				t.Fatalf("sync: %v", err)
			}
			data, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
			if err != nil || !strings.Contains(string(data), relativeOutsideNote) {
				t.Fatalf("sync did not inline the note: %v\n%s", err, data)
			}
		})
	}
}

// Without the entry, the preview refuses the line and names the folder
// beside the project, never one beside its temp copy.
func TestUseDryRun_NamesTheProjectFolderOfARefusedRelativeImport(t *testing.T) {
	isolateGit(t)
	root, notes := relativeOutsideImportProject(t, t.TempDir())
	useDryRunProject(t)
	testutil.AllowInUserConfig(t)
	testutil.Chdir(t, root)
	silence(t)

	out, err := useOutput(t, "use", "codex", "--dry-run")
	if err == nil || !strings.Contains(err.Error(), projectfs.OutsideFoldersKey) {
		t.Fatalf("want the outside folder refusal, got %v\n%s", err, out)
	}
	if strings.Contains(err.Error(), "agnostic-ai-import-preview") {
		t.Errorf("the refusal names the preview copy: %v", err)
	}
	// The real run is the reference: on Windows both name the temp
	// folder by the short spelling the system hands out.
	real := runSync(t)
	if real == nil || !strings.Contains(err.Error(), real.Error()) || !strings.Contains(real.Error(), filepath.Base(notes)) {
		t.Errorf("the preview ends with\n%v\nsync with\n%v", err, real)
	}
}

// A line that climbs out and comes back in by the project's own name
// reads the project's file in the preview too.
func TestUseDryRun_ReadsARelativeImportThatComesBackIntoTheProject(t *testing.T) {
	isolateGit(t)
	base := t.TempDir()
	root, _ := relativeOutsideImportProject(t, base)
	writeFile(t, filepath.Join(root, "docs", "in.md"), relativeOutsideNote+"\n")
	writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n\n@../proj/docs/in.md\n")
	useDryRunProject(t)
	testutil.AllowInUserConfig(t)
	testutil.Chdir(t, root)
	silence(t)

	out, err := useOutput(t, "use", "codex", "--dry-run")
	if err != nil {
		t.Fatalf("use codex --dry-run: %v\n%s", err, out)
	}
	if err := runSync(t); err != nil {
		t.Fatalf("sync: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
	if err != nil || !strings.Contains(string(data), relativeOutsideNote) {
		t.Fatalf("sync did not inline the note: %v\n%s", err, data)
	}
}

// The preview refuses a line, or fails to open it, with the words sync
// uses, for a project in a folder no link leads through.
func TestUseDryRun_EndsAsSyncOnARefusedOrMissingRelativeImport(t *testing.T) {
	for name, c := range map[string]struct {
		line  string
		allow bool
	}{
		"refused": {line: "@../notes/n.md"},
		"missing": {line: "@../notes/missing.md", allow: true},
	} {
		t.Run(name, func(t *testing.T) {
			isolateGit(t)
			base, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			root, notes := relativeOutsideImportProject(t, base)
			writeFile(t, filepath.Join(root, config.SourceBaseDir, "AGNOSTIC_AI.md"), "Project notes.\n\n"+c.line+"\n")
			useDryRunProject(t)
			if c.allow {
				testutil.AllowInUserConfig(t, notes)
			} else {
				testutil.AllowInUserConfig(t)
			}
			testutil.Chdir(t, root)
			silence(t)

			_, preview := useOutput(t, "use", "codex", "--dry-run")
			real := runSync(t)
			if preview == nil || real == nil {
				t.Fatalf("want both to fail, the preview with %v, sync with %v", preview, real)
			}
			if !strings.Contains(preview.Error(), real.Error()) {
				t.Errorf("the preview ends with\n%v\nsync with\n%v", preview, real)
			}
		})
	}
}
