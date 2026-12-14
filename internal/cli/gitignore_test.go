package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/config"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

func TestReplaceManagedBlock_AppendsToExisting(t *testing.T) {
	got := replaceManagedBlock("node_modules/\nbuild/\n", []string{"CLAUDE.md", ".claude/"})
	if !strings.Contains(got, "node_modules/") {
		t.Errorf("preserved lines lost: %q", got)
	}
	if !strings.Contains(got, gitignoreBlockStart) || !strings.Contains(got, gitignoreBlockEnd) {
		t.Errorf("missing markers: %q", got)
	}
	if !strings.Contains(got, "CLAUDE.md\n") {
		t.Errorf("missing entry: %q", got)
	}
}

func TestReplaceManagedBlock_HeaderCarriesRegenHint(t *testing.T) {
	got := replaceManagedBlock("", []string{"CLAUDE.md"})
	if !strings.Contains(got, gitignoreBlockHint) {
		t.Errorf("managed block header missing regen hint:\n%s", got)
	}
	// The hint sits on its own comment line between the note and the
	// first ignored path, so a reader staring at .gitignore learns the
	// outputs need `sync` to reappear.
	want := gitignoreBlockNote + "\n" + gitignoreBlockHint + "\n"
	if !strings.Contains(got, want) {
		t.Errorf("hint not on its own line after the note:\n%s", got)
	}
}

// A re-allow (`!`) line commits a generated file, so the block's blanket
// "Not committed" note is wrong for it. A comment ahead of the `!` lines
// scopes that note to the ignores above it (#1335).
func TestReplaceManagedBlock_NotesAllowLinesAsCommitted(t *testing.T) {
	got := replaceManagedBlock("", []string{"CLAUDE.md", "!fixtures/CLAUDE.md"})
	want := "CLAUDE.md\n" + gitignoreBlockAllowNote + "\n!fixtures/CLAUDE.md\n"
	if !strings.Contains(got, want) {
		t.Errorf("allow note not placed right before the first `!` line:\n%s", got)
	}
}

func TestReplaceManagedBlock_OmitsAllowNoteWithoutAllowLines(t *testing.T) {
	got := replaceManagedBlock("", []string{"CLAUDE.md", "AGENTS.md"})
	if strings.Contains(got, gitignoreBlockAllowNote) {
		t.Errorf("allow note must not appear without any `!` line:\n%s", got)
	}
}

func TestReplaceManagedBlock_ReplacesExistingBlock(t *testing.T) {
	first := replaceManagedBlock("", []string{"CLAUDE.md"})
	second := replaceManagedBlock(first, []string{"AGENTS.md", "GEMINI.md"})
	if strings.Contains(second, "CLAUDE.md") {
		t.Errorf("old entry leaked: %q", second)
	}
	for _, want := range []string{"AGENTS.md", "GEMINI.md"} {
		if !strings.Contains(second, want+"\n") {
			t.Errorf("missing %q: %q", want, second)
		}
	}
	if strings.Count(second, gitignoreBlockStart) != 1 {
		t.Errorf("expected exactly one block, got %q", second)
	}
}

func TestReplaceManagedBlock_EmptyEntriesRemovesBlock(t *testing.T) {
	withBlock := replaceManagedBlock("node_modules/\n", []string{"CLAUDE.md"})
	got := replaceManagedBlock(withBlock, nil)
	if strings.Contains(got, gitignoreBlockStart) {
		t.Errorf("expected block removed: %q", got)
	}
	if !strings.Contains(got, "node_modules/") {
		t.Errorf("preserved lines lost: %q", got)
	}
}

