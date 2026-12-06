package cli

import (
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A relative source folder outside the project, such as ../shared/rules,
// is where the import writes its specs; the preview plans the same,
// stops where the import stops, and leaves that folder unchanged (#4667).
func TestImportPreview_EndsAsTheImportOnARelativeSourceOutsideTheProject(t *testing.T) {
	const ruleSource = "  rules: ../outside/rules\n"
	for _, tc := range []struct {
		name string
		// sources are the config's source lines.
		sources string
		// build lays out the outside folder.
		build func(t *testing.T, outside string)
	}{
		{name: "empty source folder", sources: ruleSource, build: func(t *testing.T, outside string) {
			t.Helper()
			mkdirAll(t, filepath.Join(outside, "rules"))
		}},
		{name: "missing source folder", sources: ruleSource, build: func(t *testing.T, _ string) { t.Helper() }},
		{name: "spec the import keeps", sources: ruleSource, build: func(t *testing.T, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(outside, "rules", "keep.md"), "Keep.\n")
		}},
		{name: "spec the import would replace", sources: ruleSource, build: func(t *testing.T, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(outside, "rules", "foo.md"), "Old.\n")
		}},
		{name: "source folder a link to nothing", sources: ruleSource, build: func(t *testing.T, outside string) {
			t.Helper()
			mkdirAll(t, outside)
			testutil.SymlinkOrSkip(t, "gone", filepath.Join(outside, "rules"))
		}},
		{name: "source folder a file", sources: ruleSource, build: func(t *testing.T, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(outside, "rules"), "Not a folder.\n")
		}},
		{name: "source folder below a file", sources: ruleSource, build: func(t *testing.T, outside string) {
			t.Helper()
			writeFile(t, outside, "Not a folder.\n")
		}},
		{name: "missing source folder below a read-only folder", sources: ruleSource, build: func(t *testing.T, outside string) {
			t.Helper()
			if os.Geteuid() == 0 {
				t.Skip("root writes into a read-only folder")
			}
			mkdirAll(t, outside)
			if err := os.Chmod(outside, 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(outside, 0o755) })
		}},
		{name: "missing source folder beside the project in a read-only folder", sources: ruleSource, build: func(t *testing.T, outside string) {
			t.Helper()
			if os.Geteuid() == 0 {
				t.Skip("root writes into a read-only folder")
			}
			base := filepath.Dir(outside)
			if err := os.Chmod(base, 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(base, 0o755) })
		}},
		{name: "source folder holding the project", sources: "  rules: ..\n", build: func(t *testing.T, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(filepath.Dir(outside), "keep.md"), "Keep.\n")
		}},
		{name: "source folder holding the project and a spec the import would replace", sources: "  rules: ..\n", build: func(t *testing.T, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(filepath.Dir(outside), "foo.md"), "Parent.\n")
		}},
		{name: "relative and absolute source on one folder", sources: ruleSource + "  agents: <outside>/rules\n", build: func(t *testing.T, outside string) {
			t.Helper()
			writeFile(t, filepath.Join(outside, "rules", "bar.md"), "Old.\n")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var previewOutside string
			var before map[string]string
			_, _ = previewAndImport(t, func(t *testing.T, root, outside string) {
				t.Helper()
				sources := strings.ReplaceAll(tc.sources, "<outside>", filepath.ToSlash(outside))
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [gemini]\nsources:\n"+sources)
				writeFile(t, filepath.Join(root, config.LocalOverrideFileName), "sync:\n  allow-outside-folders: [.., "+filepath.ToSlash(outside)+"]\n")
				writeFile(t, filepath.Join(root, "AGENTS.md"), "# Notes\n")
				writeFile(t, filepath.Join(root, ".claude/rules/foo.md"), "Rule foo\n")
				writeFile(t, filepath.Join(root, ".claude/agents/bar.md"), "---\nname: bar\ndescription: d\n---\nBar.\n")
				tc.build(t, outside)
				if previewOutside == "" {
					previewOutside, before = outside, outsideFiles(t, outside)
				}
			}, "claude")
			if after := outsideFiles(t, previewOutside); !sameFiles(before, after) {
				t.Fatalf("the preview changed the source folder outside:\n%v\n%v", before, after)
			}
		})
	}
}

