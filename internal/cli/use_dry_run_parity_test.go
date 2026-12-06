package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/adapters"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// assertDryRunMatchesRealRun runs `use tool --dry-run`, then `use tool`,
// and checks that the project files the plan lists are the files the
// real run changes. It returns the dry run output.
func assertDryRunMatchesRealRun(t *testing.T, dir, tool string) string {
	t.Helper()
	out, err := useOutput(t, "use", tool, "--dry-run")
	if err != nil {
		t.Fatalf("use %s --dry-run: %v\n%s", tool, err, out)
	}
	planned := slices.DeleteFunc(plannedPaths(out), filepath.IsAbs)
	before := useSnapshot(t, dir)
	if real, err := useOutput(t, "use", tool); err != nil {
		t.Fatalf("use %s: %v\n%s", tool, err, real)
	}
	changed := useRunChanges(before, useSnapshot(t, dir))
	if !slices.Equal(planned, changed) {
		t.Errorf("the dry run planned\n  %s\nthe real run changed\n  %s\ndry run output:\n%s",
			strings.Join(planned, "\n  "), strings.Join(changed, "\n  "), out)
	}
	// A backup the plan names is there after the real run.
	for _, path := range planned {
		if strings.Contains(filepath.Base(path), ".bak") {
			if _, err := os.Lstat(filepath.Join(dir, path)); err != nil {
				t.Errorf("the plan names the backup %s, the real run kept none: %v", path, err)
			}
		}
	}
	return out
}

// useSnapshot records each file under root by mode and bytes, and each
// symlink by its target without following it, dangling or not, so a
// link the run makes, changes or removes counts as a change.
func useSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path != root && d != nil && d.IsDir() && errors.Is(err, fs.ErrPermission) {
				return nil
			}
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		// An entry of a folder that lists but does not open cannot be
		// looked at, so its name stands for it.
		unreadable := func(err error) bool {
			if errors.Is(err, fs.ErrPermission) {
				out[rel] = "<unreadable>"
				if d.IsDir() {
					out[rel] = "<dir unreadable>"
				}
				return true
			}
			return false
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if unreadable(err) {
				return nil
			}
			if err != nil {
				return err
			}
			out[rel] = "<link " + filepath.ToSlash(target) + ">"
		case d.IsDir():
			info, err := d.Info()
			if unreadable(err) {
				return nil
			}
			if err != nil {
				return err
			}
			out[rel] = "<dir " + info.Mode().String() + ">"
		default:
			info, err := d.Info()
			if unreadable(err) {
				return nil
			}
			if err != nil {
				return err
			}
			data, err := os.ReadFile(path)
			if errors.Is(err, fs.ErrPermission) {
				out[rel] = fmt.Sprintf("%s\n<unreadable, %d bytes, changed %d>", info.Mode(), info.Size(), info.ModTime().UnixNano())
				return nil
			}
			if err != nil {
				return err
			}
			out[rel] = info.Mode().String() + "\n" + string(data)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return out
}