func TestReplaceManagedBlock_KeepsTheFileLineEndings(t *testing.T) {
	block := renderBlock([]string{"/AGENTS.md"})
	wider := renderBlock([]string{"/AGENTS.md", "/CLAUDE.md"})
	cases := []struct {
		name, content string
		entries       []string
		want          string
	}{
		{"keeps a CRLF block that lists the entries", crlf(block + "\n"), []string{"/AGENTS.md"}, crlf(block + "\n")},
		{"keeps a CRLF block between user lines", crlf("node_modules/\n\n" + block + "\nbuild/\n"), []string{"/AGENTS.md"}, crlf("node_modules/\n\n" + block + "\nbuild/\n")},
		{"writes a new entry in CRLF", crlf("node_modules/\n\n" + block + "\n"), []string{"/AGENTS.md", "/CLAUDE.md"}, crlf("node_modules/\n\n" + wider + "\n")},
		{"appends a CRLF block", "node_modules/\r\n", []string{"/AGENTS.md"}, crlf("node_modules/\n\n" + block + "\n")},
		{"removes a CRLF block", crlf("node_modules/\n\n" + block + "\nbuild/\n"), nil, crlf("node_modules/\n\nbuild/\n")},
		{"repairs the LF block and lone CR line an earlier sync wrote into a CRLF file", "a/\r\n\r\n\n" + block + "\n\r\nb/\r\n", []string{"/AGENTS.md"}, crlf("a/\n\n" + block + "\nb/\n")},
		{"repairs a damaged block-only file to CRLF", block + "\n\r\n", []string{"/AGENTS.md"}, crlf(block + "\n")},
		{"keeps a CRLF file with a bare CR line", "a/\r\nIcon\r\r\r\n\r\n" + crlf(block+"\n") + "b/\r\n", []string{"/AGENTS.md"}, "a/\r\nIcon\r\r\r\n\r\n" + crlf(block+"\n") + "b/\r\n"},
		{"keeps the LF ending of the user line before a CRLF block", "a/\r\nb/\r\nc/\n\n" + crlf(block+"\n"), []string{"/AGENTS.md"}, "a/\r\nb/\r\nc/\n\r\n" + crlf(block+"\n")},
		{"keeps the LF ending of the user line after a CRLF block", "a/\r\nb/\r\n\r\n" + crlf(block+"\n") + "c/\nd/\r\ne/\r\n", []string{"/AGENTS.md"}, "a/\r\nb/\r\n\r\n" + crlf(block+"\n") + "c/\nd/\r\ne/\r\n"},
		{"keeps blank CRLF lines after an LF block", "a/\nb/\n\n" + block + "\n\r\n\r\n\r\nc/\nd/\n", []string{"/AGENTS.md"}, "a/\nb/\n\n" + block + "\n\r\n\r\n\r\nc/\nd/\n"},
		{"keeps a mostly LF file with one CRLF line", "a/\nb/\r\nc/\nd/\n\n" + block + "\ne/\nf/\ng/\n", []string{"/AGENTS.md"}, "a/\nb/\r\nc/\nd/\n\n" + block + "\ne/\nf/\ng/\n"},
		{"keeps a mostly LF file whose last line is CRLF", "a/\nb/\nc/\nd/\n\n" + block + "\ne/\nf/\ng/\r\n", []string{"/AGENTS.md"}, "a/\nb/\nc/\nd/\n\n" + block + "\ne/\nf/\ng/\r\n"},
		{"writes LF on a tie", "a/\r\n\n" + block + "\nb/\n", []string{"/AGENTS.md", "/CLAUDE.md"}, "a/\r\n\n" + wider + "\nb/\n"},
		{"keeps an LF block-only file", block + "\n", []string{"/AGENTS.md"}, block + "\n"},
		{"appends an LF block to a CR-only file", "a/\rb/\r", []string{"/AGENTS.md"}, "a/\rb/\r\n\n" + block + "\n"},
		{"keeps a CR-only file that holds a block", "a/\rb/\r\n\n" + block + "\n", []string{"/AGENTS.md"}, "a/\rb/\r\n\n" + block + "\n"},
		{"keeps an LF file as it is", "node_modules/\n\n" + block + "\nbuild/\n", []string{"/AGENTS.md", "/CLAUDE.md"}, "node_modules/\n\n" + wider + "\nbuild/\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := replaceManagedBlock(tc.content, tc.entries)
			if got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
			for pass := 2; pass <= 3; pass++ {
				if again := replaceManagedBlock(got, tc.entries); again != got {
					t.Fatalf("pass %d changed the file:\ngot  %q\nwant %q", pass, again, got)
				}
			}
		})
	}
}

func TestRenderWorktreeInclude_KeepsCRLF(t *testing.T) {
	cfg := &config.Config{Targets: []string{"claude"}, Gitignore: config.Gitignore{Enabled: true}}
	lf := renderWorktreeInclude("", cfg, []string{"/.env"})
	if strings.Contains(lf, "\r") {
		t.Fatalf("new file has CR: %q", lf)
	}
	existing := crlf(".secrets\n\n" + lf)
	if got := renderWorktreeInclude(existing, cfg, []string{"/.env"}); got != existing {
		t.Errorf("rewrote a CRLF file that needs no change:\ngot  %q\nwant %q", got, existing)
	}
	wider := []string{"/.env", "/.env.local"}
	want := crlf(".secrets\n\n" + renderWorktreeInclude("", cfg, wider))
	if got := renderWorktreeInclude(existing, cfg, wider); got != want {
		t.Errorf("new entry not written in CRLF:\ngot  %q\nwant %q", got, want)
	}
}

