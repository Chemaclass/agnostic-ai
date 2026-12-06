//go:build !windows

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A file or folder the user cannot read is no reason for the preview to
// stop when the real import never reads it. Where an importer does read
// it, the preview stops as the import does, with the same message.
func TestImportPreview_EndsAsTheImportOnAnUnreadableFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file of mode 000")
	}
	const ignore = "private/\n"
	cases := []struct {
		name, source string
		// locked is the path, project-relative or below the outside
		// folder when it starts with "out/", made unreadable; a trailing
		// slash makes it a folder.
		locked string
		// mode is the mode locked gets, 000 when unset.
		mode fs.FileMode
		// lockedFile is a file below locked made unreadable first.
		lockedFile string
		files      map[string]string
		links      map[string]string
		// stops holds the start of the message both end with, or "".
		stops string
	}{
		{name: "file no importer reads", source: "codex", locked: "pkg/secret.txt"},
		{name: "file behind a folder link out of the project", source: "codex",
			locked: "out/notes/secret.txt", links: map[string]string{"sub": "out"}},
		{name: "file behind a folder link to an ignored folder", source: "codex",
			locked: "private/secret.txt", links: map[string]string{"sub": "private"}},
		{name: "link at the root to an unreadable ignored file", source: "codex",
			locked: "private/secret.txt", links: map[string]string{"sl": "private/secret.txt"}},
		{name: "spec rule no importer reads", source: "codex", locked: ".agnostic-ai/rules/x.md"},
		{name: "folder no importer walks, behind a folder link out of the project", source: "codex",
			locked: "out/locked/", links: map[string]string{"sub": "out"}},
		{name: "tool folder link to a folder out of the project that opens but does not list", source: "claude",
			locked: "out/", mode: 0o300, files: map[string]string{"out/rules/r.md": "Rule r\n"}, links: map[string]string{".claude/ext": "out"}},
		{name: "skill folder link to a folder out of the project that opens but does not list", source: "claude",
			locked: "out/", mode: 0o300, files: map[string]string{"out/SKILL.md": "---\nname: s\ndescription: d\n---\nBody\n"}, links: map[string]string{".claude/skills/s": "out"}},
		{name: "tool folder link to a folder out of the project that lists but does not open", source: "claude",
			locked: "out/", mode: 0o600, files: map[string]string{"out/rules/r.md": "Rule r\n"}, links: map[string]string{".claude/ext": "out"}},
		{name: "instructions file an importer reads", source: "codex", locked: "AGENTS.md",
			stops: "read AGENTS.md: open AGENTS.md: permission denied"},
		{name: "nested instructions file an importer reads", source: "codex", locked: "pkg/AGENTS.md",
			stops: "read pkg/AGENTS.md: open pkg/AGENTS.md: permission denied"},
		{name: "rule in a tool folder", source: "claude", locked: ".claude/rules/p.md",
			stops: "read .claude/rules/p.md: open .claude/rules/p.md: permission denied"},
		{name: "folder the nested search walks", source: "codex", locked: "pkg/locked/",
			stops: "open pkg/locked: permission denied"},
		{name: "folder that lists but does not open, holding a file no importer reads", source: "codex",
			locked: "pkg/", mode: 0o644, files: map[string]string{"pkg/a.txt": "a\n"}},
		{name: "folder that lists but does not open, holding a nested instructions file", source: "codex",
			locked: "pkg/", mode: 0o644, files: map[string]string{"pkg/AGENTS.md": "Nested\n"},
			stops: "read pkg/AGENTS.md: open pkg/AGENTS.md: permission denied"},
		{name: "folder that lists but does not open, holding a folder the search walks", source: "codex",
			locked: "pkg/", mode: 0o644, files: map[string]string{"pkg/sub/AGENTS.md": "Nested\n"},
			stops: "open pkg/sub: permission denied"},
		{name: "folder that lists but does not open, holding a folder the search walks and a file", source: "codex",
			locked: "pkg/", mode: 0o644, files: map[string]string{"pkg/sub/AGENTS.md": "Nested\n", "pkg/z.txt": "z\n"},
			stops: "open pkg/sub: permission denied"},
		{name: "folder that lists but does not open, holding .git and an instructions file", source: "codex",
			locked: "pkg/", mode: 0o644, files: map[string]string{"pkg/AGENTS.md": "Nested\n", "pkg/.git": "gitdir: elsewhere\n"},
			stops: "read pkg/AGENTS.md: open pkg/AGENTS.md: permission denied"},
		{name: "skill folder that opens but does not list", source: "codex",
			locked: ".agents/skills/s/", mode: 0o300, files: map[string]string{".agents/skills/s/SKILL.md": "---\nname: s\ndescription: d\n---\nBody\n"},
			stops: "copy skill s: open .agents/skills/s: permission denied"},
		{name: "skill folder that opens but does not list or write", source: "codex",
			locked: ".agents/skills/s/", mode: 0o100, files: map[string]string{".agents/skills/s/SKILL.md": "---\nname: s\ndescription: d\n---\nBody\n"},
			stops: "copy skill s: open .agents/skills/s: permission denied"},
		{name: "tool skill folder that opens but does not list", source: "claude",
			locked: ".claude/skills/s/", mode: 0o300, files: map[string]string{".claude/skills/s/SKILL.md": "---\nname: s\ndescription: d\n---\nBody\n"},
			stops: "copy skill s: open .claude/skills/s: permission denied"},
		{name: "skill folder that opens but does not list, holding a folder named SKILL.md", source: "codex",
			locked: ".agents/skills/s/", mode: 0o300, files: map[string]string{".agents/skills/s/SKILL.md/inner.md": "i\n"},
			stops: "read skill s: read .agents/skills/s/SKILL.md: is a directory"},
		{name: "folder that opens but does not list, holding a kept SKILL.md", source: "codex",
			locked: "d/", mode: 0o300, files: map[string]string{"agnostic-ai.yaml": "version: 1\ntargets: [claude, codex]\nsources:\n  ignore: d/SKILL.md\n", "d/SKILL.md": "x\n"},
			stops: "open d: permission denied"},
		{name: "folder that opens but does not list, which the nested search walks", source: "codex",
			locked: "pkg/", mode: 0o300, files: map[string]string{"pkg/a.txt": "a\n"},
			stops: "open pkg: permission denied"},
		{name: "spec folder that opens but does not list, which the import writes into", source: "claude",
			locked: ".agnostic-ai/rules/", mode: 0o100, files: map[string]string{".claude/rules/p.md": "Rule p\n"},
			stops: "write .agnostic-ai/rules/p.md: open .agnostic-ai/rules/p.md: permission denied"},
		{name: "tool folder that opens but does not list, holding instructions an importer opens by name", source: "copilot",
			locked: ".github/", mode: 0o300, files: map[string]string{".github/copilot-instructions.md": "# Copilot\n\nUse pnpm.\n", ".github/skills/s/SKILL.md": "---\nname: s\ndescription: d\n---\nBody\n"}},
		{name: "tool folder that opens but does not list, holding unreadable instructions an importer opens by name", source: "copilot",
			locked: ".github/", mode: 0o300, lockedFile: ".github/copilot-instructions.md", files: map[string]string{".github/copilot-instructions.md": "# Copilot\n", ".github/skills/s/SKILL.md": "---\nname: s\ndescription: d\n---\nBody\n"},
			stops: "read .github/copilot-instructions.md: open .github/copilot-instructions.md: permission denied"},
		{name: "tool folder that opens but does not list, holding an unreadable server file an importer opens by name", source: "cursor",
			locked: ".cursor/", mode: 0o300, lockedFile: ".cursor/mcp.json", files: map[string]string{".cursor/mcp.json": "{\"mcpServers\":{}}\n"},
			stops: "read .cursor/mcp.json: open .cursor/mcp.json: permission denied"},
		{name: "tool folder that opens but does not list, holding prompt and chat mode folders an importer opens by name", source: "copilot",
			locked: ".github/", mode: 0o300, files: map[string]string{".github/prompts/p.prompt.md": "---\ndescription: p\n---\nDo p\n", ".github/chatmodes/rev.chatmode.md": "---\ndescription: c\n---\nMode c\n"}},
		{name: "tool folder that opens but does not list, holding settings an importer opens by name one folder down", source: "copilot",
			locked: ".github/", mode: 0o300, files: map[string]string{".github/copilot/settings.json": "{\"model\":\"gpt-5\"}\n"}},
		{name: "tool folder that opens but does not list, holding a server file an importer opens by name one folder down", source: "junie",
			locked: ".junie/", mode: 0o300, files: map[string]string{".junie/mcp/mcp.json": "{\"mcpServers\":{\"s\":{\"command\":\"x\"}}}\n"}},
		{name: "tool folder that opens but does not list, holding a rules folder an importer opens by name", source: "cline",
			locked: ".cline/", mode: 0o300, files: map[string]string{".cline/rules/c.md": "Rule c\n"}},
		{name: "tool folder that opens but does not list, holding instructions and rules an importer opens by name", source: "antigravity",
			locked: ".agent/", mode: 0o300, files: map[string]string{".agent/AGENTS.md": "# Antigravity\n\nUse pnpm.\n", ".agent/rules/g.md": "Rule g\n"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := previewAndImport(t, func(t *testing.T, root, outside string) {
				t.Helper()
				place := func(p string) string {
					if rest, ok := cutOut(p); ok {
						return filepath.Join(outside, rest)
					}
					return filepath.Join(root, p)
				}
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex]\n")
				writeFile(t, filepath.Join(root, ".gitignore"), ignore)
				if tc.locked != "AGENTS.md" {
					writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
				}
				writeFile(t, filepath.Join(root, "private", "keep.txt"), "kept\n")
				for p, text := range tc.files {
					writeFile(t, place(p), text)
				}
				at := place(strings.TrimSuffix(tc.locked, "/"))
				if strings.HasSuffix(tc.locked, "/") {
					if tc.files == nil {
						writeFile(t, filepath.Join(at, "AGENTS.md"), "Locked notes "+linkedMarker+"\n")
					}
					if err := os.MkdirAll(at, 0o755); err != nil {
						t.Fatal(err)
					}
				} else {
					writeFile(t, at, "Locked text "+linkedMarker+"\n")
				}
				for link, target := range tc.links {
					from := place(link)
					if rest, ok := cutOut(target); ok {
						target = relativeTo(t, from, filepath.Join(outside, rest))
					}
					if err := os.MkdirAll(filepath.Dir(from), 0o755); err != nil {
						t.Fatal(err)
					}
					testutil.SymlinkOrSkip(t, target, from)
				}
				if tc.lockedFile != "" {
					if err := os.Chmod(place(tc.lockedFile), 0); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.Chmod(at, tc.mode); err != nil {
					t.Fatal(err)
				}
				// Registered after the temp folders, so it runs before their removal.
				t.Cleanup(func() { _ = os.Chmod(at, 0o700) })
			}, tc.source)
			if tc.stops == "" {
				if err != nil {
					t.Fatalf("the preview stops: %v", err)
				}
				return
			}
			if err == nil || err.Error() != tc.stops {
				t.Fatalf("the preview ends with %v, want %q as the import", err, tc.stops)
			}
		})
	}
}