// Two source folders that hold the project, one inside the other, are
// copied once each, keeping what the other already copied.
func TestUseDryRun_EndsAsTheRealRunOnNestedSourcesHoldingTheProject(t *testing.T) {
	for _, tc := range []struct{ name, skills string }{
		{name: "both relative", skills: "../.."},
		{name: "relative and absolute", skills: "<a>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var errs [2]error
			var outs [2]string
			for i, args := range [][]string{{"use", "claude", "--dry-run"}, {"use", "claude"}} {
				useDryRunProject(t)
				silence(t)
				isolateGit(t)
				a := filepath.Join(t.TempDir(), "a")
				root := filepath.Join(a, "hold", "project")
				gitInit(t, root)
				testutil.Chdir(t, root)
				skills := strings.ReplaceAll(tc.skills, "<a>", filepath.ToSlash(a))
				writeFile(t, config.ConfigFileName, "version: 1\ntargets: [gemini]\nsources:\n  rules: ..\n  skills: "+skills+"\n")
				writeFile(t, config.LocalOverrideFileName, "sync:\n  allow-outside-folders: ["+filepath.ToSlash(a)+"]\n")
				writeFile(t, "AGENTS.md", "# Notes\n")
				writeFile(t, ".claude/rules/foo.md", "Rule foo\n")
				writeFile(t, filepath.Join(a, "hold", "keep.md"), "Keep.\n")
				outs[i], errs[i] = useOutput(t, args...)
			}
			if errs[0] != nil || errs[1] != nil {
				t.Fatalf("the dry run ends with %v, the real run with %v\n%s", errs[0], errs[1], outs[0])
			}
			if !strings.Contains(outs[0], "would create "+filepath.FromSlash(".claude/rules/keep.md")) {
				t.Errorf("the dry run misses the rule the real run writes:\n%s", outs[0])
			}
		})
	}
}

// The preview folder can sit inside a source folder, when TMPDIR does;
// the preview still reads its own copy of the project.
func TestImportPreview_RunsWithItsTempFolderInsideARelativeSource(t *testing.T) {
	var errs [2]error
	var outs [2]string
	for i, args := range [][]string{{"import", "codex", "--dry-run"}, {"import", "codex"}} {
		silence(t)
		isolateGit(t)
		base := t.TempDir()
		root := filepath.Join(base, "project")
		gitInit(t, root)
		mkdirAll(t, filepath.Join(base, "shared", "tmp"))
		t.Setenv("TMPDIR", filepath.Join(base, "shared", "tmp"))
		testutil.Chdir(t, root)
		writeFile(t, config.ConfigFileName, "version: 1\ntargets: [gemini]\nsources:\n  rules: ../shared\n")
		writeFile(t, config.LocalOverrideFileName, "sync:\n  allow-outside-folders: [../shared]\n")
		writeFile(t, "AGENTS.md", "# Notes\n")
		mkdirAll(t, ".codex")
		outs[i], errs[i] = runCLI(t, args...)
	}
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("the preview ends with %v, the import with %v\n%s", errs[0], errs[1], outs[0])
	}
}

// A spec the import wrote earlier is not replaced again when the
// project is reached by a path with a link in it, such as macOS's /var.
func TestImportPreview_KeepsAnImportedSpecInARelativeSourceOutsideTheProject(t *testing.T) {
	var errs [2]error
	for i, args := range [][]string{{"import", "claude", "--dry-run"}, {"import", "claude"}} {
		silence(t)
		isolateGit(t)
		root := filepath.Join(t.TempDir(), "project")
		gitInit(t, root)
		testutil.Chdir(t, root)
		writeFile(t, config.ConfigFileName, "version: 1\ntargets: [gemini]\nsources:\n  rules: ../shared/rules\n")
		writeFile(t, config.LocalOverrideFileName, "sync:\n  allow-outside-folders: [../shared]\n")
		writeFile(t, "AGENTS.md", "# Notes\n")
		writeFile(t, ".claude/rules/foo.md", "Rule foo\n")
		if out, err := runCLI(t, "import", "claude"); err != nil {
			t.Fatalf("first import: %v\n%s", err, out)
		}
		writeFile(t, ".claude/rules/foo.md", "Rule foo, edited\n")
		_, errs[i] = runCLI(t, args...)
	}
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("the preview ends with %v, the import with %v", errs[0], errs[1])
	}
}