func TestWithRuntimeIgnores_AddsMissingEntriesInTheBlockLineEnding(t *testing.T) {
	block := renderBlock([]string{"/AGENTS.md"})
	added := withRuntimeIgnores(block + "\n")
	cases := []struct{ name, content, want string }{
		{"CRLF block", crlf(block + "\n"), crlf(added)},
		{"LF block in a CRLF file", crlf("a/\nb/\n\n") + block + "\n", crlf("a/\nb/\n\n") + added},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := withRuntimeIgnores(tc.content); got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestReplaceManagedBlock_EmptyFileEmptyEntriesNoop(t *testing.T) {
	if got := replaceManagedBlock("", nil); got != "" {
		t.Errorf("expected empty string, got %q", got)
	}
}

func TestUpdateGitignore_RejectsTruncatedBlock(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".gitignore")
	original := "node_modules/\n" + gitignoreBlockStart + "\n.env\nsecrets/\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	err := updateGitignore(root, &config.Config{}, []string{"/CLAUDE.md"})
	if err == nil || !strings.Contains(err.Error(), gitignoreBlockEnd) {
		t.Errorf("expected missing marker error, got %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Errorf("file changed: %q", got)
	}
}

func TestEnsureManagedGitignore_RejectsTruncatedBlock(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".gitignore")
	original := gitignoreBlockStart + "\n.env\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureManagedGitignore(root); err == nil || !strings.Contains(err.Error(), gitignoreBlockEnd) {
		t.Errorf("expected missing marker error, got %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Errorf("file changed: %q", got)
	}
}

func TestWriteWorktreeInclude_RejectsTruncatedBlock(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, worktreeIncludeFile)
	original := gitignoreBlockStart + "\n.env\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := writeWorktreeInclude(root, &config.Config{}, nil)
	if err == nil || !strings.Contains(err.Error(), gitignoreBlockEnd) {
		t.Errorf("expected missing marker error, got %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Errorf("file changed: %q", got)
	}
}

func TestWidenIgnores_PreservesTruncatedBlock(t *testing.T) {
	original := "node_modules/\n" + gitignoreBlockStart + "\n.env\nsecrets/\n"
	got := widenIgnores([]priorFile{{path: ".gitignore", content: []byte(original)}}, ".gitignore", []string{"/CLAUDE.md"})
	if string(got[0].content) != original {
		t.Errorf("file changed: %q", got[0].content)
	}
}

func TestUpdateGitignore_CreatesFileWhenMissing(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	cfg := &config.Config{Gitignore: config.Gitignore{Enabled: true}}
	if err := updateGitignore(".", cfg, []string{"CLAUDE.md"}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "CLAUDE.md") {
		t.Errorf("missing entry: %s", got)
	}
}

func TestBuildManagedBlock_IncludesFixedEntries(t *testing.T) {
	block := buildManagedBlock(&config.Config{}, nil, nil)
	for _, want := range []string{
		"/agnostic-ai.local.yaml",
		"/.agnostic-ai/.command-lock",
		"/.agnostic-ai/.sync-state",
		"/.agnostic-ai/packs/",
		"/.agnostic-ai/local/",
	} {
		found := false
		for _, e := range block {
			if e == want {
				found = true
			}
		}
		if !found {
			t.Errorf("managed block missing fixed entry %q, got %v", want, block)
		}
	}
}

func TestBuildManagedBlock_NeverIgnoresTheAgnosticEntryPoint(t *testing.T) {
	// The first sync in a fresh project writes AGNOSTIC_AI.md and so records
	// it as an emitted path; later syncs read it from disk and skip the
	// write. Left alone that makes the first .gitignore differ from every
	// later one, and worse, ignores a source file (#580).
	block := buildManagedBlock(&config.Config{}, []string{adapters.AgnosticEntryPointPath}, nil)
	for _, e := range block {
		if strings.Contains(e, "AGNOSTIC_AI.md") {
			t.Errorf("managed block ignores the source entry point %q, got %v", e, block)
		}
	}
}

func TestUpdateGitignore_StripsLooseFixedDuplicatesAndConsolidates(t *testing.T) {
	dir := t.TempDir()
	legacy := "node_modules/\n" +
		"agnostic-ai.local.yaml\n" +
		".agnostic-ai/.sync-state\n" +
		".agnostic-ai/packs/\n\n" +
		gitignoreBlockStart + "\n" + gitignoreBlockNote + "\n" +
		"/.agnostic-ai/.sync-state\n/.claude/\n/CLAUDE.md\n" +
		gitignoreBlockEnd + "\n"
	path := filepath.Join(dir, ".gitignore")
	if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{Gitignore: config.Gitignore{Enabled: true}}
	block := buildManagedBlock(cfg, []string{".claude/settings.json", "CLAUDE.md"}, nil)
	if err := updateGitignore(dir, cfg, block); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := string(got)

	if !strings.Contains(out, "node_modules/") {
		t.Errorf("dropped unmanaged line:\n%s", out)
	}
	for _, bare := range []string{"\nagnostic-ai.local.yaml\n", "\n.agnostic-ai/.sync-state\n", "\n.agnostic-ai/packs/\n"} {
		if strings.Contains(out, bare) {
			t.Errorf("loose duplicate %q survived:\n%s", strings.TrimSpace(bare), out)
		}
	}
	if n := strings.Count(out, ".agnostic-ai/.sync-state"); n != 1 {
		t.Errorf("expected one .sync-state entry, got %d:\n%s", n, out)
	}
	for _, want := range []string{"/agnostic-ai.local.yaml", "/.agnostic-ai/.sync-state", "/.agnostic-ai/packs/"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing anchored fixed entry %q:\n%s", want, out)
		}
	}
}

