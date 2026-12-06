//go:build !windows

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// outsideLinkLayouts are projects holding a file that is a link out of
// the project at a place sync, the import or both read or write. Each
// preview must end as its real command does on the same project
// (#4606, #4628).
var outsideLinkLayouts = []struct {
	name, link string
	// native are files written first, project-relative.
	native map[string]string
	// file, when set, makes link a folder link to an outside folder that
	// holds the linked text under this name.
	file string
}{
	{name: "spec rule", link: ".agnostic-ai/rules/x.md"},
	{name: "spec rule the import writes", link: ".agnostic-ai/rules/foo.md",
		native: map[string]string{".claude/rules/foo.md": "# Native rule\n"}},
	{name: "personal spec rule", link: ".agnostic-ai/local/rules/foo.md",
		native: map[string]string{"CLAUDE.md": "# Claude notes\n"}},
	{name: "agent", link: ".agnostic-ai/agents/a.md"},
	{name: "skill", link: ".agnostic-ai/skills/s/SKILL.md"},
	{name: "instructions file", link: ".agnostic-ai/AGNOSTIC_AI.md",
		native: map[string]string{"CLAUDE.md": "# Claude notes\n"}},
	{name: "codex overlay", link: ".agnostic-ai/overlays/codex.config.toml",
		native: map[string]string{".codex/config.toml": "model = \"o3\"\n"}},
	{name: "claude settings overlay", link: ".agnostic-ai/overlays/claude.settings.json",
		native: map[string]string{".claude/settings.json": "{\"model\": \"opus\"}\n"}},
	{name: "overlays folder", link: ".agnostic-ai/overlays", file: "codex.config.toml",
		native: map[string]string{".codex/config.toml": "model = \"o3\"\n"}},
	{name: "native instructions file", link: "CLAUDE.md"},
	{name: "native rule", link: ".claude/rules/r.md"},
	{name: "codex instructions file", link: "AGENTS.md"},
}

func buildOutsideLinkLayout(t *testing.T, root, outside, link, file string, native map[string]string) {
	t.Helper()
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
	if link != "AGENTS.md" {
		writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
	}
	for rel, body := range native {
		writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), body)
	}
	secret := filepath.Join(outside, "x.md")
	if file != "" {
		writeFile(t, filepath.Join(outside, "linked", file), linkedMarker+"\n")
		secret = filepath.Join(outside, "linked")
	} else {
		writeFile(t, secret, linkedMarker+"\n")
	}
	at := filepath.Join(root, filepath.FromSlash(link))
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, relativeTo(t, at, secret), at)
}

func TestUseDryRun_EndsAsTheRealRunOnAFileLinkedOutOfTheProject(t *testing.T) {
	for _, tc := range outsideLinkLayouts {
		for _, tool := range []string{"claude", "codex"} {
			t.Run(tc.name+"/"+tool, func(t *testing.T) {
				var errs [2]error
				var outs [2]string
				for i, args := range [][]string{{"use", tool, "--dry-run"}, {"use", tool}} {
					root, _ := useDryRunProject(t)
					silence(t)
					isolateGit(t)
					gitInit(t, root)
					outside := t.TempDir()
					buildOutsideLinkLayout(t, root, outside, tc.link, tc.file, tc.native)
					outs[i], errs[i] = useOutput(t, args...)
					if errs[i] != nil {
						if note, ok := errors.AsType[*useRollbackNote](errs[i]); ok {
							errs[i] = note.err
						}
						errs[i] = errors.New(rootless(errs[i].Error(), root, outside))
					}
				}
				if strings.Contains(outs[0], linkedMarker) || (errs[0] != nil && strings.Contains(errs[0].Error(), linkedMarker)) {
					t.Errorf("the dry run prints the linked text:\n%s\n%v", outs[0], errs[0])
				}
				if (errs[0] == nil) != (errs[1] == nil) || (errs[0] != nil && errs[0].Error() != errs[1].Error()) {
					t.Errorf("the dry run ends with %v, the real run with %v\n%s", errs[0], errs[1], outs[0])
				}
			})
		}
	}
}