func TestUseDryRun_EndsAsTheRealRunOnARelativeSourceOutsideTheProject(t *testing.T) {
	for _, allowed := range []bool{true, false} {
		var errs [2]error
		var outs [2]string
		for i, args := range [][]string{{"use", "claude", "--dry-run"}, {"use", "claude"}} {
			useDryRunProject(t)
			silence(t)
			isolateGit(t)
			root := filepath.Join(t.TempDir(), "project")
			gitInit(t, root)
			testutil.Chdir(t, root)
			writeFile(t, config.ConfigFileName, "version: 1\ntargets: [gemini]\nsources:\n  rules: ../shared/rules\n")
			if allowed {
				writeFile(t, config.LocalOverrideFileName, "sync:\n  allow-outside-folders: [../shared]\n")
			}
			writeFile(t, "AGENTS.md", "# Notes\n")
			writeFile(t, ".claude/rules/foo.md", "Rule foo\n")
			outs[i], errs[i] = useOutput(t, args...)
		}
		if allowed && (errs[0] != nil || errs[1] != nil) {
			t.Fatalf("the dry run ends with %v, the real run with %v\n%s", errs[0], errs[1], outs[0])
		}
		// Outside the repository and not allowed, both stop on the folder.
		for i, err := range errs {
			if !allowed && (err == nil || !strings.Contains(err.Error(), config.OutsideFoldersKey)) {
				t.Fatalf("run %d without the folder allowed: %v\n%s", i, err, outs[i])
			}
		}
	}
}

// The use preview names a spec it would replace in a source folder by
// its own path, not by the copy it runs in.
func TestUseDryRun_NamesASpecItWouldReplaceByItsPath(t *testing.T) {
	useDryRunProject(t)
	silence(t)
	isolateGit(t)
	base := t.TempDir()
	root := filepath.Join(base, "project")
	gitInit(t, root)
	testutil.Chdir(t, root)
	writeFile(t, filepath.Join(base, "shared", "rules", "bar.md"), "Old.\n")
	writeFile(t, config.ConfigFileName, "version: 1\ntargets: [gemini]\nsources:\n  rules: ../shared/rules\n  agents: "+filepath.ToSlash(filepath.Join(base, "shared", "rules"))+"\n")
	writeFile(t, "AGENTS.md", "# Notes\n")
	writeFile(t, ".claude/agents/bar.md", "---\nname: bar\ndescription: d\n---\nBar.\n")
	out, err := useOutput(t, "use", "claude", "--dry-run")
	if err == nil {
		t.Fatalf("the dry run passes a spec the real run would stop on:\n%s", out)
	}
	if strings.Contains(err.Error(), "agnostic-ai-import-preview") {
		t.Errorf("the dry run names its copy: %v", err)
	}
}