func TestEnsureManagedGitignore_CreatesWhenAbsentNoopWhenPresent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".gitignore")

	if err := ensureManagedGitignore(dir); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(first), "/.agnostic-ai/packs/") {
		t.Errorf("expected packs entry after create:\n%s", first)
	}

	enriched := strings.Replace(string(first), gitignoreBlockEnd, "/.claude/\n"+gitignoreBlockEnd, 1)
	if err := os.WriteFile(path, []byte(enriched), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureManagedGitignore(dir); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != enriched {
		t.Errorf("ensureManagedGitignore clobbered an existing block:\nwant:\n%s\ngot:\n%s", enriched, after)
	}
}

func TestUpdateGitignore_RespectsCustomPath(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	cfg := &config.Config{Gitignore: config.Gitignore{Enabled: true, Path: ".gitignore.local"}}
	if err := updateGitignore(".", cfg, []string{"X"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitignore.local")); err != nil {
		t.Errorf("expected custom path: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitignore")); !os.IsNotExist(err) {
		t.Errorf("expected default path untouched, err=%v", err)
	}
}

func TestUpdateGitignore_NoopWhenContentMatches(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	cfg := &config.Config{Gitignore: config.Gitignore{Enabled: true}}
	if err := updateGitignore(".", cfg, []string{"CLAUDE.md"}); err != nil {
		t.Fatal(err)
	}
	first, err := os.Stat(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	// Run again with the same entries; mtime should not change.
	if err := updateGitignore(".", cfg, []string{"CLAUDE.md"}); err != nil {
		t.Fatal(err)
	}
	second, err := os.Stat(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if !first.ModTime().Equal(second.ModTime()) {
		t.Errorf("expected no rewrite when content unchanged")
	}
}

func TestNormalizeGitignorePath(t *testing.T) {
	cases := map[string]string{
		"./CLAUDE.md":         "/CLAUDE.md",
		".claude/agents/x.md": "/.claude/agents/x.md",
		"/AGENTS.md":          "/AGENTS.md",
		".":                   "",
	}
	for in, want := range cases {
		if got := normalizeGitignorePath(in); got != want {
			t.Errorf("normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeAndSort_DedupesAndSorts(t *testing.T) {
	got := normalizeAndSort([]string{
		"./b.md",
		"a.md",
		"b.md",
		"./b.md",
	})
	want := []string{"/a.md", "/b.md"}
	if len(got) != len(want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("index %d: got %q, want %q", i, got[i], w)
		}
	}
}

// Regression for #362: managed entries must be root-anchored so an
// unanchored basename (CONVENTIONS.md, .rules, AGENTS.md) cannot match a
// same-named golden fixture nested under internal/adapters/*/testdata/.
func TestNormalizeAndSort_AnchorsEveryEntry(t *testing.T) {
	got := normalizeAndSort([]string{"CONVENTIONS.md", ".rules", ".claude/rules/x.md", "AGENTS.md"})
	for _, e := range got {
		if !strings.HasPrefix(e, "/") {
			t.Errorf("entry %q not root-anchored", e)
		}
	}
}

func TestResolveGitignore_FlagOverridesConfig(t *testing.T) {
	cfg := &config.Config{Gitignore: config.Gitignore{Enabled: true}}
	if resolveGitignore(cfg, "off") {
		t.Error("flag off should win over config on")
	}
	if !resolveGitignore(cfg, "on") {
		t.Error("flag on should be honored")
	}
	if !resolveGitignore(cfg, "") {
		t.Error("no flag should defer to config (true)")
	}
	cfg.Gitignore.Enabled = false
	if resolveGitignore(cfg, "") {
		t.Error("no flag should defer to config (false)")
	}
}

func TestValidateGitignoreFlag(t *testing.T) {
	for _, ok := range []string{"", "on", "off", "true", "false"} {
		if err := validateGitignoreFlag(ok); err != nil {
			t.Errorf("expected %q to validate, got %v", ok, err)
		}
	}
	for _, bad := range []string{"yes", "no", "1", "0", "maybe"} {
		if err := validateGitignoreFlag(bad); err == nil {
			t.Errorf("expected %q to error", bad)
		}
	}
}

func TestCollapseManagedEntries_FoldsOutputSubdirsKeepsRootAndSources(t *testing.T) {
	in := []string{
		"/.agnostic-ai/.sync-state",
		"/.claude/CLAUDE.md",
		"/.claude/README.md",
		"/.claude/skills/test/SKILL.md",
		"/.codex/agents/x.md",
		"/AGENTS.md",
	}
	got := collapseManagedEntries(in, outputDirs{}, []string{".agnostic-ai"}, nil)
	want := []string{
		"/.agnostic-ai/.sync-state", // protected source dir: kept precise
		"/.claude/CLAUDE.md",        // file under tool dir: kept precise
		"/.claude/README.md",        // file under tool dir: kept precise
		"/.claude/skills/",          // output subdir: collapsed
		"/.codex/agents/",           // output subdir: collapsed
		"/AGENTS.md",                // root file: kept
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] got %q want %q", i, got[i], want[i])
		}
	}
}

// Regression for #414: collapsing stops at the generated subdirectory so a
// hand-authored file living directly under the same tool dir is never
// swallowed by a `/.claude/` ignore.
func TestCollapseManagedEntries_DoesNotSwallowHandAuthoredSiblings(t *testing.T) {
	// Only the generated rules subdir is emitted; settings.json is
	// hand-authored and never appears in the entry list.
	got := collapseManagedEntries([]string{"/.claude/rules/auth.md"}, outputDirs{}, nil, nil)
	want := []string{"/.claude/rules/"}
	if len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("got %v, want %v", got, want)
	}
	for _, e := range got {
		if e == "/.claude/" {
			t.Fatalf("whole tool dir ignored, would hide hand-authored siblings: %v", got)
		}
	}
}

func TestCollapseManagedEntries_NeverIgnoresSourceTree(t *testing.T) {
	// A spec living under .agnostic-ai must never be collapsed into
	// `/.agnostic-ai/`, which would ignore committed sources.
	in := []string{"/.agnostic-ai/.sync-state", "/.agnostic-ai/agents/a.md"}
	got := collapseManagedEntries(in, outputDirs{}, []string{".agnostic-ai"}, nil)
	for _, e := range got {
		if e == "/.agnostic-ai/" {
			t.Fatalf("source dir was collapsed: %v", got)
		}
	}
}

func TestNormalizeAllowEntries_PrefixesDedupesSorts(t *testing.T) {
	got := normalizeAllowEntries([]string{
		"internal/adapters/**/testdata/**",
		"!**/AGENTS.md",        // user-supplied bang is tolerated, not doubled
		"./fixtures/CLAUDE.md", // leading ./ stripped
		"  ",                   // blank dropped
		"**/AGENTS.md",         // duplicate of the bang form above
	})
	want := []string{
		"!**/AGENTS.md",
		"!fixtures/CLAUDE.md",
		"!internal/adapters/**/testdata/**",
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] got %q want %q", i, got[i], want[i])
		}
	}
}

