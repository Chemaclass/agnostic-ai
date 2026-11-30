package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// untrackFixture sets up the scenario the issue describes: a project
// that committed a generated file before turning gitignore management
// on. It syncs once with gitignore off (so the file is written and
// nothing added to .gitignore), commits it, then flips gitignore on so
// the next sync's managed block covers the file git already tracks.
func untrackFixture(t *testing.T) (dir string, gitc func(args ...string)) {
	t.Helper()
	dir, gitc = gitRepo(t)
	testutil.Chdir(t, dir)
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\ngitignore:\n  enabled: false\n")
	writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "r1.md"), "---\nname: r1\n---\nrule body\n")
	silence(t)
	captureLogOut(t)
	if err := runSyncArgs(t); err != nil {
		t.Fatal(err)
	}
	gitc("add", "-A")
	gitc("commit", "-q", "-m", "base")
	writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [claude]\ngitignore:\n  enabled: true\n")
	// Materialize the managed .gitignore block on disk: sync only
	// rewrites it during a real run, and doctor never writes at all.
	// The file stays tracked, since only --untrack removes it.
	if err := runSyncArgs(t); err != nil {
		t.Fatal(err)
	}
	return dir, gitc
}

func TestSyncUntrack_ReportsButDoesNotRemoveWithoutTheFlag(t *testing.T) {
	dir, _ := untrackFixture(t)
	logBuf := captureLogOut(t)

	if err := runSyncArgs(t); err != nil {
		t.Fatalf("sync: %v", err)
	}

	rule := filepath.ToSlash(filepath.Join(".claude", "rules", "r1.md"))
	if !strings.Contains(logBuf.String(), "tracked despite being ignored") || !strings.Contains(logBuf.String(), "git rm --cached "+rule) {
		t.Errorf("sync should report the exact untrack command, got:\n%s", logBuf.String())
	}
	if strings.Contains(logBuf.String(), " to commit:") && strings.Contains(logBuf.String(), rule) {
		t.Errorf("the tracked-and-ignored file must not appear in the commit hint:\n%s", logBuf.String())
	}
	if tracked := git(t, dir, "ls-files", "--", rule); tracked == "" {
		t.Error("without --untrack, the file must remain tracked")
	}
}

func TestSyncUntrack_RemovesFromIndexKeepsWorkingTree(t *testing.T) {
	dir, _ := untrackFixture(t)
	logBuf := captureLogOut(t)
	path := filepath.Join(dir, ".claude", "rules", "r1.md")
	before := readFile(t, path)

	if err := runSyncArgs(t, "--untrack"); err != nil {
		t.Fatalf("sync --untrack: %v", err)
	}

	rule := filepath.ToSlash(filepath.Join(".claude", "rules", "r1.md"))
	if !strings.Contains(logBuf.String(), "untracked") {
		t.Errorf("sync --untrack should report the untrack, got:\n%s", logBuf.String())
	}
	for _, want := range []string{"other clones", "next pull", "install-hook --post-checkout", "agnostic-ai sync"} {
		if !strings.Contains(logBuf.String(), want) {
			t.Errorf("untrack warning misses %s: %s", want, logBuf.String())
		}
	}
	if tracked := git(t, dir, "ls-files", "--", rule); tracked != "" {
		t.Errorf("--untrack should remove %s from the index, git still lists: %q", rule, tracked)
	}
	if got := readFile(t, path); got != before {
		t.Errorf("--untrack must not touch the working tree copy, got %q, want %q", got, before)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the file must still exist on disk: %v", err)
	}
}

func TestSyncUntrack_KeepsTrackedFilesUnderGeneratedFileName(t *testing.T) {
	for _, name := range []string{"human", "JSON"} {
		t.Run(name, func(t *testing.T) {
			dir, gitc := gitRepo(t)
			testutil.Chdir(t, dir)
			silence(t)
			writeFile(t, filepath.Join(dir, "agnostic-ai.yaml"), "version: 1\ntargets: [gemini]\ngitignore:\n  enabled: true\n")
			writeFile(t, filepath.Join(dir, ".agnostic-ai", "rules", "example.md"), "---\nname: example\n---\nA rule.\n")
			note := filepath.Join("GEMINI.md", "notes.md")
			writeFile(t, filepath.Join(dir, note), "user notes\n")
			gitc("add", "--", filepath.ToSlash(note))
			gitc("commit", "-q", "-m", "track notes")
			if err := os.Rename(filepath.Join(dir, "GEMINI.md"), filepath.Join(dir, "saved-notes")); err != nil {
				t.Fatal(err)
			}
			args := []string{"--untrack"}
			if name == "JSON" {
				args = append(args, "--json")
			}
			if err := runSync(t, args...); err != nil {
				t.Fatal(err)
			}
			if info, err := os.Stat(filepath.Join(dir, "GEMINI.md")); err != nil || !info.Mode().IsRegular() {
				t.Errorf("expected a generated GEMINI.md file, stat result %v, error %v", info, err)
			}
			if got := git(t, dir, "ls-files", "--", filepath.ToSlash(note)); got != filepath.ToSlash(note) {
				t.Errorf("expected notes to remain tracked, got %q", got)
			}
			if got := readFile(t, filepath.Join(dir, "saved-notes", "notes.md")); got != "user notes\n" {
				t.Errorf("saved notes = %q", got)
			}
		})
	}
}