func TestImportPreview_EndsAsTheImportOnAFileLinkedOutOfTheProject(t *testing.T) {
	for _, tc := range outsideLinkLayouts {
		for _, tool := range []string{"claude", "codex"} {
			t.Run(tc.name+"/"+tool, func(t *testing.T) {
				printed, _ := previewAndImport(t, func(t *testing.T, root, outside string) {
					t.Helper()
					buildOutsideLinkLayout(t, root, outside, tc.link, tc.file, tc.native)
				}, tool)
				if strings.Contains(printed, linkedMarker) {
					t.Errorf("the preview prints the linked text:\n%s", printed)
				}
			})
		}
	}
}

// A file the copy took from a link out of the project may still lead
// into a folder the import writes to, such as a rules folder linked to a
// shared one, and the import writes through it.
func TestImportPreview_WritesWhereTheImportWritesThroughALinkOutOfTheProject(t *testing.T) {
	silence(t)
	isolateGit(t)
	build := func(t *testing.T) (root, shared string) {
		t.Helper()
		base := t.TempDir()
		root, shared = filepath.Join(base, "project"), filepath.Join(base, "shared", "rules")
		gitInit(t, root)
		writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
		writeFile(t, filepath.Join(root, config.LocalOverrideFileName), "sync:\n  allow-outside-folders: ["+filepath.ToSlash(shared)+"]\n")
		writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
		writeFile(t, filepath.Join(root, ".claude", "rules", "foo.md"), "# Native rule\n")
		writeFile(t, filepath.Join(shared, "real-foo.md"), "Shared rule.\n")
		testutil.SymlinkOrSkip(t, "real-foo.md", filepath.Join(shared, "foo.md"))
		testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(root, ".agnostic-ai", "rules"), shared), filepath.Join(root, ".agnostic-ai", "rules"))
		return root, shared
	}

	root, shared := build(t)
	testutil.Chdir(t, root)
	preview, err := planImportPreview([]string{"claude"})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	var planned []byte
	for _, e := range preview.entries {
		if e.path == ".agnostic-ai/rules/foo.md" {
			planned = e.after
		}
	}
	if planned == nil {
		t.Fatalf("the plan lost .agnostic-ai/rules/foo.md: %+v", preview.entries)
	}
	if got, _ := os.ReadFile(filepath.Join(shared, "real-foo.md")); string(got) != "Shared rule.\n" {
		t.Fatalf("the preview wrote through the link: %q", got)
	}

	root, shared = build(t)
	testutil.Chdir(t, root)
	if _, err := runCLI(t, "import", "claude", "--overwrite"); err != nil {
		t.Fatalf("import: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(shared, "real-foo.md")); string(got) != string(planned) {
		t.Errorf("the preview plans\n%q\nthe import wrote\n%q", planned, got)
	}
}

// A spec the import writes over, in a source folder reached through a
// link or set outside the project, is a link leading elsewhere. The
// preview ends as the import does, naming the source folder, not its copy.
func TestImportPreview_EndsAsTheImportOnASpecLinkedOutOfASourceFolder(t *testing.T) {
	cases := []struct {
		name, config string
		// rules is the source folder, below the project or the outside
		// folder; link, when set, is a folder link to it.
		rules, link string
	}{
		{name: "source folder linked inside the project", rules: "project/docs/rules", link: ".agnostic-ai/rules"},
		{name: "source folder outside the project", rules: "rules", config: "sources:\n  rules: RULES\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			printed, err := previewAndImport(t, func(t *testing.T, root, outside string) {
				t.Helper()
				base := filepath.Dir(root)
				rules := filepath.Join(outside, filepath.FromSlash(tc.rules))
				if strings.HasPrefix(tc.rules, "project/") {
					rules = filepath.Join(base, filepath.FromSlash(tc.rules))
				}
				conf := strings.ReplaceAll(tc.config, "RULES", filepath.ToSlash(rules))
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n"+conf)
				writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
				writeFile(t, filepath.Join(root, ".claude", "rules", "foo.md"), "# Native rule\n")
				secret := filepath.Join(outside, "x.md")
				writeFile(t, secret, linkedMarker+"\n")
				if err := os.MkdirAll(rules, 0o755); err != nil {
					t.Fatal(err)
				}
				testutil.SymlinkOrSkip(t, relativeTo(t, filepath.Join(rules, "foo.md"), secret), filepath.Join(rules, "foo.md"))
				if tc.link != "" {
					at := filepath.Join(root, filepath.FromSlash(tc.link))
					if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
						t.Fatal(err)
					}
					testutil.SymlinkOrSkip(t, relativeTo(t, at, rules), at)
				}
			}, "claude")
			if err == nil {
				t.Fatalf("the preview does not stop:\n%s", printed)
			}
			if strings.Contains(printed+err.Error(), linkedMarker) {
				t.Errorf("the preview prints the linked text:\n%s\n%v", printed, err)
			}
		})
	}
}

