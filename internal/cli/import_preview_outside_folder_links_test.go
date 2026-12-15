package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/importer"
	"github.com/chemaclass/agnostic-ai/internal/projectfs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// previewAndImport builds the same Git project twice with build, each
// beside its own outside folder, previews the import of args in one and
// runs it in the other. It fails when the two disagree: on whether the
// import stops, on a file the plan names, or on the bytes of one. It
// returns what the preview printed and the error it ended with.
func previewAndImport(t *testing.T, build func(t *testing.T, root, outside string), args ...string) (string, error) {
	t.Helper()
	return comparePreviewAndImport(t, build, comparePlannedImportBytes, args...)
}

// previewAndFailedImport keeps the error and path comparisons for cases
// that require both runs to fail. The caller checks the expected error.
func previewAndFailedImport(t *testing.T, build func(t *testing.T, root, outside string), args ...string) (string, error) {
	t.Helper()
	return comparePreviewAndImport(t, build, nil, args...)
}

func comparePreviewAndImport(t *testing.T, build func(t *testing.T, root, outside string), compareBytes func(*testing.T, importer.ImportPreview, string, map[string]string, string), args ...string) (printed string, previewErr error) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("folder links need privileges on Windows")
	}
	silence(t)
	isolateGit(t)
	var roots [2]string
	for i := range roots {
		// Same base name: codex names a shredded rule after the folder.
		base := t.TempDir()
		roots[i] = filepath.Join(base, "project")
		gitInit(t, roots[i])
		build(t, roots[i], filepath.Join(base, "outside"))
	}

	testutil.Chdir(t, roots[0])
	before := projectFiles(t, roots[0])
	var out string
	printed = captureStdout(t, func() {
		out, previewErr = runCLI(t, append([]string{"import", "--dry-run", "--diff"}, args...)...)
	})
	printed += out
	// The plan itself does not fail on a spec the import would replace.
	preview, planErr := planImportPreview(args)
	if planErr != nil && previewErr == nil {
		t.Fatalf("the plan fails where the printed preview does not: %v", planErr)
	}
	if after := projectFiles(t, roots[0]); !sameFiles(before, after) {
		t.Fatalf("the preview changed the project:\n%v\n%v", before, after)
	}

	testutil.Chdir(t, roots[1])
	before = projectFiles(t, roots[1])
	outside := filepath.Join(filepath.Dir(roots[1]), "outside")
	outsideBefore := outsideFiles(t, outside)
	realOut, realErr := runCLI(t, append([]string{"import"}, args...)...)
	after := projectFiles(t, roots[1])
	outsideAfter := outsideFiles(t, outside)
	if (previewErr == nil) != (realErr == nil) {
		t.Fatalf("the preview ends with %v, the import with %v\n%s\n%s", previewErr, realErr, printed, realOut)
	}
	if previewErr != nil {
		// A preview that would stop on a spec says so in its own words.
		got := strings.Replace(previewErr.Error(), "so the import would stop before it writes any spec", "so no spec was written", 1)
		got = rootless(got, roots[0], filepath.Join(filepath.Dir(roots[0]), "outside"))
		want := rootless(realErr.Error(), roots[1], filepath.Join(filepath.Dir(roots[1]), "outside"))
		if got != want {
			t.Fatalf("the preview ends with\n  %s\nthe import with\n  %s", got, want)
		}
	}
	_, previewRefused := errors.AsType[*projectfs.LinkRefusal](previewErr)
	_, realRefused := errors.AsType[*projectfs.LinkRefusal](realErr)
	if previewRefused != realRefused {
		t.Fatalf("the preview ends with %v, the import with %v", previewErr, realErr)
	}

	planned := map[string]bool{}
	for _, e := range preview.Entries {
		planned[e.Path] = true
	}
	if realErr == nil && compareBytes != nil {
		compareBytes(t, preview, roots[1], after, printed)
	}
	for p, v := range after {
		// Runtime state is not import output the preview plans.
		if before[p] == v || p == ".agnostic-ai/.sync-state" || p == ".agnostic-ai/"+projectLockName || p == ".gitignore" {
			continue
		}
		if !planned[p] {
			t.Errorf("the import changed %s, which the preview does not plan\n%s", p, printed)
		}
	}
	if realErr == nil {
		previewOutside := filepath.Join(filepath.Dir(roots[0]), "outside")
		for p, v := range outsideAfter {
			if outsideBefore[p] == v {
				continue
			}
			forms := []string{"../outside/" + p, filepath.ToSlash(filepath.Join(previewOutside, p))}
			if real, err := filepath.EvalSymlinks(previewOutside); err == nil {
				forms = append(forms, filepath.ToSlash(filepath.Join(real, p)))
			}
			if !slices.ContainsFunc(forms, func(f string) bool { return planned[f] }) {
				t.Errorf("the import changed %s outside the project, which the preview does not plan\n%s", p, printed)
			}
		}
	}
	return printed, previewErr
}