// An agent imported into an absolute agents folder is synced for the
// other target too, and the plan lists that file (#4188).
func TestUseDryRun_PlansOutputsFromAnAbsoluteSource(t *testing.T) {
	dir, _ := useDryRunProject(t)
	agents := filepath.Join(t.TempDir(), "agents")
	testutil.AllowInUserConfig(t, agents)
	if err := os.MkdirAll(agents, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\ngitignore:\n  enabled: false\nsources:\n  agents: "+filepath.ToSlash(agents)+"\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	if out, err := useOutput(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	writeFile(t, ".claude/agents/rev.md", "---\nname: rev\ndescription: reviews\n---\nReview it.\n")

	out := assertDryRunMatchesRealRun(t, dir, "claude")

	if !strings.Contains(out, "  would create "+filepath.FromSlash(".codex/agents/rev.toml")+"\n") {
		t.Errorf("the plan misses the codex agent the real run writes:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".codex/agents/rev.toml")); err != nil {
		t.Errorf("the real run did not write the codex agent: %v", err)
	}
}

// An import that would replace a spec in an absolute source folder stops
// the dry run where it stops the real run, naming the source's own file,
// and a rule that is new there still passes (#4744).
func TestUseDryRun_StopsOnASpecTheImportReplacesInAnAbsoluteSource(t *testing.T) {
	for name, spec := range map[string]string{"a different spec": "old\n", "no spec": ""} {
		t.Run(name, func(t *testing.T) {
			dir, home := useDryRunProject(t)
			rules := filepath.Join(t.TempDir(), "shared", "rules")
			testutil.AllowInUserConfig(t, rules)
			if err := os.MkdirAll(rules, 0o755); err != nil {
				t.Fatal(err)
			}
			if spec != "" {
				writeFile(t, filepath.Join(rules, "foo.md"), spec)
			}
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\ngitignore:\n  enabled: false\nsources:\n  rules: "+filepath.ToSlash(rules)+"\n")
			writeFile(t, "AGENTS.md", "# Agents\n")
			writeFile(t, ".claude/rules/foo.md", "Rule foo\n")
			if spec == "" {
				assertDryRunMatchesRealRun(t, dir, "claude")
				return
			}
			before := useStateSnapshot(t, dir, home)

			out, err := useOutput(t, "use", "claude", "--dry-run")

			if err == nil {
				t.Fatalf("the dry run passed where the real run stops:\n%s", out)
			}
			assertUnchanged(t, before, useStateSnapshot(t, dir, home))
			if got, _ := os.ReadFile(filepath.Join(rules, "foo.md")); string(got) != spec {
				t.Errorf("the dry run changed the source spec to %q", got)
			}
			if !strings.Contains(err.Error(), filepath.ToSlash(filepath.Join(rules, "foo.md"))+" (from claude)") {
				t.Errorf("the error does not name the source's spec:\n%v", err)
			}
			_, realErr := useOutput(t, "use", "claude")
			// The real run also says it left the target out; the dry run added none.
			if note, ok := errors.AsType[*useRollbackNote](realErr); ok {
				realErr = note.err
			}
			if realErr == nil || realErr.Error() != err.Error() {
				t.Errorf("the dry run error %q differs from the real run's %v", err, realErr)
			}
		})
	}
}

// A spec the tool imported into an absolute source folder before is one
// its next import may replace: the dry run passes as the real run does.
func TestUseDryRun_ReplacesASpecTheToolImportedIntoAnAbsoluteSource(t *testing.T) {
	dir, _ := useDryRunProject(t)
	rules := filepath.Join(t.TempDir(), "shared", "rules")
	testutil.AllowInUserConfig(t, rules)
	if err := os.MkdirAll(rules, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\ngitignore:\n  enabled: false\nsources:\n  rules: "+filepath.ToSlash(rules)+"\n")
	writeFile(t, "AGENTS.md", "# Agents\n")
	writeFile(t, ".claude/rules/foo.md", "Rule foo\n")
	if out, err := useOutput(t, "import", "claude"); err != nil {
		t.Fatalf("import claude: %v\n%s", err, out)
	}
	writeFile(t, ".claude/rules/foo.md", "Rule foo v2\n")

	assertDryRunMatchesRealRun(t, dir, "claude")

	if got, err := os.ReadFile(filepath.Join(rules, "foo.md")); err != nil || !strings.Contains(string(got), "Rule foo v2") {
		t.Errorf("the real run left the source spec as %q, %v", got, err)
	}
}

// A second hand edit, while <file>.bak still holds the first one, is
// kept: the real sync writes neither file, and the plan says so (#4188).
func TestUseDryRun_KeepsAHandEditWhenTheBackupHoldsAnEarlierOne(t *testing.T) {
	dir, _ := useDryRunProject(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\ngitignore:\n  enabled: false\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	if out, err := useOutput(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	generated, err := os.ReadFile("CLAUDE.md")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, "CLAUDE.md", string(generated)+"first edit\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm. Run tests.\n")
	if out, err := useOutput(t, "sync"); err != nil {
		t.Fatalf("second sync: %v\n%s", err, out)
	}
	if _, err := os.Stat("CLAUDE.md.bak"); err != nil {
		t.Fatalf("the second sync kept no backup of the first edit: %v", err)
	}
	now, err := os.ReadFile("CLAUDE.md")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, "CLAUDE.md", string(now)+"second edit\n")

	out := assertDryRunMatchesRealRun(t, dir, "codex")

	if !strings.Contains(out, "  would keep CLAUDE.md as it is: it holds a hand edit, and CLAUDE.md.bak holds an earlier one\n") {
		t.Errorf("the plan does not say the hand edit stays:\n%s", out)
	}
	if strings.Contains(out, "would change CLAUDE.md\n") || strings.Contains(out, "would save the hand edit to CLAUDE.md") {
		t.Errorf("the plan promises a write the real run does not make:\n%s", out)
	}
}

// The lock the real run takes first adds the fixed runtime entries to the
// root .gitignore, even with ignore management off, and the plan lists
// that change (#4188).
func TestUseDryRun_PlansTheGitignoreTheLockWrites(t *testing.T) {
	dir, _ := useDryRunProject(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\ngitignore:\n  enabled: false\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	if out, err := useOutput(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	if err := os.Remove(".gitignore"); err != nil {
		t.Fatal(err)
	}

	out := assertDryRunMatchesRealRun(t, dir, "gemini")

	if !strings.Contains(out, "  would create .gitignore\n") {
		t.Errorf("the plan misses the .gitignore the real run creates:\n%s", out)
	}
}

// A managed block with no end stops the real run before it adds the
// tool, so the dry run says it would fail (#4188).
func TestUseDryRun_FailsOnAManagedBlockWithNoEnd(t *testing.T) {
	dir, home := useDryRunProject(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex]\ngitignore:\n  enabled: false\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	writeFile(t, ".gitignore", gitignoreBlockStart+"\n/AGENTS.md\n")
	before := useStateSnapshot(t, dir, home)

	out, err := useOutput(t, "use", "gemini", "--dry-run")

	if err == nil {
		t.Fatalf("the dry run passed where the real run stops:\n%s", out)
	}
	assertUnchanged(t, before, useStateSnapshot(t, dir, home))
	if _, realErr := useOutput(t, "use", "gemini"); realErr == nil || realErr.Error() != err.Error() {
		t.Errorf("the dry run error %q differs from the real run's %v", err, realErr)
	}
	assertLines(t, out, []string{"dry-run: agnostic-ai use gemini would fail; nothing was written"})
}

// A generated Antigravity entry point at the old .agent/AGENTS.md is
// moved to a backup, numbered when .bak is taken, and the plan names
// the backup the real run picks (#4188).
func TestUseDryRun_PlansTheLegacyAntigravityMove(t *testing.T) {
	dir, _ := useDryRunProject(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [codex, antigravity]\ngitignore:\n  enabled: false\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nUse pnpm.\n")
	if out, err := useOutput(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	writeFile(t, ".agent/AGENTS.md", "<!-- Generated by agnostic-ai. Do not edit this file directly. -->\n\n# Old\n")
	writeFile(t, ".agent/AGENTS.md.bak", "an earlier backup\n")

	out := assertDryRunMatchesRealRun(t, dir, "gemini")

	assertLines(t, out, []string{
		"would add gemini to targets in agnostic-ai.yaml",
		"import plan: no tool config to import",
		"sync plan:",
		"  would move " + filepath.Join(".agent", "AGENTS.md") + " to " + filepath.Join(".agent", "AGENTS.md.bak.1"),
		"  would create GEMINI.md",
		"\U00002713 would sync 3 targets",
		"nothing was written; run agnostic-ai use gemini to write this plan",
	})
	if _, err := os.Stat(filepath.Join(dir, ".agent/AGENTS.md.bak.1")); err != nil {
		t.Errorf("the real run did not make the numbered backup: %v", err)
	}
}

// A tool with no config of its own still has the root AGENTS.md folded
// into AGNOSTIC_AI.md, and the plan lists that write as the import's,
// with no status line from the run it did not make (#4654).
func TestUseDryRun_PlansTheMainFileSeededFromAgentsMD(t *testing.T) {
	cases := []struct{ name, targets, tool string }{
		{name: "tool added", targets: "gemini", tool: "claude"},
		{name: "tool already in use", targets: "claude", tool: "claude"},
		{name: "copilot added", targets: "gemini", tool: "copilot"},
		{name: "gemini already in use", targets: "gemini", tool: "gemini"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, _ := useDryRunProject(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: ["+tc.targets+"]\n")
			writeFile(t, "AGENTS.md", "# Notes\n")

			out := assertDryRunMatchesRealRun(t, dir, tc.tool)

			if !strings.Contains(out, "import plan:\n  would write "+filepath.FromSlash(".agnostic-ai/AGNOSTIC_AI.md")+"\n") {
				t.Errorf("the import plan misses the seeded main file:\n%s", out)
			}
			if strings.Contains(out, "seeded from") {
				t.Errorf("the dry run prints a status line of a run it did not make:\n%s", out)
			}
		})
	}
}

// The fold's warning about a fenced AGNOSTIC_AI.md is what the real run
// prints, so the dry run keeps it while it drops the status lines (#4654).
func TestUseDryRun_KeepsTheFoldWarningOnAFencedMainFile(t *testing.T) {
	dir, _ := useDryRunProject(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [gemini]\n")
	writeFile(t, ".agnostic-ai/AGNOSTIC_AI.md", "# P\n\nshared\n\n::target codex\ncodex only\n::end\n")
	writeFile(t, "AGENTS.md", "# Notes\n\nOther.\n")

	out := assertDryRunMatchesRealRun(t, dir, "claude")

	if !strings.Contains(out, "  ! AGENTS.md differs from what sync renders from the fenced .agnostic-ai/AGNOSTIC_AI.md;") {
		t.Errorf("the dry run drops the warning the real run prints:\n%s", out)
	}
}

// A fold through a linked AGNOSTIC_AI.md writes the file the link leads
// to, and the plan lists that one write once, by the name the import
// plan gives it (#4654).
func TestUseDryRun_ListsAFoldThroughALinkedMainFileOnce(t *testing.T) {
	dir, _ := useDryRunProject(t)
	writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [gemini]\n")
	writeFile(t, "docs/M.md", "# P\n\nOld.\n")
	if err := os.MkdirAll(".agnostic-ai", 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.SymlinkOrSkip(t, filepath.Join("..", "docs", "M.md"), filepath.Join(dir, ".agnostic-ai", "AGNOSTIC_AI.md"))
	writeFile(t, "AGENTS.md", "# P\n\nOld.\n\n## New\n\nMore.\n")

	out, err := useOutput(t, "use", "claude", "--dry-run")
	if err != nil {
		t.Fatalf("use claude --dry-run: %v\n%s", err, out)
	}
	planned := plannedPaths(out)
	before := useSnapshot(t, dir)
	if real, err := useOutput(t, "use", "claude"); err != nil {
		t.Fatalf("use claude: %v\n%s", err, real)
	}
	changed := useRunChanges(before, useSnapshot(t, dir))

	if !slices.Contains(changed, "docs/M.md") || slices.Contains(changed, ".agnostic-ai/AGNOSTIC_AI.md") {
		t.Fatalf("the real run did not write through the link: %v", changed)
	}
	if slices.Contains(planned, "docs/M.md") || !slices.Contains(planned, ".agnostic-ai/AGNOSTIC_AI.md") {
		t.Errorf("the plan does not list the write once, as the import plan names it:\n%s", out)
	}
	if len(planned) != len(changed) {
		t.Errorf("the dry run planned %v, the real run changed %v", planned, changed)
	}
}

// importWarnings returns the warnings out prints before its sync: the
// sync's own, its count of files to commit and the hand edits it saved,
// are left out, as the plan says those in its own lines.
func importWarnings(out string) []string {
	var lines []string
	sync := false
	for _, line := range warningLines(out) {
		text := strings.TrimSpace(line)
		if strings.HasPrefix(text, "!") {
			sync = strings.Contains(text, " to commit:") || strings.Contains(text, "overwrote a hand edit")
		}
		if !sync {
			lines = append(lines, line)
		}
	}
	return lines
}

// The warnings a tool's own import prints in `use` print in its dry run
// too, as many times (#4722).
func TestUseDryRun_PrintsTheImportWarningsOfTheRealRun(t *testing.T) {
	cases := []struct {
		name, tool string
		files      map[string]string
		// edits, when set, are written after a sync of files.
		edits map[string]string
	}{
		{name: "instructions file beside AGENTS.md", tool: "cursor", files: map[string]string{
			"CLAUDE.md": "# C\n\nClaude text.\n", "AGENTS.md": "# A\n\nAgents text.\n"}},
		{name: "a section held twice", tool: "codex", files: map[string]string{
			".agnostic-ai/AGNOSTIC_AI.md": "# P\n\n## A\n\nOne.\n", "AGENTS.md": "# P\n\n## A\n\nTwo.\n"}},
		{name: "a permission rule holding a credential", tool: "claude", files: map[string]string{
			"CLAUDE.md":             "# C\n\nClaude.\n",
			".claude/settings.json": `{"permissions":{"allow":["Bash(curl -H 'Authorization: Bearer abc123def456ghi' https://api.example.com)","Read(src/**)"]}}`}},
		{name: "a local spec the import leaves out", tool: "claude", files: map[string]string{
			".agnostic-ai/AGNOSTIC_AI.md":             "# P\n",
			".agnostic-ai/local/skills/mine/SKILL.md": "---\nname: mine\ndescription: mine\n---\nDo mine.\n"},
			edits: map[string]string{"CLAUDE.md": "# C\n\nClaude own text.\n"}},
		{name: "a local spec after the files left in place", tool: "codex", files: map[string]string{
			"AGENTS.md": "# A\n\nAgents text.\n", "CLAUDE.md": "# C\n\nClaude text.\n",
			".agnostic-ai/local/rules/x.md": "---\ndescription: x rule\n---\nDo x.\n",
			".claude/rules/x.md":            "---\ndescription: x rule\n---\nDo x.\n",
			".claude/notes/x.txt":           "x\n"}},
		{name: "files the import leaves in place", tool: "claude", files: map[string]string{
			"CLAUDE.md": "# C\n\nClaude.\n", ".claude/notes/x.txt": "x\n", ".claude/other.txt": "y\n"}},
		{name: "fenced main file", tool: "codex", files: map[string]string{
			".agnostic-ai/AGNOSTIC_AI.md": "# P\n\nshared\n\n::target codex\ncodex only\n::end\n", "AGENTS.md": "# Notes\n\nOther.\n"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useDryRunProject(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
			for path, text := range tc.files {
				writeFile(t, path, text)
			}
			if tc.edits != nil {
				if out, err := useOutput(t, "sync"); err != nil {
					t.Fatalf("sync: %v\n%s", err, out)
				}
				for path, text := range tc.edits {
					writeFile(t, path, text)
				}
			}

			dry, dryErr := useOutput(t, "use", tc.tool, "--dry-run")
			real, realErr := useOutput(t, "use", tc.tool)

			if (dryErr == nil) != (realErr == nil) {
				t.Fatalf("the dry run error %v differs from the real run's %v\ndry run:\n%s\nreal run:\n%s", dryErr, realErr, dry, real)
			}
			want := importWarnings(real)
			if len(want) == 0 {
				t.Fatalf("the real run printed no warning:\n%s", real)
			}
			for _, line := range strings.Split(dry, "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), "\u2192") {
					t.Errorf("the dry run prints the status line %q of a run it did not make", line)
				}
			}
			if got := importWarnings(dry); !slices.Equal(got, want) {
				t.Errorf("the dry run warns\n  %s\nthe real run warns\n  %s\ndry run:\n%s", strings.Join(got, "\n  "), strings.Join(want, "\n  "), dry)
			}
		})
	}
}

// A generated file that is a link to a file in the project is written
// through the link, and the sync plan names that file once (#4723).
func TestUseDryRun_NamesTheFileAWriteThroughALinkChanges(t *testing.T) {
	cases := []struct{ name, target string }{
		{name: "link to a file the sync also writes", target: filepath.Join("docs", "AGENTS.md")},
		{name: "broken link", target: "nope.md"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, _ := useDryRunProject(t)
			writeFile(t, "agnostic-ai.yaml", "version: 1\ntargets: [claude]\n")
			if tc.target != "nope.md" {
				writeFile(t, tc.target, "# A\n\nAgents text.\n")
			}
			testutil.SymlinkOrSkip(t, tc.target, filepath.Join(dir, "AGENTS.md"))

			out := assertDryRunMatchesRealRun(t, dir, "codex")

			if strings.Contains(out, "would change AGENTS.md\n") || strings.Contains(out, "would create AGENTS.md\n") {
				t.Errorf("the plan names the link the real run leaves as it is:\n%s", out)
			}
		})
	}
}

// The write through a link backs the edit up beside the link, so the plan
// names the file the link leads to and the backup by the link's name.
func TestSyncPlanLines_NamesTheBackupOfAWriteThroughALinkByTheLink(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeFile(t, "docs/AGENTS.md", "# A\n")
	testutil.SymlinkOrSkip(t, filepath.Join("docs", "AGENTS.md"), "AGENTS.md")
	reports := []driftReport{{Target: "codex", Edited: []adapters.CapturedFile{{Path: "AGENTS.md", Content: "# B\n"}}}}

	kept := syncPlanLines(reports, func(string, string) (string, bool) { return "", true })
	saved := syncPlanLines(reports, func(path, _ string) (string, bool) { return path + ".bak", false })

	native := filepath.FromSlash("docs/AGENTS.md")
	if want := []string{"keep " + native + " as it is: it holds a hand edit, and AGENTS.md.bak holds an earlier one"}; !slices.Equal(kept, want) {
		t.Errorf("kept plan = %q, want %q", kept, want)
	}
	if want := []string{"change " + native, "save the hand edit to " + native + " as AGENTS.md.bak"}; !slices.Equal(saved, want) {
		t.Errorf("saved plan = %q, want %q", saved, want)
	}
}

// Writes through links are named by the file the write changes, found
// as the write finds it, and listed once.
func TestSyncPlanLines_ListsEachFileAWriteThroughALinkChangesOnce(t *testing.T) {
	never := func(string, string) (string, bool) { return "", false }
	cases := []struct {
		name  string
		setup func(t *testing.T)
		files []string
		want  []string
	}{
		{name: "a link with .. under a linked folder", setup: func(t *testing.T) {
			t.Helper()
			writeFile(t, "a/b/cfg/x.md", "x\n")
			testutil.SymlinkOrSkip(t, filepath.Join("a", "b", "cfg"), "cfg")
			testutil.SymlinkOrSkip(t, filepath.Join("..", "AGENTS.md"), filepath.Join("a", "b", "cfg", "CLAUDE.md"))
		}, files: []string{"cfg/CLAUDE.md"}, want: []string{"create " + filepath.FromSlash("a/b/AGENTS.md")}},
		{name: "a link and a plain file under a linked folder", setup: func(t *testing.T) {
			t.Helper()
			writeFile(t, "shared/docs/AGENTS.md", "x\n")
			testutil.SymlinkOrSkip(t, filepath.Join("shared", "docs"), "docs")
			testutil.SymlinkOrSkip(t, filepath.Join("docs", "AGENTS.md"), "AGENTS.md")
		}, files: []string{"AGENTS.md", "docs/AGENTS.md"}, want: []string{"change " + filepath.FromSlash("docs/AGENTS.md")}},
		{name: "a chain of links to nothing", setup: func(t *testing.T) {
			t.Helper()
			testutil.SymlinkOrSkip(t, "middle.md", "AGENTS.md")
			testutil.SymlinkOrSkip(t, "end.md", "middle.md")
		}, files: []string{"AGENTS.md"}, want: []string{"create end.md"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			tc.setup(t)
			var r driftReport
			for _, path := range tc.files {
				f := adapters.CapturedFile{Path: filepath.FromSlash(path), Content: "new\n"}
				if _, err := os.Stat(path); err == nil {
					r.Stale = append(r.Stale, f)
				} else {
					r.Missing = append(r.Missing, f)
				}
			}
			if got := syncPlanLines([]driftReport{r}, never); !slices.Equal(got, tc.want) {
				t.Errorf("plan = %q, want %q", got, tc.want)
			}
		})
	}
}

// A file two writes reach is kept as it is only when each write keeps it.
func TestSyncPlanLines_KeepsAFileOnlyWhenEveryWriteKeepsIt(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "docs/AGENTS.md", "# A\n")
	testutil.SymlinkOrSkip(t, filepath.Join("docs", "AGENTS.md"), "AGENTS.md")
	reports := []driftReport{{Target: "codex", Edited: []adapters.CapturedFile{
		{Path: filepath.FromSlash("docs/AGENTS.md"), Content: "# B\n"},
		{Path: "AGENTS.md", Content: "# B\n"},
	}}}
	keepTheLink := func(path, _ string) (string, bool) { return "", path == "AGENTS.md" }

	got := syncPlanLines(reports, keepTheLink)

	if want := []string{"change " + filepath.FromSlash("docs/AGENTS.md")}; !slices.Equal(got, want) {
		t.Errorf("plan = %q, want %q", got, want)
	}
}

// Each write that reaches a file saves its own backup beside its own
// name, so the plan lists each one.
func TestSyncPlanLines_ListsTheBackupOfEachWriteToAFile(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "AGENTS.md", "# A\n")
	testutil.SymlinkOrSkip(t, "AGENTS.md", "CLAUDE.md")
	reports := []driftReport{{Target: "codex", Edited: []adapters.CapturedFile{
		{Path: "AGENTS.md", Content: "# B\n"},
		{Path: "CLAUDE.md", Content: "# C\n"},
	}}}
	saveEach := func(path, _ string) (string, bool) { return path + ".bak", false }

	got := syncPlanLines(reports, saveEach)

	want := []string{"change AGENTS.md", "save the hand edit to AGENTS.md as AGENTS.md.bak", "save the hand edit to AGENTS.md as CLAUDE.md.bak"}
	if !slices.Equal(got, want) {
		t.Errorf("plan = %q, want %q", got, want)
	}
}