// The managed block lists collapsed ignores first, then re-allow lines so a
// fixture tree stays tracked even when enabled (#388).
func TestBuildManagedBlock_AppendsAllowExceptionsLast(t *testing.T) {
	cfg := &config.Config{}
	cfg.Gitignore.Allow = []string{"internal/adapters/**/testdata/**"}
	got := buildManagedBlock(cfg, []string{".claude/CLAUDE.md", "AGENTS.md"}, nil)
	if len(got) == 0 || got[len(got)-1] != "!internal/adapters/**/testdata/**" {
		t.Fatalf("re-allow line not appended last: %v", got)
	}
	for _, e := range got[:len(got)-1] {
		if strings.HasPrefix(e, "!") {
			t.Errorf("re-allow line %q appeared before ignores: %v", e, got)
		}
	}
}

func TestProtectedSourceTopDirs_IncludesLayerAndSources(t *testing.T) {
	cfg := &config.Config{}
	cfg.Sources.Agents = ".agnostic-ai/agents"
	cfg.Sources.Skills = "specs/skills"
	got := protectedSourceTopDirs(cfg)
	found := map[string]bool{}
	for _, d := range got {
		found[d] = true
	}
	for _, want := range []string{".agnostic-ai", "specs"} {
		if !found[want] {
			t.Errorf("missing protected dir %q in %v", want, got)
		}
	}
}