func comparePlannedImportBytes(t *testing.T, preview importer.ImportPreview, realRoot string, after map[string]string, printed string) {
	t.Helper()
	for _, e := range preview.Entries {
		got, ok := after[e.Path]
		if !ok && !filepath.IsLocal(filepath.FromSlash(e.Path)) && !filepath.IsAbs(filepath.FromSlash(e.Path)) {
			// A relative source outside the project: read where the
			// import wrote it.
			if data, err := os.ReadFile(filepath.Join(realRoot, filepath.FromSlash(e.Path))); err == nil {
				got, ok = string(data), true
			}
		}
		if !ok {
			t.Errorf("the preview plans %s, which the import does not write\n%s", e.Path, printed)
			continue
		}
		if got != string(e.After) {
			t.Errorf("%s: the preview plans\n%q\nthe import wrote\n%q", e.Path, e.After, got)
		}
	}
}

// rootless replaces the project and outside folders in msg.
func rootless(msg, root, outside string) string {
	for p, token := range map[string]string{root: "<project>", outside: "<outside>"} {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			msg = strings.ReplaceAll(msg, real, token)
		}
		msg = strings.ReplaceAll(msg, p, token)
	}
	return msg
}

// projectFiles reads the files below root by slash path, leaving out
// .git. A link reads as where it points, not as what it leads to, and
// a pipe, socket or device as its kind, and a file or folder the user
// cannot read as unreadable.
func projectFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			// A folder the user cannot read counts by its name alone.
			if rel, relErr := filepath.Rel(root, p); relErr == nil && errors.Is(err, fs.ErrPermission) && d != nil && d.IsDir() {
				files[filepath.ToSlash(rel)+"/"] = "unreadable folder"
				return fs.SkipDir
			}
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(p)
			files[filepath.ToSlash(rel)] = "link to " + target
			return err
		}
		// A pipe would block the read, and has no bytes anyway.
		if !d.Type().IsRegular() {
			files[filepath.ToSlash(rel)] = "special " + d.Type().String()
			return nil
		}
		data, err := os.ReadFile(p)
		files[filepath.ToSlash(rel)] = string(data)
		if errors.Is(err, fs.ErrPermission) {
			files[filepath.ToSlash(rel)] = "unreadable"
			return nil
		}
		return err
	})
	if err != nil {
		t.Fatalf("read %s: %v", root, err)
	}
	return files
}

func sameFiles(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for p, v := range a {
		if got, ok := b[p]; !ok || got != v {
			return false
		}
	}
	return true
}

// outsideEntryFiles writes, below dir, every nested file a search for
// nested config would pick up, each holding the linked text.
func outsideEntryFiles(t *testing.T, dir string) {
	t.Helper()
	for _, rel := range []string{
		"AGENTS.md", "CLAUDE.md", "GEMINI.md", "deep/AGENTS.md",
		".claude/rules/r.md", ".cursor/rules/r.mdc", ".windsurf/rules/r.md",
	} {
		writeFile(t, filepath.Join(dir, filepath.FromSlash(rel)), "Outside notes. "+linkedMarker+"\n")
	}
	for _, rel := range []string{".agents/skills/s/SKILL.md", ".cursor/skills/s/SKILL.md", ".claude/skills/s/SKILL.md"} {
		writeFile(t, filepath.Join(dir, filepath.FromSlash(rel)), "---\nname: s\ndescription: d\n---\nOutside skill. "+linkedMarker+"\n")
	}
}