// A run can leave in the copy a folder its owner cannot list, such as a
// spec folder of mode 0300 the import wrote into. The copy is removed
// all the same.
func TestRemoveImportPreviewDir_RemovesAFolderItCannotList(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root lists a folder of mode 0300")
	}
	// The removal takes only a prefixed folder right below the temp dir.
	t.Setenv("TMPDIR", t.TempDir())
	dir := filepath.Join(os.TempDir(), importPreviewDirPrefix+"locked")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(dir, "project", ".agnostic-ai", "rules")
	writeFile(t, filepath.Join(locked, "p.md"), "Rule p\n")
	if err := os.Chmod(locked, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(locked, 0o700)
	})
	removeImportPreviewDir(dir)
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the preview copy is still there: %v", err)
	}
}

// The open of a file can fail although its mode lets its owner read it,
// as when an access list denies the read. The copy must still hold it
// as a file nobody reads, so a reader there fails as in the project.
func TestLockedPreviewFile_HoldsNoReadPermission(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any file")
	}
	to := filepath.Join(t.TempDir(), "f")
	if err := lockedPreviewFile(to, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(to, 0o600) })
	info, err := os.Stat(to)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got&0o444 != 0 {
		t.Fatalf("the copy of an unreadable file has mode %v, readable", got)
	}
	if _, err := os.ReadFile(to); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("a read of the copy ends with %v, want permission denied", err)
	}
}