func TestGitignoreHintsForTargets_ClaudeContributesLocalArtifacts(t *testing.T) {
	cfg := &config.Config{}
	hints := gitignoreHintsForTargets(cfg, []string{"claude"})
	block := buildManagedBlock(cfg, hints, nil)
	for _, want := range []string{"/.claude/agent-memory-local/", "/.claude/settings.local.json", "/.claude/worktrees/", "/.claude/scheduled_tasks.lock"} {
		found := false
		for _, e := range block {
			if e == want {
				found = true
			}
		}
		if !found {
			t.Errorf("managed block missing claude hint %q, got %v", want, block)
		}
	}
	for _, e := range block {
		if e == "/.claude/agent-memory/" {
			t.Errorf("shareable agent memory store ignored: %v", block)
		}
	}
}

func TestGitignoreHintsForTargets_ClaudeLocalArtifactsFollowDirOverride(t *testing.T) {
	cfg := &config.Config{Outputs: map[string]config.Output{"claude": {Dir: "vendor/.claude"}}}
	hints := gitignoreHintsForTargets(cfg, []string{"claude"})
	want := []string{"vendor/.claude/agent-memory-local/", "vendor/.claude/settings.local.json", "vendor/.claude/worktrees/", "vendor/.claude/scheduled_tasks.lock", "vendor/.claude/settings.local.json.bak", "vendor/.claude/scheduled_tasks.lock.bak"}
	if len(hints) != len(want) {
		t.Fatalf("hints = %v, want %v", hints, want)
	}
	for i := range want {
		if hints[i] != want[i] {
			t.Errorf("hints[%d] = %q, want %q", i, hints[i], want[i])
		}
	}
}

func TestGitignoreHintsForTargets_AbsentWhenClaudeNotEnabled(t *testing.T) {
	hints := gitignoreHintsForTargets(&config.Config{}, []string{"codex", "gemini"})
	if len(hints) != 0 {
		t.Errorf("expected no hints without claude, got %v", hints)
	}
}

func TestBuildManagedBlock_KeepsPreciseEntriesAroundUnmanagedFile(t *testing.T) {
	// hand-x.md matches no spec, so sync never tries to write it: the
	// config pattern alone must keep /.claude/agents/ from collapsing.
	entries := []string{".claude/agents/a.md", ".claude/rules/r.md"}
	cfg := &config.Config{}
	cfg.Sync.Unmanaged = []string{".claude/agents/hand-*.md"}

	block := buildManagedBlock(cfg, entries, nil)

	has := map[string]bool{}
	for _, e := range block {
		has[e] = true
		if strings.Contains(e, "hand-") {
			t.Errorf("user-owned file listed in the block: %v", block)
		}
	}
	if has["/.claude/agents/"] {
		t.Errorf("directory holding a user-owned file collapsed: %v", block)
	}
	for _, want := range []string{"/.claude/agents/a.md", "/.claude/rules/"} {
		if !has[want] {
			t.Errorf("block missing %q: %v", want, block)
		}
	}
}