// A run of several sources reports each failed source as it goes. In a
// preview that line names an outside source folder too, not its copy.
func TestImportPreview_NamesAnOutsideSourceFolderInEachSourceFailure(t *testing.T) {
	root, secret := instructionsProject(t)
	rules := filepath.Join(t.TempDir(), "rules")
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\nsources:\n  rules: "+filepath.ToSlash(rules)+"\n")
	writeFile(t, filepath.Join(root, ".claude", "rules", "foo.md"), "# Native rule\n")
	if err := os.MkdirAll(rules, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, secret, filepath.Join(rules, "foo.md"))

	var err error
	stderr := captureStderr(t, func() {
		captureStdout(t, func() { _, err = runCLI(t, "import", "claude", "codex", "--dry-run", "--overwrite") })
	})
	if err == nil {
		t.Fatal("the preview does not stop")
	}
	if strings.Contains(stderr+err.Error(), importPreviewDirPrefix) {
		t.Errorf("the preview names its copy:\n%s\n%v", stderr, err)
	}
	if !strings.Contains(stderr, filepath.Join(rules, "foo.md")) {
		t.Errorf("the source failure does not name %s:\n%s", filepath.Join(rules, "foo.md"), stderr)
	}
}

func TestReplacePathPrefix_ReplacesOnlyAWholeFolder(t *testing.T) {
	dir := filepath.Join("tmp", "source-12")
	msg := "write " + filepath.Join(dir, "a.md") + ": " + filepath.Join("tmp", "source-123", "b.md") + ", " + dir + ": x"
	want := "write " + filepath.Join("rules", "a.md") + ": " + filepath.Join("tmp", "source-123", "b.md") + ", rules: x"
	if got := replacePathPrefix(msg, dir, "rules"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A tool folder linked to an empty folder outside the project: the real
// sync refuses its first write below the link, and so does the dry run,
// though the project holds nothing below it yet (#4657).
func TestUseDryRun_EndsAsTheRealRunOnAToolFolderLinkedOutOfTheProject(t *testing.T) {
	for _, link := range []string{".claude", ".claude/skills"} {
		t.Run(link, func(t *testing.T) {
			var errs [2]error
			var outs [2]string
			for i, args := range [][]string{{"use", "claude", "--dry-run"}, {"use", "claude"}} {
				root, _ := useDryRunProject(t)
				silence(t)
				isolateGit(t)
				gitInit(t, root)
				writeFile(t, config.ConfigFileName, "version: 1\ntargets: [gemini]\n")
				writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n")
				writeFile(t, ".agnostic-ai/skills/k/SKILL.md", "---\nname: k\ndescription: does k\n---\nDo k.\n")
				at := filepath.Join(root, filepath.FromSlash(link))
				if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
					t.Fatal(err)
				}
				outside := t.TempDir()
				testutil.SymlinkOrSkip(t, outside, at)
				outs[i], errs[i] = useOutput(t, args...)
				if errs[i] != nil {
					if note, ok := errors.AsType[*useRollbackNote](errs[i]); ok {
						errs[i] = note.err
					}
					text := rootless(errs[i].Error(), root, root)
					if real, err := filepath.EvalSymlinks(outside); err == nil {
						text = strings.ReplaceAll(text, real, "<outside>")
					}
					errs[i] = errors.New(text)
				}
			}
			if errs[1] == nil {
				t.Fatalf("the real run wrote through the link:\n%s", outs[1])
			}
			if errs[0] == nil || errs[0].Error() != errs[1].Error() {
				t.Errorf("the dry run ends with %v, the real run with %v\n%s", errs[0], errs[1], outs[0])
			}
		})
	}
}

// A spec the import would write over that is a link out of the project
// or to an ignored file, or that sits in a spec folder linked out of the
// project: the import compares it without printing it, so the preview
// ends as the import does and shows no text from it (#4670).
func TestImportPreview_EndsAsTheImportOnASpecItReplacesThroughALink(t *testing.T) {
	for _, tc := range specReplacedThroughALink {
		t.Run(tc.name, func(t *testing.T) {
			printed, _ := previewAndImport(t, func(t *testing.T, root, outside string) {
				t.Helper()
				buildSpecReplacedThroughALink(t, root, outside, tc.build)
			}, "claude")
			if strings.Contains(printed, linkedMarker) {
				t.Errorf("the preview prints the linked text:\n%s", printed)
			}
			if !strings.Contains(printed, "(linked file not shown)") {
				t.Errorf("the diff does not say the linked file is not shown:\n%s", printed)
			}
		})
	}
}

// With --overwrite the import replaces such a spec, and the preview
// plans that without printing the linked text (#4670).
func TestImportPreview_PlansAnOverwriteThroughALinkWithoutItsText(t *testing.T) {
	for _, tc := range specReplacedThroughALink {
		t.Run(tc.name, func(t *testing.T) {
			silence(t)
			isolateGit(t)
			var errs [2]error
			var outs [2]string
			for i, args := range [][]string{{"import", "--dry-run", "--diff", "--overwrite", "claude"}, {"import", "--overwrite", "claude"}} {
				base := t.TempDir()
				root := filepath.Join(base, "project")
				gitInit(t, root)
				buildSpecReplacedThroughALink(t, root, filepath.Join(base, "outside"), tc.build)
				testutil.Chdir(t, root)
				var out string
				printed := captureStdout(t, func() {
					out, errs[i] = runCLI(t, args...)
				})
				outs[i] = printed + out
			}
			if errs[0] != nil || errs[1] != nil {
				t.Fatalf("the preview ends with %v, the import with %v\n%s", errs[0], errs[1], outs[0])
			}
			if strings.Contains(outs[0], linkedMarker) || !strings.Contains(outs[0], "(linked file not shown)") {
				t.Errorf("the preview shows the linked text or no placeholder:\n%s", outs[0])
			}
		})
	}
}

func buildSpecReplacedThroughALink(t *testing.T, root, outside string, build func(t *testing.T, root, outside string)) {
	t.Helper()
	writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\n")
	writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
	writeFile(t, filepath.Join(root, ".claude", "rules", "foo.md"), "Native rule foo.\n")
	build(t, root, outside)
}

var specReplacedThroughALink = []struct {
	name  string
	build func(t *testing.T, root, outside string)
}{
	{name: "spec linked to an ignored file", build: func(t *testing.T, root, _ string) {
		t.Helper()
		writeFile(t, filepath.Join(root, ".gitignore"), "ignored/\n")
		writeFile(t, filepath.Join(root, "ignored", "x.md"), linkedMarker+"\n")
		at := filepath.Join(root, ".agnostic-ai", "rules", "foo.md")
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		testutil.SymlinkOrSkip(t, relativeTo(t, at, filepath.Join(root, "ignored", "x.md")), at)
	}},
	{name: "spec folder linked out of the project", build: func(t *testing.T, root, outside string) {
		t.Helper()
		writeFile(t, filepath.Join(outside, "rules", "foo.md"), linkedMarker+"\n")
		writeFile(t, filepath.Join(root, config.LocalOverrideFileName), "sync:\n  allow-outside-folders: ["+filepath.ToSlash(outside)+"]\n")
		at := filepath.Join(root, ".agnostic-ai", "rules")
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		testutil.SymlinkOrSkip(t, relativeTo(t, at, filepath.Join(outside, "rules")), at)
	}},
	{name: "spec folder linked to an ignored folder", build: func(t *testing.T, root, _ string) {
		t.Helper()
		writeFile(t, filepath.Join(root, ".gitignore"), "ignored/\n")
		writeFile(t, filepath.Join(root, "ignored", "rules", "foo.md"), linkedMarker+"\n")
		at := filepath.Join(root, ".agnostic-ai", "rules")
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		testutil.SymlinkOrSkip(t, relativeTo(t, at, filepath.Join(root, "ignored", "rules")), at)
	}},
}

// A spec reached through a link that leads to a pipe stops the import on
// reading it; the preview stops there too, with the same message,
// instead of waiting on the pipe (#4670).
func TestImportPreview_EndsAsTheImportOnASpecLinkedToAPipe(t *testing.T) {
	mkfifo := func(t *testing.T, at string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(at, 0o644); err != nil {
			t.Skip(err)
		}
	}
	link := func(t *testing.T, at, to string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		testutil.SymlinkOrSkip(t, relativeTo(t, at, to), at)
	}
	cases := []struct {
		name  string
		build func(t *testing.T, root, outside string)
	}{
		{name: "spec linked to an ignored pipe", build: func(t *testing.T, root, _ string) {
			t.Helper()
			writeFile(t, filepath.Join(root, ".gitignore"), "ignored/\n")
			mkfifo(t, filepath.Join(root, "ignored", "f.md"))
			link(t, filepath.Join(root, ".agnostic-ai", "rules", "foo.md"), filepath.Join(root, "ignored", "f.md"))
		}},
		{name: "spec linked to an outside pipe", build: func(t *testing.T, root, outside string) {
			t.Helper()
			mkfifo(t, filepath.Join(outside, "p.md"))
			link(t, filepath.Join(root, ".agnostic-ai", "rules", "foo.md"), filepath.Join(outside, "p.md"))
		}},
		{name: "spec linked through an ignored folder to an outside pipe", build: func(t *testing.T, root, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(root, ".gitignore"), "ignored/\n")
			mkfifo(t, filepath.Join(outside, "p.md"))
			link(t, filepath.Join(root, "ignored", "f.md"), filepath.Join(outside, "p.md"))
			link(t, filepath.Join(root, ".agnostic-ai", "rules", "foo.md"), filepath.Join(root, "ignored", "f.md"))
		}},
		{name: "spec folder linked out holding a pipe", build: func(t *testing.T, root, outside string) {
			t.Helper()
			mkfifo(t, filepath.Join(outside, "rules", "foo.md"))
			writeFile(t, filepath.Join(root, config.LocalOverrideFileName), "sync:\n  allow-outside-folders: ["+filepath.ToSlash(outside)+"]\n")
			link(t, filepath.Join(root, ".agnostic-ai", "rules"), filepath.Join(outside, "rules"))
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := previewAndImport(t, func(t *testing.T, root, outside string) {
				t.Helper()
				buildSpecReplacedThroughALink(t, root, outside, tc.build)
			}, "claude")
			if err == nil || !strings.Contains(err.Error(), "pipe or a device") {
				t.Fatalf("the preview ends with %v, want the pipe refusal", err)
			}
		})
	}
}