func TestSyncUntrack_SkillLinksRemoveOnlyGeneratedFilesFromIndex(t *testing.T) {
	if !skillLinksWork() {
		t.Skip("filesystem cannot make skill links")
	}
	dir, gitc := gitRepo(t)
	testutil.Chdir(t, dir)
	silence(t)
	cfg := filepath.Join(dir, "agnostic-ai.yaml")
	writeFile(t, cfg, "version: 1\ntargets: [codex, cursor]\ngitignore:\n  enabled: false\n")
	source := filepath.Join(dir, ".agnostic-ai", "skills", "greet")
	writeFile(t, filepath.Join(source, "SKILL.md"),
		"---\nname: greet\ndescription: Say hi\n---\nGreet the user.\n")
	writeFile(t, filepath.Join(source, "old.txt"), "generated asset\n")
	if err := runSync(t); err != nil {
		t.Fatal(err)
	}
	skillDir := filepath.Join(".cursor", "skills", "greet")
	generated := filepath.ToSlash(filepath.Join(skillDir, "SKILL.md"))
	note := filepath.ToSlash(filepath.Join(skillDir, "notes.md"))
	writeFile(t, filepath.Join(dir, note), "user notes\n")
	oldAsset := filepath.ToSlash(filepath.Join(skillDir, "old.txt"))
	gitc("add", "--", generated, note, oldAsset)
	gitc("commit", "-q", "-m", "track skill files")
	if err := os.Rename(filepath.Join(dir, note), filepath.Join(dir, "saved-notes.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, oldAsset), filepath.Join(dir, "saved-asset.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(source, "old.txt")); err != nil {
		t.Fatal(err)
	}
	canonical := filepath.Join(dir, ".agents", "skills", "greet", "old.txt")
	writeFile(t, canonical, "edited asset\n")
	writeFile(t, cfg, sharedSkillsCfg+"gitignore:\n  enabled: true\n")

	if err := runSync(t, "--untrack"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Readlink(filepath.Join(dir, skillDir)); err != nil {
		t.Errorf("expected a shared skill link: %v", err)
	}
	if got := git(t, dir, "ls-files", "--", generated, note, oldAsset); got != note+"\n"+oldAsset {
		t.Errorf("expected the user note and former asset to stay tracked, got %q", got)
	}
	if got := readFile(t, canonical); got != "edited asset\n" {
		t.Errorf("kept asset = %q", got)
	}
}

func TestSyncUntrackJSON_ListsTrackedThenUntracked(t *testing.T) {
	untrackFixture(t)
	silence(t)

	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"sync", "-t", "claude", "--json"})
	if err := root.Execute(); err != nil {
		t.Fatalf("sync --json: %v", err)
	}
	var result jsonOutput
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	rule := filepath.ToSlash(filepath.Join(".claude", "rules", "r1.md"))
	var tracked bool
	for _, r := range result.Skipped {
		if filepath.ToSlash(r.Path) == rule && r.Action == "tracked" {
			tracked = true
		}
	}
	if !tracked {
		t.Errorf("skipped should list %s as tracked, got %+v", rule, result.Skipped)
	}

	out.Reset()
	root2 := NewRootCmd("test")
	root2.SetOut(&out)
	var warnings bytes.Buffer
	root2.SetErr(&warnings)
	root2.SetArgs([]string{"sync", "-t", "claude", "--json", "--untrack"})
	if err := root2.Execute(); err != nil {
		t.Fatalf("sync --json --untrack: %v", err)
	}
	var result2 jsonOutput
	if err := json.Unmarshal(out.Bytes(), &result2); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	var untracked bool
	for _, r := range result2.Writes {
		if filepath.ToSlash(r.Path) == rule && r.Action == "untracked" {
			untracked = true
		}
	}
	if !strings.Contains(warnings.String(), "other clones") || !strings.Contains(warnings.String(), "next pull") {
		t.Errorf("JSON stderr lacks migration warning: %s", warnings.String())
	}
	if !untracked {
		t.Errorf("writes should list %s as untracked, got %+v", rule, result2.Writes)
	}
}

func TestSyncUntrack_RejectsModesThatDoNotWrite(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	for _, flag := range []string{"--check", "--plan", "--dry-run", "--watch", "--scope=user"} {
		err := runSyncArgs(t, "--untrack", flag)
		if err == nil || !strings.Contains(err.Error(), "--untrack") {
			t.Errorf("--untrack %s: err = %v, want a flag conflict naming --untrack", flag, err)
		}
	}
}