// Two links whose paths differ only in where the folder separators fall
// each keep their own locked folder in the copy.
func TestImportPreview_TwoLockedFolderLinksWithNamesThatJoinTheSame(t *testing.T) {
	withoutUserAllowList(t)
	if os.Geteuid() == 0 {
		t.Skip("root lists a folder of mode 300")
	}
	_, err := previewAndImport(t, func(t *testing.T, root, outside string) {
		t.Helper()
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude]\n")
		writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
		for i, link := range []string{".claude/a/b__c", ".claude/a__b/c"} {
			dir := filepath.Join(outside, fmt.Sprintf("o%d", i))
			writeFile(t, filepath.Join(dir, "rules", "r.md"), "Rule\n")
			from := filepath.Join(root, filepath.FromSlash(link))
			if err := os.MkdirAll(filepath.Dir(from), 0o755); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, relativeTo(t, from, dir), from)
			if err := os.Chmod(dir, 0o300); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		}
	}, "claude")
	if err != nil {
		t.Fatalf("the preview stops: %v", err)
	}
}

// A link in a tool folder to an outside folder the user can list, whose
// subfolder cannot be listed or entered, is passed by in the project's
// walks: the preview passes it by too, plans what the import writes, and
// names the link as not imported, not the files below it (#4779).
func TestImportPreview_PassesALinkToAFolderWithALockedSubfolder(t *testing.T) {
	withoutUserAllowList(t)
	if os.Geteuid() == 0 {
		t.Skip("root enters a locked folder")
	}
	for _, locked := range []string{"agents", "skills", ""} {
		t.Run("locked "+locked, func(t *testing.T) {
			printed, err := previewAndImport(t, func(t *testing.T, root, outside string) {
				t.Helper()
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
				writeFile(t, filepath.Join(root, "CLAUDE.md"), "# Notes\n")
				writeFile(t, filepath.Join(outside, "rules", "r.md"), "Outside rule.\n")
				writeFile(t, filepath.Join(outside, "agents", "a.md"), "---\nname: a\n---\nAgent.\n")
				writeFile(t, filepath.Join(outside, "skills", "s", "SKILL.md"), "---\nname: s\ndescription: d\n---\nSkill.\n")
				if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o755); err != nil {
					t.Fatal(err)
				}
				testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(root, ".claude", "ext"), outside), filepath.Join(root, ".claude", "ext"))
				if locked != "" {
					dir := filepath.Join(outside, locked)
					if err := os.Chmod(dir, 0o300); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
				}
			}, "claude")
			if err != nil {
				t.Fatalf("preview: %v\n%s", err, printed)
			}
			if strings.Contains(printed, ".claude/ext/rules/r.md") {
				t.Errorf("the preview lists a file below the link:\n%s", printed)
			}
		})
	}
}