// outsideFiles reads the files below dir, or nothing when it is missing.
// linkedProject lays out base/real/proj, reached as base/link, with a
// rule source at ../shared/rules: base/real/shared/rules is where the
// system resolves it, base/shared/rules a decoy beside the link. It
// enters the project through the link and returns base.
func linkedProject(t *testing.T, spec string) string {
	t.Helper()
	silence(t)
	isolateGit(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(base, "real", "proj")
	gitInit(t, proj)
	writeFile(t, filepath.Join(proj, config.ConfigFileName), "version: 1\ntargets: [gemini]\nsources:\n  rules: ../shared/rules\n")
	// Entered through the link, ../shared is the folder beside it.
	writeFile(t, filepath.Join(proj, config.LocalOverrideFileName), "sync:\n  allow-outside-folders: ["+filepath.ToSlash(filepath.Join(base, "real", "shared"))+", "+filepath.ToSlash(filepath.Join(base, "shared"))+"]\n")
	writeFile(t, filepath.Join(proj, "AGENTS.md"), "# Notes\n")
	writeFile(t, filepath.Join(proj, ".claude", "rules", "foo.md"), "Rule foo\n")
	if spec != "" {
		writeFile(t, filepath.Join(base, "real", "shared", "rules", "foo.md"), spec)
	}
	writeFile(t, filepath.Join(base, "shared", "rules", "foo.md"), "Decoy\n")
	link := filepath.Join(base, "link")
	testutil.SymlinkOrSkip(t, filepath.Join("real", "proj"), link)
	enterAs(t, link)
	return base
}

// enterAs makes dir the working directory, spelled as given.
func enterAs(t *testing.T, dir string) {
	t.Helper()
	testutil.Chdir(t, dir)
	t.Setenv("PWD", dir)
	if wd, err := os.Getwd(); err != nil || wd != dir {
		t.Skipf("the working directory reads as %q, %v; want %q", wd, err, dir)
	}
}

// Through a link to the project, ../shared/rules is the folder beside
// the real project, as the system resolves it, so the import stops on
// the spec there as it does from the real path (#4743). Windows takes
// ".." from the link's spelling, so there it is the decoy beside the
// link, and the import stops on that one. Neither file changes.
func TestImport_StopsOnARelativeSourceSpecWhenEnteredThroughALink(t *testing.T) {
	base := linkedProject(t, "Old\n")

	_, linkErr := runCLI(t, "import", "claude")

	if got := readFile(t, filepath.Join(base, "real", "shared", "rules", "foo.md")); got != "Old\n" {
		t.Errorf("the import replaced the spec without --overwrite: %q", got)
	}
	if got := readFile(t, filepath.Join(base, "shared", "rules", "foo.md")); got != "Decoy\n" {
		t.Errorf("the import replaced the file beside the link without --overwrite: %q", got)
	}
	enterAs(t, filepath.Join(base, "real", "proj"))
	_, realErr := runCLI(t, "import", "claude")
	if linkErr == nil || realErr == nil || linkErr.Error() != realErr.Error() {
		t.Errorf("through the link: %v\nfrom the real path: %v", linkErr, realErr)
	}
}

// With no spec at ../shared/rules beside the real project, the import
// through a link writes it there on Unix. Windows takes ".." from the
// link's spelling, so it reaches the decoy beside the link and stops on
// it without --overwrite.
func TestImport_WritesTheRelativeSourceTheSystemResolvesThroughALink(t *testing.T) {
	base := linkedProject(t, "")

	out, err := runCLI(t, "import", "claude")

	if got := readFile(t, filepath.Join(base, "shared", "rules", "foo.md")); got != "Decoy\n" {
		t.Errorf("the import replaced the file beside the link without --overwrite: %q", got)
	}
	if runtime.GOOS == "windows" {
		if err == nil || !strings.Contains(err.Error(), "AAI-203") {
			t.Errorf("want a stop on the spec beside the link, got %v\n%s", err, out)
		}
		return
	}
	if err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	if got := readFile(t, filepath.Join(base, "real", "shared", "rules", "foo.md")); !strings.Contains(got, "Rule foo") {
		t.Errorf("the import left %q beside the real project", got)
	}
}

// Through a link to the project, the preview takes ".." in a relative
// source from where the import takes it: the folder the link leads to on
// Unix, the link's spelling on Windows (#4805). So it copies and compares
// the folder the import writes, and ends as the import does, whichever of
// the two folders holds the spec.
func TestImportPreview_EndsAsTheImportOnARelativeSourceThroughALink(t *testing.T) {
	for _, tc := range []struct {
		name string
		// spec is what base/real/shared/rules/foo.md holds, "" for none.
		spec string
		// decoy keeps base/shared/rules/foo.md beside the link.
		decoy bool
	}{
		{name: "spec beside the link", decoy: true},
		{name: "spec beside the real project", spec: "Old\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := linkedProject(t, tc.spec)
			if !tc.decoy {
				if err := os.Remove(filepath.Join(base, "shared", "rules", "foo.md")); err != nil {
					t.Fatal(err)
				}
			}
			files := []string{
				filepath.Join(base, "shared", "rules", "foo.md"),
				filepath.Join(base, "real", "shared", "rules", "foo.md"),
			}
			snapshot := func() map[string]string {
				held := map[string]string{}
				for _, f := range files {
					if data, err := os.ReadFile(f); err == nil {
						held[f] = string(data)
					}
				}
				return held
			}
			before := snapshot()
			unchanged := func(run string) {
				t.Helper()
				if after := snapshot(); !maps.Equal(before, after) {
					t.Errorf("the %s changed the source folders:\n%v\n%v", run, before, after)
				}
			}

			var previewOut string
			var previewErr error
			printed := captureStdout(t, func() {
				previewOut, previewErr = runCLI(t, "import", "claude", "--dry-run")
			})
			previewOut = printed + previewOut
			unchanged("preview")
			realOut, realErr := runCLI(t, "import", "claude")

			if (previewErr == nil) != (realErr == nil) {
				t.Fatalf("the preview ends with %v, the import with %v\n%s\n%s", previewErr, realErr, previewOut, realOut)
			}
			if previewErr != nil {
				unchanged("import")
				got := strings.Replace(previewErr.Error(), "so the import would stop before it writes any spec", "so no spec was written", 1)
				if !strings.Contains(realErr.Error(), "AAI-203") || got != realErr.Error() {
					t.Fatalf("the preview ends with\n  %s\nthe import with\n  %s", got, realErr)
				}
				return
			}
			if want := "would write " + filepath.FromSlash("../shared/rules/foo.md"); !strings.Contains(previewOut, want) {
				t.Errorf("the preview does not say %q:\n%s", want, previewOut)
			}
			if got := readFile(t, filepath.Join("..", "shared", "rules", "foo.md")); !strings.Contains(got, "Rule foo") {
				t.Errorf("the import left %q at ../shared/rules/foo.md", got)
			}
		})
	}
}