// fakeGitFailingRmCached writes a `git` shim on a fresh PATH entry that
// refuses any `rm --cached` invocation and forwards everything else to
// the real git, so a sync's other git calls (ls-files, status) keep
// working normally.
func fakeGitFailingRmCached(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake git is a sh script")
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	fake := "#!/bin/sh\n" +
		"for a in \"$@\"; do\n" +
		"  if [ \"$a\" = \"--cached\" ]; then echo fake-git: rm --cached refused >&2; exit 1; fi\n" +
		"done\n" +
		"exec \"" + realGit + "\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// When git rm --cached fails, sync --untrack must exit non-zero,
// report the file as still tracked (never falsely as untracked), and
// leave the rest of the sync's writes in place rather than rolling
// them back (#1330 review).
func TestSyncUntrack_FailureReturnsErrorKeepsAccurateReportAndDoesNotRollBack(t *testing.T) {
	dir, _ := untrackFixture(t)
	logBuf := captureLogOut(t)
	entry := filepath.Join(dir, "CLAUDE.md")
	rule := filepath.Join(dir, ".claude", "rules", "r1.md")
	entryBefore := readFile(t, entry)
	ruleBefore := readFile(t, rule)

	bin := fakeGitFailingRmCached(t)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	err := runSyncArgs(t, "--untrack")

	if err == nil {
		t.Fatal("sync --untrack must exit non-zero when git rm --cached fails")
	}
	out := logBuf.String()
	if !strings.Contains(out, "tracked despite being ignored") {
		t.Errorf("the file should still be reported as tracked, got:\n%s", out)
	}
	if strings.Contains(out, "untracked") {
		t.Errorf("nothing should be reported as untracked when the removal failed, got:\n%s", out)
	}
	if got := readFile(t, entry); got != entryBefore {
		t.Errorf("CLAUDE.md must not be rolled back: got %q, want %q", got, entryBefore)
	}
	if got := readFile(t, rule); got != ruleBefore {
		t.Errorf(".claude/rules/r1.md must not be rolled back: got %q, want %q", got, ruleBefore)
	}
}

func TestDoctor_ReportsTrackedIgnored(t *testing.T) {
	untrackFixture(t)
	silence(t)

	var out bytes.Buffer
	root := NewRootCmd("test")
	root.SetOut(&out)
	root.SetArgs([]string{"doctor"})
	_ = root.Execute()

	rule := filepath.ToSlash(filepath.Join(".claude", "rules", "r1.md"))
	if !strings.Contains(out.String(), "Tracked despite ignored") || !strings.Contains(out.String(), "git rm --cached") || !strings.Contains(out.String(), rule) {
		t.Errorf("doctor should report the tracked-and-ignored file, got:\n%s", out.String())
	}
}

func TestSyncUntrack_QuietStillWarnsOtherClones(t *testing.T) {
	untrackFixture(t)
	warnings := captureStderr(t, func() {
		if err := runSyncArgs(t, "--untrack", "--quiet"); err != nil {
			t.Fatal(err)
		}
	})
	for _, want := range []string{"other clones", "next pull", "install-hook --post-checkout", "agnostic-ai sync"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("quiet migration warning misses %s: %s", want, warnings)
		}
	}
}

func TestGitTrackedAndIgnored_MatchesExactPaths(t *testing.T) {
	dir, gitc := gitRepo(t)
	for _, p := range []string{"out/a.md", "other/b.md", "skills/s/SKILL.md", "skills/s/notes.md", "a[X]b.txt", "aXb.txt", "sub/out/c.md"} {
		writeFile(t, filepath.Join(dir, p), "x\n")
	}
	gitc("add", "-A")
	gitc("commit", "-q", "-m", "base")
	writeFile(t, filepath.Join(dir, ".gitignore"), "out/\nother/\nskills/\na*b.txt\n")

	got := gitTrackedAndIgnored(dir, []string{"./out/a.md", "skills/s/", "skills/s/SKILL.md", "a[X]b.txt", "missing.md", "../outside.md"})
	want := []string{"a[X]b.txt", "out/a.md", "skills/s/SKILL.md"}
	if !slices.Equal(got, want) {
		t.Errorf("gitTrackedAndIgnored = %v, want %v", got, want)
	}

	got = gitTrackedAndIgnored(filepath.Join(dir, "sub"), []string{"out/c.md"})
	if want := []string{"out/c.md"}; !slices.Equal(got, want) {
		t.Errorf("from a subdirectory root = %v, want %v", got, want)
	}
}

func TestGitTrackedAndIgnored_MatchesAnOutputNamedInDecomposedUnicode(t *testing.T) {
	dir, gitc := gitRepo(t)
	decomposed := "out/café.md"
	writeFile(t, filepath.Join(dir, decomposed), "x\n")
	gitc("add", "-A")
	gitc("commit", "-q", "-m", "base")
	writeFile(t, filepath.Join(dir, ".gitignore"), "out/\n")

	if got := gitTrackedAndIgnored(dir, []string{decomposed}); len(got) != 1 {
		t.Errorf("gitTrackedAndIgnored = %q, want the one output", got)
	}
}
