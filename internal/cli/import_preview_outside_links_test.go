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

// A real import reads no file through a folder link that leads to a
// folder Git ignores, at a place no importer opens by name: the search
// for nested config does not follow it. The preview copy holds such a
// link as a plain folder, so the search of the copy must stay out of
// it, or the diff prints a nested entry file the import never reads
// (#4575). The plan matches the import's, and a link to a folder Git
// keeps gives the nested file at its own path, not under the link.
func TestImportPreview_PrintsNothingFromAFolderLinkedToAnIgnoredFolder(t *testing.T) {
	type layout struct{ label, link string }
	layouts := []layout{
		{label: "sub", link: "sub"},
		{label: "deep", link: "pkg/deep/sub"},
	}
	for _, source := range []string{"codex", "claude", "gemini", "kimi", "windsurf", "cursor", "all"} {
		for _, l := range layouts {
			t.Run(source+" "+l.label, func(t *testing.T) {
				printed, err := previewAndImport(t, func(t *testing.T, root, _ string) {
					t.Helper()
					writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex, gemini, kimi, windsurf, cursor]\n")
					writeFile(t, filepath.Join(root, ".gitignore"), "ignored/\n")
					writeFile(t, filepath.Join(root, "AGENTS.md"), "# Root notes\n")
					writeFile(t, filepath.Join(root, "pkg", "main.go"), "package pkg\n")
					outsideEntryFiles(t, filepath.Join(root, "ignored", "private"))
					at := filepath.Join(root, filepath.FromSlash(l.link))
					if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
						t.Fatal(err)
					}
					testutil.SymlinkOrSkip(t, relativeTo(t, at, filepath.Join(root, "ignored", "private")), at)
				}, source)
				if err != nil {
					t.Fatalf("preview: %v\n%s", err, printed)
				}
				if strings.Contains(printed, linkedMarker) {
					t.Errorf("the preview printed text from behind the link:\n%s", printed)
				}
			})
		}
	}
	t.Run("kept", func(t *testing.T) {
		printed, err := previewAndImport(t, func(t *testing.T, root, _ string) {
			t.Helper()
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n")
			writeFile(t, filepath.Join(root, ".gitignore"), "ignored/\n")
			writeFile(t, filepath.Join(root, "AGENTS.md"), "# Root notes\n")
			writeFile(t, filepath.Join(root, "kept", "AGENTS.md"), "Nested folder notes.\n")
			testutil.SymlinkOrSkip(t, "kept", filepath.Join(root, "sub"))
		}, "codex")
		if err != nil {
			t.Fatalf("preview: %v\n%s", err, printed)
		}
		if strings.Contains(printed, "rules/sub.md") || !strings.Contains(printed, "rules/kept.md") {
			t.Errorf("want the nested file at its own path only:\n%s", printed)
		}
	})
}

// A folder link to a folder Git ignores at a place an importer opens by
// name, such as a leading part of a configured rules folder or a spec
// folder, is read through by a real import, so the preview copies it as
// before and its plan matches the import's.
func TestImportPreview_CopiesAnIgnoredFolderLinkAnImporterOpensByName(t *testing.T) {
	cases := []struct {
		name, source, config, link, target string
		files                              map[string]string
		// want is a plan line, or with absent set one the plan must
		// not hold.
		want   string
		absent bool
	}{
		{
			name: "rules folder below a scope", source: "windsurf",
			config: "outputs:\n  windsurf:\n    rules-dir: docs/rules\n",
			link:   "pkg/docs", target: "../ignored/d",
			files: map[string]string{"ignored/d/rules/w.md": "Linked rule.\n"},
			want:  "create    .agnostic-ai/rules/pkg/w.md",
		},
		{
			name: "rules folder at the root", source: "windsurf",
			config: "outputs:\n  windsurf:\n    rules-dir: docs/rules\n",
			link:   "docs", target: "ignored/d",
			files: map[string]string{"ignored/d/rules/w.md": "Linked rule.\n"},
			want:  "create    .agnostic-ai/rules/w.md",
		},
		{
			name: "file an output names", source: "ellipsis",
			config: "outputs:\n  ellipsis:\n    review-file: ci/review.yaml\n",
			link:   "ci", target: "ignored/ci",
			files: map[string]string{"ignored/ci/review.yaml": "ellipsis:\n  kind: code_review\n  name: api-review\nreviewers:\n  - name: bugs\n    claude_code:\n      prompt: Find bugs.\n"},
			want:  "create    .agnostic-ai/reviews/",
		},
		{
			name: "spec folder", source: "codex",
			link: ".agnostic-ai/rules", target: "../ignored/r",
			files: map[string]string{"ignored/r/pkg.md": "Old rule.\n", "pkg/AGENTS.md": "Nested notes.\n"},
			// The existing spec is read through the link and skipped,
			// so the plan neither replaces it nor stops.
			want: "replace   .agnostic-ai/rules/pkg.md", absent: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, _ := nativeLinkProject(t)
			writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex, windsurf, ellipsis]\n"+tc.config)
			writeFile(t, filepath.Join(root, ".gitignore"), ".env\nignored/\n")
			writeFile(t, filepath.Join(root, "AGENTS.md"), "# Root notes\n")
			for rel, body := range tc.files {
				writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), body)
			}
			link := filepath.Join(root, filepath.FromSlash(tc.link))
			if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, filepath.FromSlash(tc.target), link)

			var err error
			out := captureStdout(t, func() { _, err = runCLI(t, "import", tc.source, "--dry-run", "--diff") })
			if err != nil {
				t.Fatalf("preview: %v\n%s", err, out)
			}
			if strings.Contains(out, tc.want) == tc.absent {
				t.Errorf("want %q absent=%v in the plan:\n%s", tc.want, tc.absent, out)
			}
		})
	}
}
