package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/spec"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// An import preview runs on a copy of the project. A project file sync
// reads under the link rule must not reach the copy as a plain file
// holding the outside text, or the diff prints that text.
func TestImportPreview_StopsOnAFileLinkedOutOfTheProject(t *testing.T) {
	cases := []struct {
		name   string
		source string
		link   string
		native map[string]string
		// dirs are folder links, project-relative, to make first.
		dirs map[string]string
	}{
		{
			name:   "spec file",
			source: "claude",
			link:   ".agnostic-ai/rules/foo.md",
			native: map[string]string{".claude/rules/foo.md": "# Native rule\n"},
		},
		{
			name:   "personal spec file",
			source: "claude",
			link:   ".agnostic-ai/local/rules/foo.md",
			native: map[string]string{"CLAUDE.md": "# Claude notes\n"},
		},
		{
			name:   "instructions file",
			source: "claude",
			link:   ".agnostic-ai/AGNOSTIC_AI.md",
			native: map[string]string{"CLAUDE.md": "# Claude notes\n\nKeep it short.\n"},
		},
		{
			name:   "overlay",
			source: "codex",
			link:   ".agnostic-ai/overlays/codex.config.toml",
			native: map[string]string{".codex/config.toml": "model = \"o3\"\n"},
		},
		{
			name:   "claude settings overlay",
			source: "claude",
			link:   ".agnostic-ai/overlays/claude.settings.json",
			native: map[string]string{".claude/settings.json": "{\"model\": \"opus\"}\n"},
		},
		{
			name:   "spec file in a source folder linked inside the project",
			source: "claude",
			link:   "docs/rules/foo.md",
			native: map[string]string{".claude/rules/foo.md": "# Native rule\n"},
			dirs:   map[string]string{".agnostic-ai/rules": "docs/rules"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, secret := instructionsProject(t)
			for rel, body := range tc.native {
				writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), body)
			}
			for rel, target := range tc.dirs {
				dir := filepath.Join(root, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(target)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
					t.Fatal(err)
				}
				testutil.SymlinkOrSkip(t, relativeTo(t, dir, filepath.Join(root, filepath.FromSlash(target))), dir)
			}
			link := filepath.Join(root, filepath.FromSlash(tc.link))
			if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, relativeTo(t, link, secret), link)

			var out string
			var err error
			printed := captureStdout(t, func() { out, err = runCLI(t, "import", tc.source, "--dry-run", "--diff") })
			if strings.Contains(out+printed, linkedMarker) {
				t.Fatalf("the preview printed the linked text:\n%s%s", out, printed)
			}
			if _, ok := errors.AsType[*config.LinkRefusal](err); !ok {
				t.Fatalf("want a link refusal, got %v\n%s%s", err, out, printed)
			}
			for _, want := range []string{filepath.Base(tc.link), secret} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal does not name %s: %v", want, err)
				}
			}
			if got, err := os.ReadFile(secret); err != nil || string(got) != linkedMarker+"\n" {
				t.Errorf("the preview changed the linked file: %q, %v", got, err)
			}
		})
	}
}

// A file the import neither loads as a spec nor writes, such as a note
// in the spec folder, a skill asset or a hook script, still reaches the
// copy: a real import accepts it too, and the preview prints none of its
// text. A native tool file the import reads is refused (see
// TestImport_StopsOnANativeFileLinkedWhereSyncRefuses).
func TestImportPreview_KeepsALinkedFileTheImportDoesNotRead(t *testing.T) {
	for _, rel := range []string{
		".agnostic-ai/memory/note.md",
		".agnostic-ai/notes.md",
		".agnostic-ai/rules/README.txt",
		".agnostic-ai/skills/foo/notes.md",
		".agnostic-ai/overlays/claude.settings.hook-events.json",
		".agnostic-ai/scripts/x.sh",
	} {
		t.Run(rel, func(t *testing.T) {
			root, secret := instructionsProject(t)
			writeFile(t, filepath.Join(root, "CLAUDE.md"), "# Claude notes\n")
			link := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, secret, link)

			var err error
			captureStdout(t, func() { _, err = runCLI(t, "import", "claude", "--dry-run", "--diff") })
			if _, refused := errors.AsType[*config.LinkRefusal](err); refused {
				t.Fatalf("the preview refused %s: %v", rel, err)
			}
		})
	}
}

// A source folder outside the project is copied on its own. A spec file
// there that links elsewhere is refused before the diff reads it.
func TestImportPreview_StopsOnASpecLinkedOutOfAnOutsideSourceFolder(t *testing.T) {
	root, secret := instructionsProject(t)
	rules := filepath.Join(t.TempDir(), "rules")
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\nsources:\n  rules: "+filepath.ToSlash(rules)+"\n")
	writeFile(t, filepath.Join(root, ".claude", "rules", "foo.md"), "# Native rule\n")
	if err := os.MkdirAll(rules, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, secret, filepath.Join(rules, "foo.md"))

	var err error
	captureStdout(t, func() { _, err = runCLI(t, "import", "claude", "--dry-run", "--diff") })
	if _, ok := errors.AsType[*config.LinkRefusal](err); !ok {
		t.Fatalf("want a link refusal, got %v", err)
	}
	if !strings.Contains(err.Error(), secret) {
		t.Errorf("the refusal does not name %s: %v", secret, err)
	}
}

// The guard keeps an overlay as it was to put it back after the run. One
// that is a link leading outside the project is refused, not read.
func TestLocalImportGuardSave_RefusesAnOverlayLinkedOutOfTheProject(t *testing.T) {
	root, secret := instructionsProject(t)
	overlay := codexOverlayPath(root)
	if err := os.MkdirAll(filepath.Dir(overlay), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, secret, overlay)
	g := &localImportGuard{overlays: map[string]spec.Kind{overlay: spec.KindSettings}}

	saved := map[string]*savedImportFile{}
	var dirs []string
	err := g.save(overlay, saved, &dirs)
	if _, ok := errors.AsType[*config.LinkRefusal](err); !ok {
		t.Fatalf("want a link refusal, got %v", err)
	}
	if prior := saved[overlay]; prior != nil && strings.Contains(string(prior.data), linkedMarker) {
		t.Errorf("the guard read the linked text: %q", prior.data)
	}
}