// A relative source can leave the project as spelled and come back into
// it, such as ../proj/rules for a project in a folder named proj. The
// preview ends as the import does, from a link to the project or from
// its real path (#4850), and after imports from either path recorded the
// spec under a relative or an absolute key (#4852).
func TestImportPreview_EndsAsTheImportOnARelativeSourceBackIntoTheProject(t *testing.T) {
	const link, real = "link", "real"
	for _, tc := range []struct {
		name string
		// from is where both runs start: link or real.
		from string
		// spec is what ../proj/rules/foo.md holds from there, "" for none.
		spec string
		// history runs first, in order: an import from link or real, or
		// "edit" to change the rule the import reads.
		history []string
	}{
		{name: "from the link", from: link},
		{name: "from the real path", from: real},
		{name: "spec the import would replace, from the link", from: link, spec: "Old\n"},
		{name: "spec the import would replace, from the real path", from: real, spec: "Old\n"},
		{name: "from the link after an import through it", from: link, history: []string{link, "edit"}},
		{name: "from the real path after an import through the link", from: real, history: []string{link, "edit"}},
		{name: "from the link after the last import through it", from: link, history: []string{real, link, "edit", link, "edit"}},
		{name: "from the link after the last import from the real path", from: link, history: []string{real, link, "edit", real, "edit"}},
		{name: "from the real path after the last import through the link", from: real, history: []string{real, link, "edit", link, "edit"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := linkedProject(t, "")
			writeFile(t, config.ConfigFileName, "version: 1\ntargets: [gemini]\nsources:\n  rules: ../proj/rules\n")
			mkdirAll(t, filepath.Join(base, "proj"))
			writeFile(t, config.LocalOverrideFileName, "sync:\n  allow-outside-folders: ["+filepath.ToSlash(filepath.Join(base, "proj"))+"]\n")
			dirs := map[string]string{link: filepath.Join(base, "link"), real: filepath.Join(base, "real", "proj")}
			edits := 0
			for _, step := range tc.history {
				if step == "edit" {
					edits++
					writeFile(t, filepath.Join(base, "real", "proj", ".claude", "rules", "foo.md"), "Rule foo, edit "+strconv.Itoa(edits)+"\n")
					continue
				}
				enterAs(t, dirs[step])
				if out, err := runCLI(t, "import", "claude"); err != nil {
					t.Fatalf("import from %s: %v\n%s", step, err, out)
				}
			}
			enterAs(t, dirs[tc.from])
			written := filepath.Join("..", "proj", "rules", "foo.md")
			if tc.spec != "" {
				writeFile(t, written, tc.spec)
			}
			before, beforeErr := os.ReadFile(written)
			// Windows takes ".." from the link's spelling, so there an import
			// through the link writes beside it, not into the project.
			if len(tc.history) > 0 && runtime.GOOS != "windows" && beforeErr != nil {
				t.Fatalf("the imports left no spec at %s: %v", written, beforeErr)
			}

			var previewOut string
			var previewErr error
			printed := captureStdout(t, func() {
				previewOut, previewErr = runCLI(t, "import", "claude", "--dry-run")
			})
			previewOut = printed + previewOut
			if data, err := os.ReadFile(written); string(data) != string(before) || (err == nil) != (beforeErr == nil) {
				t.Fatalf("the preview changed %s: %q, %v", written, data, err)
			}
			realOut, realErr := runCLI(t, "import", "claude")

			if (previewErr == nil) != (realErr == nil) || (tc.spec != "" && realErr == nil) || (tc.spec == "" && len(tc.history) == 0 && realErr != nil) {
				t.Fatalf("the preview ends with %v, the import with %v\n%s\n%s", previewErr, realErr, previewOut, realOut)
			}
			if realErr != nil {
				if !strings.Contains(realErr.Error(), "AAI-203") {
					t.Fatalf("the import stops on something else than the spec: %v", realErr)
				}
				if got := strings.Replace(previewErr.Error(), "so the import would stop before it writes any spec", "so no spec was written", 1); got != realErr.Error() {
					t.Fatalf("the preview ends with\n  %s\nthe import with\n  %s", got, realErr)
				}
				if got, _ := os.ReadFile(written); string(got) != string(before) {
					t.Errorf("the import replaced the spec without --overwrite: %q", got)
				}
				return
			}
			if want := "would write " + written; !strings.Contains(previewOut, want) {
				t.Errorf("the preview does not say %q:\n%s", want, previewOut)
			}
			if got, want := readFile(t, written), readFile(t, filepath.Join(".claude", "rules", "foo.md")); !strings.Contains(got, strings.TrimSpace(want)) {
				t.Errorf("the import left %q at %s, want %q", got, written, want)
			}
		})
	}
}

func outsideFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	if _, err := os.Lstat(dir); os.IsNotExist(err) {
		return map[string]string{}
	}
	return projectFiles(t, dir)
}

// An older version entered through a link to the project's parent keyed
// the sum under that link's spelling, which neither spelling from the
// real path rebuilds, so it is found by the folder it resolves to (#4743).
func TestSpecSumOf_FindsASumKeyedThroughALinkToTheParent(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(base, "real", "shared", "rules", "foo.md"), "Old\n")
	if err := os.MkdirAll(filepath.Join(base, "real", "proj"), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, "real", filepath.Join(base, "plink"))
	legacy := filepath.ToSlash(filepath.Join(base, "plink", "shared", "rules", "foo.md"))
	decoy := filepath.ToSlash(filepath.Join(base, "plink", "shared", "rules", "bar.md"))
	sums := map[string]specFileSum{legacy: {Sum: "s"}, decoy: {Sum: "d"}}
	enterAs(t, filepath.Join(base, "real", "proj"))

	rec, old, ok := specSumOf(sums, "../shared/rules/foo.md")

	if !ok || old != legacy || rec.Sum != "s" {
		t.Errorf("specSumOf = %+v, %q, %v; want the sum under %q", rec, old, ok, legacy)
	}
}
