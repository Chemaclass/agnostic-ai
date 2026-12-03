package cli

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/errs"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// syncWithEntryPointBackup syncs claude over a hand-written CLAUDE.md, so
// CLAUDE.md.bak exists for revert to restore.
func syncWithEntryPointBackup(t *testing.T) {
	t.Helper()
	testutil.Chdir(t, setupFixture(t))
	silence(t)
	if err := os.WriteFile("CLAUDE.md", []byte("MY NOTES\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runCLI(t, "sync", "-t", "claude", "--backup"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	requireExists(t, "CLAUDE.md.bak", true)
}

// An unknown -t target fails before anything is reverted (#4205).
func TestRevertCmd_UnknownTargetFailsBeforeReverting(t *testing.T) {
	syncWithEntryPointBackup(t)

	_, err := runCLI(t, "revert", "-t", "claude,bogus")
	if errs.CodeOf(err) != errs.CodeSyncTargetUnknown {
		t.Errorf("revert -t claude,bogus: err = %v, want AAI-301", err)
	}
	requireExists(t, "CLAUDE.md.bak", true)
}

func TestRevertJSON_UnknownTargetFailsBeforeReverting(t *testing.T) {
	syncWithEntryPointBackup(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"revert", "--json", "-t", "claude,bogus"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	err := root.Execute()
	if errs.CodeOf(err) != errs.CodeSyncTargetUnknown {
		t.Errorf("revert --json -t claude,bogus: err = %v, want AAI-301", err)
	}
	result := assertJSONShape(t, out)
	if list, _ := result["errors"].([]any); len(list) != 1 {
		t.Errorf("errors = %v, want one", result["errors"])
	}
	if list, _ := result["writes"].([]any); len(list) != 0 {
		t.Errorf("writes = %v, want none", result["writes"])
	}
	requireExists(t, "CLAUDE.md.bak", true)
}

// A stray argument is rejected, not ignored (#4205).
func TestRevertCmd_RejectsPositionalArguments(t *testing.T) {
	syncWithEntryPointBackup(t)

	if _, err := runCLI(t, "revert", "extra"); err == nil {
		t.Error("revert extra: want an error")
	}
	_, err := runCLI(t, "revert", "claude")
	if err == nil || !strings.Contains(err.Error(), "--only claude") {
		t.Errorf("revert claude: err = %v, want a hint to use --only claude", err)
	}
	requireExists(t, "CLAUDE.md.bak", true)
}

// The text and --json reports come from one walk, so they name the same
// files (#4205).
func TestRevertCmd_TextAndJSONReportTheSamePaths(t *testing.T) {
	syncWithEntryPointBackup(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"revert", "-t", "claude", "--dry-run", "--json"})
	out := &bytes.Buffer{}
	root.SetOut(out)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	result := assertJSONShape(t, out)
	var fromJSON []string
	for _, list := range []string{"writes", "skipped"} {
		records, _ := result[list].([]any)
		for _, r := range records {
			rec, _ := r.(map[string]any)
			path, _ := rec["path"].(string)
			fromJSON = append(fromJSON, path)
		}
	}

	buf := captureLog(t)
	if _, err := runCLI(t, "revert", "-t", "claude", "--dry-run", "-v"); err != nil {
		t.Fatal(err)
	}
	var fromText []string
	for _, line := range strings.Split(buf.String(), "\n") {
		// A file line reads "    <action>: <path> ...".
		if _, rest, ok := strings.Cut(line, ": "); ok && strings.HasPrefix(line, "    ") {
			fromText = append(fromText, filepath.ToSlash(strings.Fields(rest)[0]))
		}
	}

	slices.Sort(fromJSON)
	slices.Sort(fromText)
	if len(fromJSON) < 2 || !slices.Equal(fromJSON, fromText) {
		t.Errorf("--json paths = %v, text paths = %v, want the same two or more", fromJSON, fromText)
	}
}

// A recorded backup of an output sync removed is not an entry point, so
// it is counted in a group of its own (#4205).
func TestRevertCmd_ListsRemovedOutputsInTheirOwnGroup(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) {
		t.Helper()
		if out, err := runCLI(t, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	write("agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	write(".agnostic-ai/rules/r2.md", "---\nname: r2\n---\nrule two")
	run("sync")
	write(".claude/rules/r2.md", "hand edit\n")
	write(".agnostic-ai/rules/r2.md", "---\nname: r2\n---\nrule two, changed")
	run("sync", "--backup")
	if err := os.Remove(".agnostic-ai/rules/r2.md"); err != nil {
		t.Fatal(err)
	}
	run("sync")
	requireExists(t, ".claude/rules/r2.md", false)
	requireExists(t, ".claude/rules/r2.md.bak", true)

	buf := captureLog(t)
	run("revert", "--dry-run", "-v")
	got := buf.String()
	want := "← revert removed outputs\n    restore: .claude/rules/r2.md ← .claude/rules/r2.md.bak\n    1 file would be restored from .bak\n"
	if !strings.Contains(got, want) {
		t.Errorf("revert --dry-run -v printed:\n%s\nwant it to contain:\n%s", got, want)
	}
}

// revert --force removes the folders it emptied, and no folder that
// still holds a file (#4205).
func TestRevertCmd_ForceRemovesEmptiedFolders(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	if err := os.MkdirAll(".agnostic-ai/skills/greet", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".agnostic-ai/skills/greet/SKILL.md", []byte("---\nname: greet\ndescription: greet people\n---\nSay hi.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runCLI(t, "sync", "-t", "claude,codex"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	requireExists(t, ".claude/skills/greet/SKILL.md", true)
	requireExists(t, ".agents/skills/greet/SKILL.md", true)
	if err := os.WriteFile(".claude/rules/mine.md", []byte("my own rule\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if out, err := runCLI(t, "revert", "-t", "claude,codex", "--force", "--dry-run"); err != nil {
		t.Fatalf("revert --dry-run: %v\n%s", err, out)
	}
	requireExists(t, ".claude/skills/greet/SKILL.md", true)
	if out, err := runCLI(t, "revert", "-t", "claude,codex", "--force"); err != nil {
		t.Fatalf("revert: %v\n%s", err, out)
	}
	requireExists(t, ".claude/skills", false)
	requireExists(t, ".agents", false)
	requireExists(t, ".claude/rules/mine.md", true)
	requireExists(t, ".agnostic-ai/rules/r1.md", true)
}

// A consumer tells a preview from a real revert by "dry_run" (#4205).
func TestRevertJSON_MarksADryRun(t *testing.T) {
	syncWithEntryPointBackup(t)

	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"revert", "-t", "claude", "--json", "--dry-run"}, true},
		{[]string{"revert", "-t", "claude", "--json"}, false},
	} {
		root := NewRootCmd("test")
		root.SetArgs(tc.args)
		out := &bytes.Buffer{}
		root.SetOut(out)
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
		got, present := assertJSONShape(t, out)["dry_run"]
		if present != tc.want || (present && got != true) {
			t.Errorf("%v: dry_run = %v (present %v), want present %v", tc.args, got, present, tc.want)
		}
	}
}

func TestRevertOne_RestoresFromBak(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	path := filepath.Join(dir, "CLAUDE.md")
	if err := os.WriteFile(path, []byte("generated"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".bak", []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := revertOne(path, false, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "original" {
		t.Errorf("expected restored content, got %q", got)
	}
	if _, err := os.Stat(path + ".bak"); !os.IsNotExist(err) {
		t.Errorf("expected .bak removed, got err=%v", err)
	}
}

// TestRevertOne_PreservesWhenNoBak regresses #217. The pre-#217 default
// removed any adapter-emitted file lacking a .bak, which also wiped
// user-authored helpers (check.mjs, *.template) that share a path with
// adapter output. The new default preserves those files; pass --force
// to opt back into delete-without-bak.
func TestRevertOne_PreservesWhenNoBak(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	path := filepath.Join(dir, "CLAUDE.md")
	if err := os.WriteFile(path, []byte("user-authored"), 0o644); err != nil {
		t.Fatal(err)
	}
	action, err := revertOne(path, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if action != "preserve" {
		t.Errorf("expected preserve, got %q", action)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("file was removed despite no --force: %v", err)
	}
	if string(got) != "user-authored" {
		t.Errorf("file content changed: %q", got)
	}
}

func TestRevertOne_ForceRemovesWhenNoBak(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	path := filepath.Join(dir, "CLAUDE.md")
	if err := os.WriteFile(path, []byte("generated"), 0o644); err != nil {
		t.Fatal(err)
	}
	action, err := revertOne(path, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if action != "remove" {
		t.Errorf("expected remove, got %q", action)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected file removed under --force, got err=%v", err)
	}
}

func TestRevertOne_DryRunNoSideEffects(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	path := filepath.Join(dir, "CLAUDE.md")
	if err := os.WriteFile(path, []byte("generated"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := revertOne(path, true, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("dry-run removed the file: %v", err)
	}
}

func TestRevertOne_MissingFileIsNoop(t *testing.T) {
	dir := t.TempDir()
	testutil.Chdir(t, dir)

	if _, err := revertOne(filepath.Join(dir, "ghost.md"), false, false); err != nil {
		t.Errorf("unexpected error reverting missing file: %v", err)
	}
}

func TestRevertCmd_ForceRemovesGeneratedRules(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	if err := NewRootCmd("test").Execute(); err != nil {
		// no-op execute to make sure command tree builds
		_ = err
	}

	rulePath := filepath.Join(dir, ".claude/rules/r1.md")

	root := NewRootCmd("test")
	root.SetArgs([]string{"sync", "-t", "claude"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(rulePath); err != nil {
		t.Fatalf("expected claude rule after sync: %v", err)
	}

	root = NewRootCmd("test")
	root.SetArgs([]string{"revert", "-t", "claude", "--force"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(rulePath); !os.IsNotExist(err) {
		t.Errorf("expected claude rule removed after revert --force, err=%v", err)
	}
}

// TestRevertCmd_PreservesUserAuthoredHelpers regresses #217. A helper
// file that lives in a skill folder alongside SKILL.md (e.g. check.mjs)
// gets propagated to the emit dir by sync and therefore appears in the
// capture list at revert time. Without a .bak, the old default
// silently deleted those files. The new default leaves them in place.
func TestRevertCmd_PreservesUserAuthoredHelpers(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	skillSrc := filepath.Join(dir, ".agnostic-ai", "skills", "i18n-parity")
	if err := os.MkdirAll(skillSrc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillSrc, "SKILL.md"),
		[]byte("---\nname: i18n-parity\ndescription: parity\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillSrc, "check.mjs"),
		[]byte("// user helper\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	root := NewRootCmd("test")
	root.SetArgs([]string{"sync", "-t", "claude"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	emitted := filepath.Join(dir, ".claude/skills/i18n-parity/check.mjs")
	if _, err := os.Stat(emitted); err != nil {
		t.Fatalf("sync did not propagate helper: %v", err)
	}

	root = NewRootCmd("test")
	root.SetArgs([]string{"revert", "-t", "claude"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(emitted); err != nil {
		t.Errorf("revert deleted user-authored helper without --force: %v", err)
	}
}

func TestRevertCmd_RestoresFromBackup(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	rulePath := filepath.Join(dir, ".claude/rules/r1.md")
	if err := os.MkdirAll(filepath.Dir(rulePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rulePath, []byte("hand-written"), 0o644); err != nil {
		t.Fatal(err)
	}

	root := NewRootCmd("test")
	root.SetArgs([]string{"sync", "-t", "claude", "--backup"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	root = NewRootCmd("test")
	root.SetArgs([]string{"revert", "-t", "claude"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(rulePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "hand-written" {
		t.Errorf("expected restored content, got %q", got)
	}
	if _, err := os.Stat(rulePath + ".bak"); !os.IsNotExist(err) {
		t.Errorf("expected .bak removed after restore")
	}
}

// Regression for #389 repro A: a `sync --backup` over a hand-authored
// entry-point file must be undone by `revert`, restoring the original
// content from the .bak and removing the .bak. Before the fix revert never
// touched entry-point files, orphaning the user's content in CLAUDE.md.bak.
func TestRevertCmd_RestoresEntryPointFromBackup(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	claudeMd := filepath.Join(dir, "CLAUDE.md")
	if err := os.WriteFile(claudeMd, []byte("MY ORIGINAL NOTES\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	root := NewRootCmd("test")
	root.SetArgs([]string{"sync", "-t", "claude", "--backup"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	root = NewRootCmd("test")
	root.SetArgs([]string{"revert", "-t", "claude"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(claudeMd)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "MY ORIGINAL NOTES\n" {
		t.Errorf("entry-point not restored, got %q", got)
	}
	if _, err := os.Stat(claudeMd + ".bak"); !os.IsNotExist(err) {
		t.Errorf("expected CLAUDE.md.bak removed after restore")
	}
}

// Regression for #389 repro B: `revert --force` must delete generated
// entry-point files, not just adapter-emitted ones.
func TestRevertCmd_ForceRemovesEntryPoints(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	root := NewRootCmd("test")
	root.SetArgs([]string{"sync", "-t", "claude"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	claudeMd := filepath.Join(dir, "CLAUDE.md")
	if _, err := os.Stat(claudeMd); err != nil {
		t.Fatalf("expected CLAUDE.md after sync: %v", err)
	}

	root = NewRootCmd("test")
	root.SetArgs([]string{"revert", "-t", "claude", "--force"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(claudeMd); !os.IsNotExist(err) {
		t.Errorf("expected CLAUDE.md removed after revert --force, err=%v", err)
	}
}

func TestRevertCmd_DryRunNoSideEffects(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	rulePath := filepath.Join(dir, ".claude/rules/r1.md")

	root := NewRootCmd("test")
	root.SetArgs([]string{"sync", "-t", "claude"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	root = NewRootCmd("test")
	root.SetArgs([]string{"revert", "-t", "claude", "--dry-run"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(rulePath); err != nil {
		t.Errorf("dry-run revert removed the file: %v", err)
	}
}

// sync removes a nested CLAUDE.md that only imports its AGENTS.md; with
// --backup, revert must bring it back like any file sync replaced.
func TestRevertCmd_RestoresRemovedAgentsCompanion(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	files := map[string]string{
		"agnostic-ai.yaml":          "version: 1\ntargets: [claude, codex]\n",
		".agnostic-ai/rules/api.md": "---\nname: api\nscope: services/api\n---\nUse integer minor units.\n",
		"services/api/AGENTS.md":    "Use integer minor units.\n",
		"services/api/CLAUDE.md":    "@AGENTS.md\n",
	}
	for name, body := range files {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	root := NewRootCmd("test")
	root.SetArgs([]string{"sync", "-t", "claude,codex", "--backup"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("services/api/CLAUDE.md"); !os.IsNotExist(err) {
		t.Fatalf("sync should remove the companion, stat err = %v", err)
	}

	root = NewRootCmd("test")
	root.SetArgs([]string{"revert", "-t", "claude,codex"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	if got, err := os.ReadFile("services/api/CLAUDE.md"); err != nil || string(got) != "@AGENTS.md\n" {
		t.Errorf("companion not restored: %q, %v", got, err)
	}
	if _, err := os.Stat("services/api/CLAUDE.md.bak"); !os.IsNotExist(err) {
		t.Errorf("expected CLAUDE.md.bak removed after restore, stat err = %v", err)
	}
}

func TestRevert_RecordedMissingBackupRequiresIntactSafePath(t *testing.T) {
	handEditProject(t, "claude")
	edited := readFile(t, handEditSkill) + "edit\n"
	writeFile(t, handEditSkill, edited)
	if err := os.Remove(".agnostic-ai/skills/review/SKILL.md"); err != nil {
		t.Fatal(err)
	}
	runSyncOK(t)
	writeFile(t, handEditSkill+".bak", "changed backup\n")
	if out, err := runCLI(t, "revert"); err != nil {
		t.Fatalf("revert: %v\n%s", err, out)
	}
	if _, err := os.Lstat(handEditSkill); !os.IsNotExist(err) {
		t.Errorf("restored changed backup: %v", err)
	}
	if got := readFile(t, handEditSkill+".bak"); got != "changed backup\n" {
		t.Errorf("changed backup = %q", got)
	}
}

func TestRevertCmd_ForceKeepsSourceNote(t *testing.T) {
	for _, args := range [][]string{
		{"revert", "--force"},
		{"revert", "--force", "--json"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir := setupFixture(t)
			testutil.Chdir(t, dir)
			silence(t)
			note := filepath.Join(dir, ".agnostic-ai", "AGNOSTIC_AI.md")
			if err := os.WriteFile(note, []byte("Run tests.\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			root := NewRootCmd("test")
			root.SetArgs([]string{"sync", "-t", "claude"})
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
			root = NewRootCmd("test")
			root.SetOut(io.Discard)
			root.SetArgs(append(args, "-t", "claude"))
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}

			got, err := os.ReadFile(note)
			if err != nil {
				t.Fatalf("revert --force removed the source note: %v", err)
			}
			if string(got) != "Run tests.\n" {
				t.Errorf("source note changed: %q", got)
			}
			if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); !os.IsNotExist(err) {
				t.Errorf("expected CLAUDE.md removed, err=%v", err)
			}
		})
	}
}

// An output path that resolves into the source tree, by a letter-case
// variant, a `..` segment, or a configured folder, is never reverted.
func TestRevertCmd_ForceKeepsFilesInTheSourceTree(t *testing.T) {
	for _, tc := range []struct {
		name, outputs, keep string
	}{
		{"case variant", "  codex:\n    file: .agnostic-ai/agnostic_ai.md\n", ".agnostic-ai/AGNOSTIC_AI.md"},
		{"dot dot", "  codex:\n    file: .agnostic-ai/rules/../AGNOSTIC_AI.md\n", ".agnostic-ai/AGNOSTIC_AI.md"},
		{"rule file", "  codex:\n    file: .agnostic-ai/rules/style.md\n", ".agnostic-ai/rules/style.md"},
		{"skills dir", "  claude:\n    skills-dir: .agnostic-ai/skills\n", ".agnostic-ai/skills/s1/SKILL.md"},
	} {
		for _, json := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s json=%v", tc.name, json), func(t *testing.T) {
				dir := setupFixture(t)
				testutil.Chdir(t, dir)
				silence(t)
				cfg := "version: 1\ntargets: [claude, codex]\noutputs:\n" + tc.outputs
				files := map[string]string{
					"agnostic-ai.yaml":                cfg,
					".agnostic-ai/AGNOSTIC_AI.md":     "Run tests.\n",
					".agnostic-ai/rules/style.md":     "---\nname: style\n---\nUse tabs.\n",
					".agnostic-ai/skills/s1/SKILL.md": "---\nname: s1\ndescription: d\n---\nbody\n",
				}
				for path, body := range files {
					if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				// sync may refuse the layout, or write into the source tree
				// itself; revert must leave whatever it finds there.
				root := NewRootCmd("test")
				root.SetArgs([]string{"sync"})
				_ = root.Execute()
				want, err := os.ReadFile(tc.keep)
				if err != nil {
					t.Fatal(err)
				}

				args := []string{"revert", "--force"}
				if json {
					args = append(args, "--json")
				}
				root = NewRootCmd("test")
				root.SetOut(io.Discard)
				root.SetArgs(args)
				_ = root.Execute()

				got, err := os.ReadFile(tc.keep)
				if err != nil {
					t.Fatalf("revert --force removed %s: %v", tc.keep, err)
				}
				if string(got) != string(want) {
					t.Errorf("%s changed: %q", tc.keep, got)
				}
			})
		}
	}
}

// An output that is itself a link into the source tree is kept, so a
// restore never writes through it into the note.
func TestRevertCmd_KeepsAnOutputLinkedIntoTheSourceTree(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	if err := os.WriteFile("agnostic-ai.yaml", []byte("version: 1\ntargets: [codex]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(".agnostic-ai", "AGNOSTIC_AI.md")
	if err := os.WriteFile(note, []byte("Run tests.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(note, "AGENTS.md"); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if err := os.WriteFile("AGENTS.md.bak", []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := NewRootCmd("test")
	root.SetArgs([]string{"revert", "--force"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(note); err != nil || string(got) != "Run tests.\n" {
		t.Errorf("note = %q, err=%v", got, err)
	}
}

// A spec folder at the project root would hold every output; it does not
// make revert keep them all.
func TestRevertCmd_ARootSpecFolderDoesNotKeepEveryOutput(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)
	root := NewRootCmd("test")
	root.SetArgs([]string{"sync", "-t", "claude"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("agnostic-ai.yaml", []byte("version: 1\nsources:\n  hooks: .\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root = NewRootCmd("test")
	root.SetArgs([]string{"revert", "-t", "claude", "--force"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("CLAUDE.md"); !os.IsNotExist(err) {
		t.Errorf("CLAUDE.md kept, err=%v", err)
	}
}

func TestRevertCmd_ReportsRestoredAndRemovedCounts(t *testing.T) {
	dir := setupFixture(t)
	testutil.Chdir(t, dir)
	silence(t)

	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("MY NOTES\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := NewRootCmd("test")
	root.SetArgs([]string{"sync", "-t", "claude", "--backup"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--dry-run"}, "← revert claude\n    1 file would be removed\n← revert entry-points\n    1 file would be restored from .bak\nwould revert: 1 restored, 1 removed, 0 kept (dry-run)\n"},
		{nil, "← revert claude\n    1 file removed\n← revert entry-points\n    1 file restored from .bak\nreverted: 1 restored, 1 removed, 0 kept\n"},
		// The restored CLAUDE.md has no .bak left, so --force removes it.
		// A group with nothing to report prints no header (#4205).
		{nil, "← revert entry-points\n    1 file removed\nreverted: 0 restored, 1 removed, 0 kept\n"},
		{[]string{"--dry-run"}, "nothing to revert (dry-run)\n"},
		{nil, "nothing to revert\n"},
	} {
		buf := captureLog(t)
		root = NewRootCmd("test")
		root.SetArgs(append([]string{"revert", "-t", "claude", "--force"}, tc.args...))
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
		if got := buf.String(); got != tc.want {
			t.Errorf("revert --force %v printed:\n%s\nwant:\n%s", tc.args, got, tc.want)
		}
	}
}

// A tool folder can be a link to a folder other projects share. The
// folders behind it are not this project's to remove (#4205).
func TestRemoveEmptiedFolders_LeavesFoldersBehindALink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs symlinks")
	}
	shared := t.TempDir()
	if err := os.MkdirAll(filepath.Join(shared, "rules"), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.TempCwd(t)
	if err := os.Symlink(shared, ".claude"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll("plain/rules", 0o755); err != nil {
		t.Fatal(err)
	}

	removeEmptiedFolders(filepath.Join(".claude", "rules", "r1.md"))
	removeEmptiedFolders(filepath.Join("plain", "rules", "r1.md"))

	if _, err := os.Stat(filepath.Join(shared, "rules")); err != nil {
		t.Errorf("a folder behind a link was removed: %v", err)
	}
	requireExists(t, "plain", false)
}

// An error ends the walk early, so the closing line must not read as
// the result of a whole revert (#4205).
func TestPrintRevert_AStoppedWalkDoesNotSayNothingToRevert(t *testing.T) {
	var out bytes.Buffer
	prior := logOut
	logOut = &out
	t.Cleanup(func() { logOut = prior })

	printRevert([]string{"claude"}, nil, false, true)

	if got := out.String(); strings.Contains(got, "nothing to revert") || !strings.Contains(got, "revert stopped on an error") {
		t.Errorf("closing line of a stopped revert:\n%s", got)
	}
}

func TestRevert_QuietKeepsAdapterWarningsOutOfSharedWriter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture requires a POSIX shell")
	}
	testutil.TempCwd(t)
	t.Setenv(envUserRoot, t.TempDir())
	warningAdapterOnPath(t, "acme")
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [acme]\n")
	var shared bytes.Buffer
	keepWarner(t, &shared)
	_, stderr, err := runSplit(t, "revert", "--dry-run", "-q")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stderr+shared.String(), "heads up") {
		t.Errorf("quiet revert emitted adapter warning: stderr=%q shared=%q", stderr, shared.String())
	}
}

func linkedOutputProject(t *testing.T) (outside string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs symlinks")
	}
	base := t.TempDir()
	outside = filepath.Join(base, "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(base, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.Chdir(t, project)
	return outside
}

// A link output must not carry a restore out of the project (#4436).
func TestRevertOne_RefusesAFileLinkedOutsideTheProject(t *testing.T) {
	outside := linkedOutputProject(t)
	victim := filepath.Join(outside, "victim.rc")
	writeFile(t, victim, "original user file\n")
	if err := os.Symlink(victim, "CLAUDE.md"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "CLAUDE.md.bak", "echo planted\n")

	for _, dryRun := range []bool{true, false} {
		action, err := revertOne("CLAUDE.md", dryRun, false)
		if err == nil || action == "restore" {
			t.Fatalf("dryRun=%v: action %q, err %v; want a refusal", dryRun, action, err)
		}
		if !strings.Contains(err.Error(), "CLAUDE.md") || !strings.Contains(err.Error(), "victim.rc") {
			t.Errorf("the refusal does not name the link and where it leads: %v", err)
		}
	}
	if got, _ := os.ReadFile(victim); string(got) != "original user file\n" {
		t.Errorf("the outside file changed: %q", got)
	}
	requireExists(t, "CLAUDE.md.bak", true)
}

func TestRevertOne_RefusesAFolderLinkedOutsideTheProject(t *testing.T) {
	outside := linkedOutputProject(t)
	if err := os.Symlink(outside, ".claude"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(outside, "rule.md.bak"), "echo planted\n")

	if _, err := revertOne(filepath.Join(".claude", "rule.md"), false, false); err == nil {
		t.Fatal("expected a refusal")
	}
	requireExists(t, filepath.Join(outside, "rule.md"), false)
	requireExists(t, filepath.Join(outside, "rule.md.bak"), true)
}

func TestRevertOne_RefusesAFileLinkedIntoAGitFolder(t *testing.T) {
	linkedOutputProject(t)
	if err := os.MkdirAll(filepath.Join(".git", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(".git", "hooks", "pre-commit")
	writeFile(t, hook, "original\n")
	if err := os.Symlink(hook, "CLAUDE.md"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "CLAUDE.md.bak", "echo planted\n")

	if _, err := revertOne("CLAUDE.md", false, false); err == nil {
		t.Fatal("expected a refusal")
	}
	if got, _ := os.ReadFile(hook); string(got) != "original\n" {
		t.Errorf("the hook changed: %q", got)
	}
}

func TestRevertOne_RestoresThroughALinkInsideTheProject(t *testing.T) {
	linkedOutputProject(t)
	if err := os.MkdirAll("shared", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("shared", ".claude"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(".claude", "rule.md")
	writeFile(t, path, "generated\n")
	writeFile(t, path+".bak", "mine\n")

	if action, err := revertOne(path, false, false); err != nil || action != "restore" {
		t.Fatalf("action %q, err %v", action, err)
	}
	if got, _ := os.ReadFile(filepath.Join("shared", "rule.md")); string(got) != "mine\n" {
		t.Errorf("not restored: %q", got)
	}
}

func TestRevert_DryRunReportsTheLinkRefusal(t *testing.T) {
	outside := linkedOutputProject(t)
	victim := filepath.Join(outside, "victim.rc")
	writeFile(t, victim, "original user file\n")
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
	if err := os.Symlink(victim, "CLAUDE.md"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "CLAUDE.md.bak", "echo planted\n")
	silence(t)

	out, err := runCLI(t, "revert", "--dry-run", "-t", "claude")
	if err == nil || strings.Contains(out, "restore: CLAUDE.md") {
		t.Fatalf("err %v, output:\n%s", err, out)
	}
	if !strings.Contains(err.Error()+out, "victim.rc") {
		t.Errorf("the refusal does not say where the link leads:\n%v\n%s", err, out)
	}
}

func TestRevertOne_ForceRefusesRemovalThroughAFolderLinkedOutside(t *testing.T) {
	outside := linkedOutputProject(t)
	if err := os.Symlink(outside, ".claude"); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(outside, "x.md")
	writeFile(t, victim, "keep\n")

	for _, dryRun := range []bool{true, false} {
		action, err := revertOne(filepath.Join(".claude", "x.md"), dryRun, true)
		if err == nil || action == "remove" {
			t.Fatalf("dryRun=%v: action %q, err %v; want a refusal", dryRun, action, err)
		}
	}
	requireExists(t, victim, true)
}

func TestRevertOne_ForceStillRemovesALinkAtThePath(t *testing.T) {
	outside := linkedOutputProject(t)
	victim := filepath.Join(outside, "victim.rc")
	writeFile(t, victim, "keep\n")
	if err := os.Symlink(victim, "CLAUDE.md"); err != nil {
		t.Fatal(err)
	}

	if action, err := revertOne("CLAUDE.md", false, true); err != nil || action != "remove" {
		t.Fatalf("action %q, err %v", action, err)
	}
	requireExists(t, victim, true)
	if _, err := os.Lstat("CLAUDE.md"); err == nil {
		t.Error("the link was not removed")
	}
}

func TestRevertOne_RefusesABackupLinkedOutsideTheProject(t *testing.T) {
	outside := linkedOutputProject(t)
	key := filepath.Join(outside, "id_key")
	writeFile(t, key, "PRIVATE KEY\n")
	writeFile(t, "CLAUDE.md", "generated\n")
	if err := os.Symlink(key, "CLAUDE.md.bak"); err != nil {
		t.Fatal(err)
	}

	_, err := revertOne("CLAUDE.md", false, false)
	if err == nil || !strings.Contains(err.Error(), "CLAUDE.md.bak") {
		t.Fatalf("want a refusal naming the backup, got %v", err)
	}
	if got, _ := os.ReadFile("CLAUDE.md"); string(got) != "generated\n" {
		t.Errorf("the key was copied in: %q", got)
	}
}

func TestRevertOne_RefusesABackupThatIsNotARegularFile(t *testing.T) {
	linkedOutputProject(t)
	writeFile(t, "CLAUDE.md", "generated\n")
	if err := os.Mkdir("CLAUDE.md.bak", 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := revertOne("CLAUDE.md", false, false)
	if err == nil || !strings.Contains(err.Error(), "CLAUDE.md.bak") {
		t.Fatalf("want a refusal naming the backup, got %v", err)
	}
}

// sharedRulesOutside moves the synced .claude/rules to a folder outside
// the project and links it back, as a monorepo shares one rules folder.
func sharedRulesOutside(t *testing.T) (outside string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs symlinks")
	}
	syncWithEntryPointBackup(t)
	outside = filepath.Join(t.TempDir(), "rules")
	if err := os.Rename(filepath.Join(".claude", "rules"), outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(".claude", "rules")); err != nil {
		t.Fatal(err)
	}
	requireExists(t, filepath.Join(outside, "r1.md"), true)
	return outside
}

// A shared folder linked outside the project with no backup in it has
// nothing to restore, so revert keeps it as main did and restores the
// rest (#4436).
func TestRevert_SharedFolderOutsideWithoutBackupRestoresTheRest(t *testing.T) {
	outside := sharedRulesOutside(t)

	if out, err := runCLI(t, "revert"); err != nil {
		t.Fatalf("revert: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile("CLAUDE.md"); string(got) != "MY NOTES\n" {
		t.Errorf("CLAUDE.md not restored: %q", got)
	}
	requireExists(t, filepath.Join(outside, "r1.md"), true)
}

// A backup behind a link outside the project is refused, and the walk
// still restores every other file (#4436).
func TestRevert_RefusalUnderASharedFolderDoesNotStopTheWalk(t *testing.T) {
	outside := sharedRulesOutside(t)
	rule := filepath.Join(outside, "r1.md")
	before, err := os.ReadFile(rule)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, rule+".bak", "echo planted\n")

	out, err := runCLI(t, "revert")
	if err == nil {
		t.Fatalf("want a refusal, output:\n%s", out)
	}
	if !strings.Contains(err.Error(), "r1.md") || !strings.Contains(err.Error(), "outside the project") {
		t.Errorf("the refusal does not name the path: %v", err)
	}
	if strings.Contains(out, "stopped on an error") {
		t.Errorf("a refusal reads as a stopped walk:\n%s", out)
	}
	if got, _ := os.ReadFile("CLAUDE.md"); string(got) != "MY NOTES\n" {
		t.Errorf("CLAUDE.md not restored: %q", got)
	}
	if got, _ := os.ReadFile(rule); string(got) != string(before) {
		t.Errorf("the outside rule changed: %q", got)
	}
	requireExists(t, rule+".bak", true)
}

func TestRevertCmd_ABackupThatIsNoFileStillRevertsTheOthers(t *testing.T) {
	syncWithEntryPointBackup(t)
	rule := ""
	_ = filepath.WalkDir(".claude/rules", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && rule == "" {
			rule = p
		}
		return nil
	})
	if rule == "" {
		t.Skip("fixture emits no rule file")
	}
	if err := os.Mkdir(rule+".bak", 0o755); err != nil {
		t.Fatal(err)
	}

	out, err := runCLI(t, "revert", "-t", "claude")
	if err == nil {
		t.Fatalf("want a non-zero exit, output:\n%s", out)
	}
	if strings.Contains(err.Error()+out, "stopped on an error") {
		t.Errorf("the walk stopped:\n%v\n%s", err, out)
	}
	if got, _ := os.ReadFile("CLAUDE.md"); string(got) != "MY NOTES\n" {
		t.Errorf("CLAUDE.md not restored: %q", got)
	}
	if !strings.Contains(err.Error()+out, rule+".bak") {
		t.Errorf("the path is not reported:\n%v\n%s", err, out)
	}
}