// A personal spec linked to a file Git ignores is left out of the shared
// source by the import, with a note, and the preview ends the same way
// without printing the file (#4798).
func TestImportPreview_LeavesOutAPersonalSpecLinkedToAnIgnoredFile(t *testing.T) {
	printed, err := previewAndImport(t, func(t *testing.T, root, outside string) {
		t.Helper()
		buildSpecReplacedThroughALink(t, root, outside, func(t *testing.T, root, _ string) {
			t.Helper()
			writeFile(t, filepath.Join(root, ".gitignore"), "ignored/\n")
			writeFile(t, filepath.Join(root, "ignored", "x.md"), linkedMarker+"\n")
			at := filepath.Join(root, ".agnostic-ai", "local", "rules", "foo.md")
			if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
				t.Fatal(err)
			}
			testutil.SymlinkOrSkip(t, relativeTo(t, at, filepath.Join(root, "ignored", "x.md")), at)
		})
	}, "claude")
	if err != nil {
		t.Fatalf("the preview stops: %v\n%s", err, printed)
	}
	if !strings.Contains(printed, "left 1 local spec out of the shared source") {
		t.Errorf("the preview lacks the import's note:\n%s", printed)
	}
	if strings.Contains(printed, linkedMarker) {
		t.Errorf("the preview prints the ignored file:\n%s", printed)
	}
}

// A spec folder linked to a folder of the project that Git keeps shows
// its specs in the diff as any spec (#4670).
func TestImportPreview_ShowsASpecThroughALinkToAKeptFolder(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	gitInit(t, root)
	buildSpecReplacedThroughALink(t, root, t.TempDir(), func(t *testing.T, root, _ string) {
		t.Helper()
		writeFile(t, filepath.Join(root, "shared", "rules", "foo.md"), "Shared rule foo.\n")
		at := filepath.Join(root, ".agnostic-ai", "rules")
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		testutil.SymlinkOrSkip(t, relativeTo(t, at, filepath.Join(root, "shared", "rules")), at)
	})
	testutil.Chdir(t, root)
	var out string
	var err error
	printed := captureStdout(t, func() {
		out, err = runCLI(t, "import", "claude", "--dry-run", "--diff")
	})
	text := printed + out
	if !strings.Contains(text, "-Shared rule foo.") || strings.Contains(text, "(linked file not shown)") {
		t.Errorf("the diff hides a spec Git keeps (err %v):\n%s", err, text)
	}
}