func TestCollapseManagedEntries_UnmanagedDirsStayExpanded(t *testing.T) {
	in := []string{"/.claude/agents/a.md", "/.claude/agents/b.md", "/.codex/agents/x.md"}

	got := collapseManagedEntries(in, outputDirs{}, nil, []string{".claude/agents/hand-*.md"})

	want := []string{"/.claude/agents/a.md", "/.claude/agents/b.md", "/.codex/agents/"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// Regression for #846: with a nested `outputs.<target>.dir` the block must
// still collapse at the generated subdirectory below the configured dir. The
// old first-two-segments rule folded everything into `/vendor/.claude/`,
// which hid hand-authored files and the shareable agent-memory store.
func TestBuildManagedBlock_NestedOutputDirCollapsesBelowIt(t *testing.T) {
	cfg := &config.Config{Outputs: map[string]config.Output{"claude": {Dir: "vendor/.claude"}}}
	entries := []string{
		"vendor/.claude/CLAUDE.md",
		"vendor/.claude/agents/scout.md",
		"vendor/.claude/skills/demo/SKILL.md",
	}

	block := buildManagedBlock(cfg, entries, nil)

	has := map[string]bool{}
	for _, e := range block {
		has[e] = true
	}
	for _, want := range []string{
		"/vendor/.claude/CLAUDE.md",
		"/vendor/.claude/agents/",
		"/vendor/.claude/skills/",
	} {
		if !has[want] {
			t.Errorf("block missing %q: %v", want, block)
		}
	}
	for _, unwanted := range []string{"/vendor/", "/vendor/.claude/"} {
		if has[unwanted] {
			t.Errorf("collapsed too shallow, %q would hide hand-authored files: %v", unwanted, block)
		}
	}
}

// The default `.claude` dir needs no override to collapse correctly; the
// nested-dir fix must leave it byte-identical.
func TestBuildManagedBlock_DefaultOutputDirCollapseUnchanged(t *testing.T) {
	entries := []string{
		".claude/CLAUDE.md",
		".claude/agents/scout.md",
		".claude/skills/demo/SKILL.md",
	}

	block := buildManagedBlock(&config.Config{}, entries, nil)

	has := map[string]bool{}
	for _, e := range block {
		has[e] = true
	}
	for _, want := range []string{"/.claude/CLAUDE.md", "/.claude/agents/", "/.claude/skills/"} {
		if !has[want] {
			t.Errorf("block missing %q: %v", want, block)
		}
	}
	if has["/.claude/"] {
		t.Errorf("whole tool dir ignored: %v", block)
	}
}

// A per-kind dir override is itself fully generated, so it collapses at the
// dir rather than one level below it.
func TestBuildManagedBlock_NestedKindDirCollapsesAtTheDir(t *testing.T) {
	cfg := &config.Config{Outputs: map[string]config.Output{"cursor": {RulesDir: "config/editor/.cursor/rules"}}}

	block := buildManagedBlock(cfg, []string{"config/editor/.cursor/rules/style.mdc"}, nil)

	has := map[string]bool{}
	for _, e := range block {
		has[e] = true
	}
	if !has["/config/editor/.cursor/rules/"] {
		t.Errorf("block missing the collapsed rules dir: %v", block)
	}
	for _, unwanted := range []string{"/config/", "/config/editor/"} {
		if has[unwanted] {
			t.Errorf("collapsed too shallow, %q: %v", unwanted, block)
		}
	}
}

// The #414 guard still applies below a nested dir: a user-owned path under
// `sync.unmanaged` keeps its directory expanded. Both halves run, because
// asserting only the expanded case would pass just as well if collapsing
// never happened here at all (#850).
func TestBuildManagedBlock_NestedOutputDirRespectsUnmanaged(t *testing.T) {
	newCfg := func() *config.Config {
		return &config.Config{Outputs: map[string]config.Output{"claude": {Dir: "vendor/.claude"}}}
	}
	entries := func(cfg *config.Config) map[string]bool {
		has := map[string]bool{}
		for _, e := range buildManagedBlock(cfg, []string{"vendor/.claude/agents/scout.md"}, nil) {
			has[e] = true
		}
		return has
	}

	// Without a user-owned sibling, the generated subdirectory collapses.
	// It stops there rather than at the tool dir, so siblings such as
	// settings.json stay visible.
	plain := entries(newCfg())
	if !plain["/vendor/.claude/agents/"] {
		t.Fatalf("a nested output dir with no unmanaged sibling should collapse: %v", plain)
	}
	if plain["/vendor/.claude/"] {
		t.Errorf("collapsed past the generated subdirectory: %v", plain)
	}

	// With one, it must not, or the block would ignore a file the user owns.
	cfg := newCfg()
	cfg.Sync.Unmanaged = []string{"vendor/.claude/agents/hand-*.md"}
	guarded := entries(cfg)
	if !guarded["/vendor/.claude/agents/scout.md"] {
		t.Errorf("block missing the precise generated file: %v", guarded)
	}
	for _, unwanted := range []string{"/vendor/.claude/agents/", "/vendor/.claude/"} {
		if guarded[unwanted] {
			t.Errorf("directory holding a user-owned file collapsed, %q: %v", unwanted, guarded)
		}
	}
}

// Regression for #1264: a scoped rule writes into a project directory, not
// a tool dir. Collapsing `services/api/AGENTS.md` into `/services/api/`
// hid every new source file there from git, and `gitignore.allow` could
// not re-include them.
func TestBuildManagedBlock_ScopedOutputsStayPrecise(t *testing.T) {
	entries := []string{
		".claude/rules/services/api/api.md",
		"services/api/.cursor/BUGBOT.md",
		"services/api/.trae/rules/api.md",
		"services/api/AGENTS.md",
		"services/api/GEMINI.md",
	}

	block := buildManagedBlock(&config.Config{}, entries, []string{"services/api"})

	has := map[string]bool{}
	for _, e := range block {
		has[e] = true
	}
	for _, want := range []string{
		"/.claude/rules/",
		"/services/api/.cursor/BUGBOT.md",
		"/services/api/.trae/rules/api.md",
		"/services/api/AGENTS.md",
		"/services/api/GEMINI.md",
	} {
		if !has[want] {
			t.Errorf("block missing %q: %v", want, block)
		}
	}
	for _, unwanted := range []string{"/services/", "/services/api/"} {
		if has[unwanted] {
			t.Errorf("project directory %q ignored: %v", unwanted, block)
		}
	}
}

// Regression for #1304: `.github` is Copilot's tool dir, so guessing the
// tool dir from the first segment collapsed a scope inside it into
// `/.github/workflows/` and git ignored every new workflow file.
func TestBuildManagedBlock_ScopeInsideDotFolderStaysPrecise(t *testing.T) {
	entries := []string{
		".github/instructions/wf.instructions.md",
		".github/workflows/.agents/REVIEW.md",
		".github/workflows/.cursor/BUGBOT.md",
		".github/workflows/AGENTS.md",
	}

	block := buildManagedBlock(&config.Config{}, entries, []string{".github/workflows"})

	has := map[string]bool{}
	for _, e := range block {
		has[e] = true
	}
	for _, want := range []string{
		"/.github/instructions/",
		"/.github/workflows/.agents/REVIEW.md",
		"/.github/workflows/.cursor/BUGBOT.md",
		"/.github/workflows/AGENTS.md",
	} {
		if !has[want] {
			t.Errorf("block missing %q: %v", want, block)
		}
	}
	for _, unwanted := range []string{"/.github/", "/.github/workflows/", "/.github/workflows/.agents/", "/.github/workflows/.cursor/"} {
		if has[unwanted] {
			t.Errorf("scope directory %q ignored: %v", unwanted, block)
		}
	}
}

// A generated dir configured below a scope still collapses: the scope only
// keeps its own project files visible.
func TestBuildManagedBlock_OutputDirBelowScopeStillCollapses(t *testing.T) {
	cfg := &config.Config{Outputs: map[string]config.Output{"claude": {Dir: "vendor/.claude"}}}

	block := buildManagedBlock(cfg, []string{"vendor/.claude/rules/vendor/x.md", "vendor/AGENTS.md"}, []string{"vendor"})

	has := map[string]bool{}
	for _, e := range block {
		has[e] = true
	}
	for _, want := range []string{"/vendor/.claude/rules/", "/vendor/AGENTS.md"} {
		if !has[want] {
			t.Errorf("block missing %q: %v", want, block)
		}
	}
}

func TestSync_GitignoreKeepsScopeInsideDotFolderVisible(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)
	silence(t)
	mustWrite := func(rel, content string) {
		t.Helper()
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("agnostic-ai.yaml", "version: 1\ntargets: [codex, copilot]\ngitignore:\n  enabled: true\n")
	mustWrite(".agnostic-ai/rules/wf.md", "---\nname: wf\ndescription: Workflows.\nscope: .github/workflows\n---\nPin actions.\n")

	root := NewRootCmd("test")
	root.SetArgs([]string{"sync", "--all"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	if !slices.Contains(lines, "/.github/workflows/AGENTS.md") {
		t.Errorf(".gitignore does not list the scoped file:\n%s", data)
	}
	if slices.Contains(lines, "/.github/workflows/") {
		t.Errorf(".gitignore ignores the whole scope directory:\n%s", data)
	}
}

// A per-kind dir that is a single segment doubles as the tool dir the user
// drops hand-written files into, so it stays expanded. `.clinerules` is the
// override the cline adapter documents for the pre-migration rule path.
func TestBuildManagedBlock_SingleSegmentPerKindDirStaysExpanded(t *testing.T) {
	cfg := &config.Config{Outputs: map[string]config.Output{"cline": {RulesDir: ".clinerules"}}}

	block := buildManagedBlock(cfg, []string{".clinerules/x.md"}, nil)

	has := map[string]bool{}
	for _, e := range block {
		has[e] = true
	}
	if !has["/.clinerules/x.md"] {
		t.Errorf("block missing the precise generated file: %v", block)
	}
	if has["/.clinerules/"] {
		t.Errorf("single-segment per-kind dir collapsed, hiding hand-written siblings: %v", block)
	}
}

func TestIgnoreFileWrites_ReplaceTheFileWhole(t *testing.T) {
	cfg := &config.Config{Targets: []string{"claude"}, Gitignore: config.Gitignore{Enabled: true}}
	cases := map[string]struct {
		file  string
		write func(root string) error
	}{
		"updateGitignore": {".gitignore", func(root string) error {
			return updateGitignore(root, cfg, []string{"CLAUDE.md"})
		}},
		"ensureManagedGitignore": {".gitignore", ensureManagedGitignore},
		"writeWorktreeInclude": {worktreeIncludeFile, func(root string) error {
			_, err := writeWorktreeInclude(root, cfg, []string{".env"})
			return err
		}},
		"restoreFiles": {".gitignore", func(root string) error {
			return restoreFiles([]priorFile{{path: filepath.Join(root, ".gitignore"), content: []byte("restored\n")}})
		}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, tc.file)
			if err := os.WriteFile(path, []byte("node_modules/\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			held := filepath.Join(root, "held")
			if err := os.Link(path, held); err != nil {
				t.Skipf("hard links unavailable: %v", err)
			}
			if err := tc.write(root); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(path); string(got) == "node_modules/\n" {
				t.Fatal("file was not changed")
			}
			if got, _ := os.ReadFile(held); string(got) != "node_modules/\n" {
				t.Errorf("file was rewritten in place: %q", got)
			}
		})
	}
}