// A real import reads no file through a folder link that leads outside
// the project at a place no importer opens by name: the search for
// nested config does not follow it. The preview copy holds the folder as
// a plain one, so the search of the copy must stay out of it, where the
// plan once showed a rule made of an outside AGENTS.md (#4586).
func TestImportPreview_PrintsNothingFromAFolderLinkedOutOfTheProject(t *testing.T) {
	for _, source := range []string{"codex", "claude", "gemini", "kimi", "windsurf", "cursor", "all"} {
		for _, link := range []string{"sub", "pkg/deep/sub"} {
			for _, absolute := range []bool{false, true} {
				name := source + " " + link
				if absolute {
					name += " absolute"
				}
				t.Run(name, func(t *testing.T) {
					printed, err := previewAndImport(t, func(t *testing.T, root, outside string) {
						t.Helper()
						writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex, gemini, kimi, windsurf, cursor]\n")
						writeFile(t, filepath.Join(root, "AGENTS.md"), "# Root notes\n")
						writeFile(t, filepath.Join(root, "pkg", "main.go"), "package pkg\n")
						outsideEntryFiles(t, outside)
						at := filepath.Join(root, filepath.FromSlash(link))
						target := outside
						if !absolute {
							target = relativeTo(t, at, outside)
						}
						testutil.SymlinkOrSkip(t, target, at)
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
	}
}

// An importer opens some paths by name through a folder link, and the
// plan must still hold what a real import reads that way. The search
// for nested config follows no folder link, though, so the preview must
// not print a nested file it would find only by walking into the copy
// of the linked folder.
func TestImportPreview_MatchesTheImportThroughAFolderLinkOpenedByName(t *testing.T) {
	const rulesDir = "outputs:\n  windsurf:\n    rules-dir: docs/rules\n"
	cases := []struct {
		name, source, config string
		// links maps a link, project-relative, to its target, and files
		// a path to its text. Both name a path below the outside folder,
		// or below the project when it starts with "ignored/" or a dot.
		links map[string]string
		files map[string]string
		// want is a path the plan must name, absent one it must not.
		want, absent string
		// stops is set when the import and the preview both stop.
		stops bool
	}{
		{
			name: "tool folder", source: "claude",
			links: map[string]string{".claude": "claude"},
			files: map[string]string{"claude/rules/x.md": "Outside rule.\n", "claude/skills/s/SKILL.md": "---\nname: s\ndescription: d\n---\nOutside skill.\n"},
			want:  ".agnostic-ai/rules/x.md",
		},
		{
			name: "tool folder spelled in another letter case", source: "claude",
			links: map[string]string{".Claude": "claude"},
			files: map[string]string{"claude/rules/x.md": "Outside rule.\n", "claude/AGENTS.md": "Outside notes.\n"},
		},
		{
			name: "configured rules folder", source: "windsurf", config: rulesDir,
			links: map[string]string{"docs": "docs", "pkg/docs": "docs"},
			files: map[string]string{"docs/rules/w.md": "Outside rule.\n", "docs/AGENTS.md": "Outside notes.\n"},
			want:  ".agnostic-ai/rules/pkg/w.md",
		},
		{
			name: "nested file behind a configured rules folder", source: "codex", config: rulesDir,
			links:  map[string]string{"docs": "docs", "pkg/docs": "docs"},
			files:  map[string]string{"docs/rules/w.md": "Outside rule.\n", "docs/AGENTS.md": "Outside notes.\n"},
			absent: ".agnostic-ai/rules/docs.md",
		},
		{
			name: "nested file behind a configured rules folder Git ignores", source: "codex", config: rulesDir,
			links:  map[string]string{"docs": "ignored/d"},
			files:  map[string]string{"ignored/d/rules/w.md": "Ignored rule.\n", "ignored/d/AGENTS.md": "Ignored notes.\n"},
			absent: ".agnostic-ai/rules/docs.md",
		},
		{
			name: "nested instructions behind a configured rules folder", source: "claude", config: rulesDir,
			links:  map[string]string{"docs": "docs"},
			files:  map[string]string{"docs/rules/w.md": "Outside rule.\n", "docs/CLAUDE.md": "Outside notes.\n"},
			absent: ".agnostic-ai/rules/docs.md",
		},
		{
			name: "scoped rules folder behind a configured rules folder", source: "windsurf", config: rulesDir,
			links:  map[string]string{"docs": "docs"},
			files:  map[string]string{"docs/rules/w.md": "Outside rule.\n", "docs/sub/docs/rules/n.md": "Outside nested rule.\n"},
			want:   ".agnostic-ai/rules/w.md",
			absent: ".agnostic-ai/rules/docs/sub/n.md",
		},
		{
			name: "scoped skills behind a linked tool folder", source: "cursor",
			links:  map[string]string{"pkg/.cursor": "cursor"},
			files:  map[string]string{"cursor/skills/csk/SKILL.md": "---\nname: csk\ndescription: d\n---\nOutside skill.\n"},
			absent: ".agnostic-ai/skills/pkg/csk/SKILL.md",
		},
		{
			// Goose opens this settings file by name, through a folder
			// that is no tool folder and no configured path.
			name: "settings file behind a folder no config names", source: "goose",
			links:  map[string]string{".config": "config"},
			files:  map[string]string{"config/goose/settings.json": "{\"disabledPlugins\":[\"p1\"]}\n", ".agents/plugins/p1/skills/ps/SKILL.md": "---\nname: ps\ndescription: d\n---\nPlugin skill.\n"},
			absent: ".agnostic-ai/skills/ps/SKILL.md",
		},
		{
			name: "configured rules folder with a pattern character", source: "windsurf",
			config: "outputs:\n  windsurf:\n    rules-dir: \"docs[v2]/rules\"\n",
			links:  map[string]string{"docs[v2]": "docs"},
			files:  map[string]string{"docs/rules/w.md": "Outside rule.\n"},
			want:   ".agnostic-ai/rules/w.md",
		},
		{
			// Kiro opens a prompt file a native agent names, so no list
			// of paths can know it (#4598).
			name: "prompt file behind a link to a folder Git ignores", source: "kiro",
			links: map[string]string{"prompts": "ignored/prompts"},
			files: map[string]string{".kiro/agents/rev.json": "{\"name\":\"rev\",\"description\":\"d\",\"prompt\":\"file://../../prompts/rev.md\"}\n", "ignored/prompts/rev.md": "Review prompt.\n"},
			want:  ".agnostic-ai/agents/rev.md",
		},
		{
			name: "settings file behind a link to a folder Git ignores", source: "goose",
			links:  map[string]string{".config/goose": "ignored/goose"},
			files:  map[string]string{"ignored/goose/settings.json": "{\"disabledPlugins\":[\"p1\"]}\n", ".agents/plugins/p1/skills/ps/SKILL.md": "---\nname: ps\ndescription: d\n---\nPlugin skill.\n"},
			absent: ".agnostic-ai/skills/ps/SKILL.md",
		},
		{
			name: "configured rules folder with a pattern character Git ignores", source: "windsurf",
			config: "outputs:\n  windsurf:\n    rules-dir: \"docs[v2]/rules\"\n",
			links:  map[string]string{"docs[v2]": "ignored/d"},
			files:  map[string]string{"ignored/d/rules/w.md": "Ignored rule.\n"},
			want:   ".agnostic-ai/rules/w.md",
		},
		{
			name: "spec folder", source: "claude",
			links: map[string]string{".agnostic-ai/rules": "rules"},
			files: map[string]string{"rules/foo.md": "Old rule.\n", ".claude/rules/foo.md": "Native rule.\n"},
			stops: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			printed, err := previewAndImport(t, func(t *testing.T, root, outside string) {
				t.Helper()
				writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex, windsurf, cursor, goose, kiro]\n"+tc.config)
				writeFile(t, filepath.Join(root, ".gitignore"), "ignored/\n")
				writeFile(t, filepath.Join(root, "AGENTS.md"), "# Root notes\n")
				writeFile(t, filepath.Join(root, "pkg", "main.go"), "package pkg\n")
				place := func(rel string) string {
					if strings.HasPrefix(rel, "ignored/") || strings.HasPrefix(rel, ".") {
						return filepath.Join(root, filepath.FromSlash(rel))
					}
					return filepath.Join(outside, filepath.FromSlash(rel))
				}
				for rel, body := range tc.files {
					writeFile(t, place(rel), body)
				}
				for link, target := range tc.links {
					at := filepath.Join(root, filepath.FromSlash(link))
					if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
						t.Fatal(err)
					}
					testutil.SymlinkOrSkip(t, relativeTo(t, at, place(target)), at)
				}
			}, tc.source)
			if tc.want != "" && !strings.Contains(printed, tc.want) {
				t.Errorf("the plan lost %s:\n%s", tc.want, printed)
			}
			if tc.absent != "" && strings.Contains(printed, tc.absent) {
				t.Errorf("the plan names %s:\n%s", tc.absent, printed)
			}
			if stopped := err != nil; stopped != tc.stops {
				t.Errorf("the preview ends with %v, want it to stop: %v\n%s", err, tc.stops, printed)
			}
		})
	}
}

// A folder link that bears the name of a nested instructions file is a
// file to the search of the project, and the import stops when it reads
// it. The preview copy holds a folder there, which the search must
// treat the same way and not pass over.
func TestImportPreview_StopsOnAFolderLinkNamedLikeANestedInstructionsFile(t *testing.T) {
	for source, file := range map[string]string{"codex": "AGENTS.md", "gemini": "GEMINI.md", "claude": "CLAUDE.md"} {
		for _, target := range []string{"outside", "node_modules/dep"} {
			t.Run(source+" "+target, func(t *testing.T) {
				printed, err := previewAndFailedImport(t, func(t *testing.T, root, outside string) {
					t.Helper()
					writeFile(t, filepath.Join(root, config.ConfigFileName), "version: 1\ntargets: [claude, codex, gemini]\n")
					writeFile(t, filepath.Join(root, "AGENTS.md"), "# Root notes\n")
					writeFile(t, filepath.Join(root, "lib", "main.go"), "package lib\n")
					to := outside
					if target != "outside" {
						to = filepath.Join(root, filepath.FromSlash(target))
					}
					outsideEntryFiles(t, to)
					at := filepath.Join(root, "lib", file)
					testutil.SymlinkOrSkip(t, relativeTo(t, at, to), at)
				}, source)
				if err == nil {
					t.Errorf("the preview does not stop:\n%s", printed)
				}
				if strings.Contains(printed, linkedMarker) {
					t.Errorf("the preview printed text from behind the link:\n%s", printed)
				}
			})
		}
	}
}
