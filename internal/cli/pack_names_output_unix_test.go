//go:build unix

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// hostileFullName holds every kind of character a terminal acts on that a
// pack can put in a file or folder name: escape codes, a C1 control, DEL,
// a carriage return, a line separator and a bidi override.
const hostileFullName = hostileName + " \U0000202e\x7f\U00002028\rX"

// hostilePackProject is a project that installed a pack whose rule file and
// skill folder carry hostileFullName.
func hostilePackProject(t *testing.T) string {
	t.Helper()
	root := testutil.TempCwd(t)
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets:\n  - claude\n")
	writeFile(t, filepath.Join(root, ".agnostic-ai", "AGNOSTIC_AI.md"), "# rules\n")
	writeFile(t, filepath.Join(root, "shared", "skills", hostileFullName, "SKILL.md"), "---\ndescription: d\n---\nbody\n")
	writeFile(t, filepath.Join(root, "shared", "rules", hostileFullName+".md"), "---\ndescription: d\n---\nrule body\n")
	if out, err := runCLI(t, "packs", "add", "./shared", "--name", "shared"); err != nil {
		t.Fatalf("packs add: %v\n%s", err, out)
	}
	return root
}

// allJSONStrings returns every string value and key in a decoded JSON value.
func allJSONStrings(v any) []string {
	switch v := v.(type) {
	case string:
		return []string{v}
	case []any:
		var all []string
		for _, item := range v {
			all = append(all, allJSONStrings(item)...)
		}
		return all
	case map[string]any:
		var all []string
		for key, item := range v {
			all = append(all, key)
			all = append(all, allJSONStrings(item)...)
		}
		return all
	}
	return nil
}

// wantSafeJSON checks that out is valid JSON with no raw control
// character, and that the name is still in it as the pack wrote it.
func wantSafeJSON(t *testing.T, what, out, name string) {
	t.Helper()
	wantNoRawControl(t, what, out)
	var decoded any
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("%s is not JSON: %v\n%q", what, err, out)
	}
	for _, s := range allJSONStrings(decoded) {
		if strings.Contains(s, hostileFullName) {
			return
		}
	}
	t.Errorf("%s no longer holds the name as the pack wrote it:\n%q", what, out)
}

func wantQuotedName(t *testing.T, what, out string) {
	t.Helper()
	wantNoRawControl(t, what, out)
	if !strings.Contains(out, `\x1b`) {
		t.Errorf("%s does not show the name quoted:\n%q", what, out)
	}
}

// runDryRun runs a command whose dry run prints the files it would write to
// the process output, and returns that with the command's own output.
func runDryRun(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var (
		out string
		err error
	)
	printed := captureStdout(t, func() { out, err = runCLI(t, args...) })
	return printed + out, err
}

func TestSyncDryRun_TheFileHeadersQuoteANameWithControls(t *testing.T) {
	hostilePackProject(t)

	out, err := runDryRun(t, "sync", "--dry-run")
	if err != nil {
		t.Fatalf("sync --dry-run: %v\n%s", err, out)
	}

	var headers []string
	for line := range strings.SplitSeq(out, "\n") {
		if strings.HasPrefix(line, "--- ") {
			headers = append(headers, line)
		}
	}
	if len(headers) == 0 {
		t.Fatalf("no file header in:\n%q", out)
	}
	wantQuotedName(t, "the dry-run headers", strings.Join(headers, "\n"))
}

// Generators copy the name into the text of a file, so the preview of
// each file quotes the lines that hold it, and sync still writes the name
// as it is (#4659).
func TestSyncDryRun_TheFilePreviewsQuoteANameWithControls(t *testing.T) {
	root := hostilePackProject(t)
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets: [claude, codex, cursor, gemini, copilot]\n")

	out, err := runDryRun(t, "sync", "--dry-run")
	if err != nil {
		t.Fatalf("sync --dry-run: %v\n%s", err, out)
	}
	wantQuotedName(t, "the dry-run output", out)

	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	if got := readFile(t, filepath.Join(root, "AGENTS.md")); !strings.Contains(got, hostileFullName) {
		t.Errorf("sync no longer writes the name as it is in AGENTS.md:\n%q", got)
	}
}

// The diff of a file a synced project would change quotes the lines
// that hold the name, on both sides (#4659).
func TestSyncDryRunDiff_QuotesANameWithControls(t *testing.T) {
	root := hostilePackProject(t)
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets: [codex, gemini]\n")
	if out, err := runCLI(t, "packs", "remove", "shared"); err != nil {
		t.Fatalf("packs remove: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "packs", "add", "./shared", "--name", "shared"); err != nil {
		t.Fatalf("packs add: %v\n%s", err, out)
	}

	out, err := runDryRun(t, "sync", "--dry-run", "--diff")
	if err != nil {
		t.Fatalf("sync --dry-run --diff: %v\n%s", err, out)
	}
	wantQuotedName(t, "the dry-run diff", out)
	if !strings.Contains(out, `+"### `+hostileName[:1]+`\x1b`) {
		t.Errorf("the diff does not show the added name quoted:\n%q", out)
	}

	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "packs", "remove", "shared"); err != nil {
		t.Fatalf("packs remove: %v\n%s", err, out)
	}
	out, err = runDryRun(t, "sync", "--dry-run", "--diff")
	if err != nil {
		t.Fatalf("sync --dry-run --diff: %v\n%s", err, out)
	}
	wantQuotedName(t, "the dry-run diff of a removal", out)
	if !strings.Contains(out, `-"### `+hostileName[:1]+`\x1b`) {
		t.Errorf("the diff does not show the removed name quoted:\n%q", out)
	}
}

// render prints the emission of a spec as the dry run previews it, with
// a line that holds the name quoted.
func TestRender_QuotesANameWithControls(t *testing.T) {
	hostilePackProject(t)

	out, err := runDryRun(t, "render", filepath.Join(".agnostic-ai", "packs", "shared", "rules", hostileFullName+".md"), "-t", "codex")
	if err != nil {
		t.Fatalf("render: %v\n%s", err, out)
	}
	wantQuotedName(t, "the render output", out)
}

func TestSyncJSON_AnEscapedNameStaysTheNameAndHoldsNoRawControl(t *testing.T) {
	hostilePackProject(t)

	out, err := runCLI(t, "sync", "--json")
	if err != nil {
		t.Fatalf("sync --json: %v\n%s", err, out)
	}

	wantSafeJSON(t, "sync --json", out, hostileFullName)
}

func TestSyncCheckJSON_AnEscapedNameStaysTheNameAndHoldsNoRawControl(t *testing.T) {
	root := hostilePackProject(t)
	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	if err := os.Remove(filepath.Join(root, ".claude", "skills", hostileFullName, "SKILL.md")); err != nil {
		t.Fatal(err)
	}

	out, err := runCLI(t, "sync", "--check", "--json")

	if err == nil {
		t.Fatalf("sync --check passed with a missing file:\n%s", out)
	}
	wantSafeJSON(t, "sync --check --json", out, hostileFullName)
}

func TestLint_APackPathWithControlsIsQuoted(t *testing.T) {
	hostilePackProject(t)

	out, _ := runCLI(t, "lint")

	wantQuotedName(t, "lint", out)
}

func TestLintJSON_AnEscapedPathStaysThePathAndHoldsNoRawControl(t *testing.T) {
	hostilePackProject(t)

	out, _ := runCLI(t, "lint", "--json")

	wantSafeJSON(t, "lint --json", out, hostileFullName)
}

func TestDoctor_APackPathWithControlsIsQuoted(t *testing.T) {
	hostilePackProject(t)

	out, _ := runCLI(t, "doctor")

	wantQuotedName(t, "doctor", out)
}

func TestDoctorJSON_AnEscapedPathStaysThePathAndHoldsNoRawControl(t *testing.T) {
	hostilePackProject(t)

	out, _ := runCLI(t, "doctor", "--json")

	wantSafeJSON(t, "doctor --json", out, hostileFullName)
}

func TestList_ASpecNameWithControlsIsQuoted(t *testing.T) {
	hostilePackProject(t)

	out, err := runCLI(t, "list")
	if err != nil {
		t.Fatalf("list: %v\n%s", err, out)
	}

	wantQuotedName(t, "list", out)
}

func TestListJSON_AnEscapedNameStaysTheNameAndHoldsNoRawControl(t *testing.T) {
	hostilePackProject(t)

	out, err := runCLI(t, "list", "--json")
	if err != nil {
		t.Fatalf("list --json: %v\n%s", err, out)
	}

	wantSafeJSON(t, "list --json", out, hostileFullName)
}

func TestGraph_ASpecNameWithControlsIsQuoted(t *testing.T) {
	hostilePackProject(t)

	for _, format := range []string{"text", "mermaid", "dot"} {
		out, err := runCLI(t, "graph", "--format", format)
		if err != nil {
			t.Fatalf("graph --format %s: %v\n%s", format, err, out)
		}
		wantNoRawControl(t, "graph --format "+format, out)
	}
	out, _ := runCLI(t, "graph")
	wantQuotedName(t, "graph", out)
}

func TestGraphJSON_AnEscapedNameStaysTheNameAndHoldsNoRawControl(t *testing.T) {
	hostilePackProject(t)

	out, err := runCLI(t, "graph", "--format", "json")
	if err != nil {
		t.Fatalf("graph --format json: %v\n%s", err, out)
	}

	wantSafeJSON(t, "graph --format json", out, hostileFullName)
}

func TestPacksList_APackNameAndLocalSourceWithControlsAreQuoted(t *testing.T) {
	root := testutil.TempCwd(t)
	writeLock(t, root, packEntry{Name: "a" + hostileFullName, Source: "./" + hostileFullName})

	var out strings.Builder
	if err := runPacksList(root, &out); err != nil {
		t.Fatal(err)
	}

	wantQuotedName(t, "packs list", out.String())
}

// hostileApplyProject is a project with no config and a pack folder that
// packs apply reads: a skill folder with the hostile name.
func hostileApplyProject(t *testing.T) {
	t.Helper()
	root := testutil.TempCwd(t)
	writeFile(t, filepath.Join(root, "pk", "skills", hostileFullName, "SKILL.md"), "---\ndescription: d\n---\nbody\n")
	writeFile(t, filepath.Join(root, "pk", "rules", hostileFullName+".md"), "---\ndescription: d\n---\nrule body\n")
}

func TestPacksApply_ANameWithControlsIsQuotedInTheReport(t *testing.T) {
	for name, args := range map[string][]string{
		"dry run": {"packs", "apply", "./pk", "--dry-run", "--targets", "claude"},
		"apply":   {"packs", "apply", "./pk", "--targets", "claude"},
	} {
		t.Run(name, func(t *testing.T) {
			hostileApplyProject(t)

			out, err := runCLI(t, args...)
			if err != nil {
				t.Fatalf("%v: %v\n%s", args, err, out)
			}

			wantQuotedName(t, strings.Join(args, " "), out)
		})
	}
}

func TestPacksApply_ARemovalWithANameWithControlsIsQuotedInTheReport(t *testing.T) {
	hostileApplyProject(t)
	if out, err := runCLI(t, "packs", "apply", "./pk", "--targets", "claude"); err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}

	out, err := runCLI(t, "packs", "apply", "./pk", "--remove")
	if err != nil {
		t.Fatalf("remove: %v\n%s", err, out)
	}

	wantNoRawControl(t, "packs apply --remove", out)
}

func TestPacksApplyJSON_AnEscapedNameStaysTheNameAndHoldsNoRawControl(t *testing.T) {
	hostileApplyProject(t)

	out, err := runCLI(t, "packs", "apply", "./pk", "--dry-run", "--json", "--targets", "claude")
	if err != nil {
		t.Fatalf("packs apply --json: %v\n%s", err, out)
	}

	wantSafeJSON(t, "packs apply --json", out, hostileFullName)
}

func TestWriteEscapedJSON_KeepsTheValueAndLeavesNoRawControl(t *testing.T) {
	for _, raw := range []string{"\x7f", "\u009b", "\u202e", "\u2028", "\u2029", "\x1b", "\u2066", "\u0085"} {
		var out strings.Builder
		if err := writeEscapedJSON(&out, map[string]string{"k": "a" + raw + "b"}); err != nil {
			t.Fatal(err)
		}
		var decoded map[string]string
		if err := json.Unmarshal([]byte(out.String()), &decoded); err != nil || decoded["k"] != "a"+raw+"b" {
			t.Errorf("%q: decoded %q, err %v from %q", raw, decoded["k"], err, out.String())
		}
		wantNoRawControl(t, "JSON", out.String())
	}
}

func TestErrorText_AParseErrorNamesAFileWithControlsQuoted(t *testing.T) {
	root := testutil.TempCwd(t)
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets:\n  - claude\n")
	writeFile(t, filepath.Join(root, ".agnostic-ai", "AGNOSTIC_AI.md"), "# rules\n")
	writeFile(t, filepath.Join(root, ".agnostic-ai", "rules", hostileFullName+".md"), "---\ndescription: [unclosed\n---\nbody\n")

	for _, args := range [][]string{{"sync"}, {"validate"}, {"lint"}, {"list"}, {"doctor"}, {"sync", "--dry-run"}} {
		out, err := runCLI(t, args...)
		text := out
		if err != nil {
			text += "\n" + ErrorText(err)
		}
		wantNoRawControl(t, strings.Join(args, " "), text)
		if !strings.Contains(text, `\x1b`) {
			t.Errorf("%v does not show the name quoted:\n%q", args, text)
		}
	}
}

func TestLint_ALineBreakInAPathCannotStartAFakeLine(t *testing.T) {
	root := testutil.TempCwd(t)
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets:\n  - claude\n")
	writeFile(t, filepath.Join(root, ".agnostic-ai", "AGNOSTIC_AI.md"), "# rules\n")
	writeFile(t, filepath.Join(root, ".agnostic-ai", "skills", "a\n✓ fake line from a pack", "SKILL.md"), "---\ndescription: d\n---\nbody\n")

	out, _ := runCLI(t, "lint")

	for line := range strings.SplitSeq(out, "\n") {
		if strings.HasPrefix(line, "✓ fake line") {
			t.Errorf("a file name made the line %q:\n%s", line, out)
		}
	}
}

func TestGraph_MermaidAndDOTKeepTheNameAsTheirOwnQuotingWritesIt(t *testing.T) {
	hostilePackProject(t)

	for _, format := range []string{"mermaid", "dot"} {
		out, err := runCLI(t, "graph", "--format", format)
		if err != nil {
			t.Fatalf("graph --format %s: %v\n%s", format, err, out)
		}
		if !strings.Contains(out, strconv.Quote(hostileFullName+" (rule)")) {
			t.Errorf("graph --format %s quotes the name a second time:\n%s", format, out)
		}
	}
}

func TestSync_ADuplicateNameWarningQuotesThePaths(t *testing.T) {
	root := hostilePackProject(t)
	writeFile(t, filepath.Join(root, "shared", "rules", hostileFullName+".md"), "---\nname: same\ndescription: d\n---\nfirst\n")
	writeFile(t, filepath.Join(root, "shared", "rules", "zz.md"), "---\nname: same\ndescription: d\n---\nsecond\n")
	if out, err := runCLI(t, "packs", "add", "./shared", "--name", "shared"); err != nil {
		t.Fatalf("packs add: %v\n%s", err, out)
	}

	for _, args := range [][]string{{"sync"}, {"validate"}} {
		out, _ := runCLI(t, args...)
		wantNoRawControl(t, strings.Join(args, " "), out)
		if !strings.Contains(out, "duplicate rule name") {
			t.Fatalf("%v printed no duplicate warning:\n%q", args, out)
		}
	}
}

func TestSyncCheck_TheDiffAndGitHubLinesQuoteANameWithControls(t *testing.T) {
	root := hostilePackProject(t)
	for _, args := range [][]string{{"sync", "--check", "--diff"}, {"sync", "--dry-run", "--diff"}, {"sync", "--check", "--format=github"}} {
		out, _ := runDryRun(t, args...)
		wantNoRawControl(t, strings.Join(args, " "), out)
	}

	if out, err := runDryRun(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	rule := filepath.Join(root, ".claude", "rules", hostileFullName+".md")
	if err := os.WriteFile(rule, []byte("edited by hand\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"sync", "--check", "--diff"}, {"sync", "--check", "--format=github"}} {
		out, _ := runDryRun(t, args...)
		wantNoRawControl(t, strings.Join(args, " ")+" after an edit", out)
		if !strings.Contains(out, `\x1b`) {
			t.Errorf("%v does not show the name quoted:\n%q", args, out)
		}
	}
}

func TestPacks_APackNamedWithControlsIsQuotedWhereItIsReported(t *testing.T) {
	root := testutil.TempCwd(t)
	writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), "version: 1\ntargets:\n  - claude\n")
	writeFile(t, filepath.Join(root, ".agnostic-ai", "AGNOSTIC_AI.md"), "# rules\n")
	writeFile(t, filepath.Join(root, "shared", "rules", "x.md"), "---\ndescription: d\n---\nbody\n")
	name := "p" + hostileName

	for _, args := range [][]string{
		{"packs", "add", "./shared", "--name", name},
		{"packs", "add", "./shared", "--name", name},
		{"packs", "update"},
		{"list"},
		{"status"},
		{"packs", "remove", name},
	} {
		out, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		wantNoRawControl(t, strings.Join(args, " "), out)
	}
}

func TestPacksList_ALockfileShaWithControlsIsQuoted(t *testing.T) {
	root := testutil.TempCwd(t)
	writeLock(t, root, packEntry{Name: "demo", Source: "github.com/a/b", Ref: "main", Sha: "abcdef12" + hostileName})

	var out strings.Builder
	if err := runPacksList(root, &out); err != nil {
		t.Fatal(err)
	}

	wantNoRawControl(t, "packs list", out.String())
}

func TestJSON_ExplainWhyAndStatusEscapeANameAndKeepIt(t *testing.T) {
	hostilePackProject(t)

	for _, args := range [][]string{
		{"explain", "rules/" + hostileFullName + ".md", "--json"},
		{"explain", "skills/" + hostileFullName, "--layers", "--json"},
		{"why", ".claude/rules/" + hostileFullName + ".md", "--json"},
		{"explain", "--file", "a.go", "--target", "claude", "--json"},
		{"explain", "--context", "--target", "claude", "--json"},
	} {
		out, err := runCLI(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		wantNoRawControl(t, strings.Join(args, " "), out)
		var decoded any
		if err := json.Unmarshal([]byte(out), &decoded); err != nil {
			t.Errorf("%v is not JSON: %v", args, err)
		}
	}
	out, err := runCLI(t, "status", "--json")
	if err != nil {
		t.Fatalf("status --json: %v\n%s", err, out)
	}
	wantNoRawControl(t, "status --json", out)
}

func TestSync_AnMCPCommandCandidateRefusalQuotesThePath(t *testing.T) {
	root := hostilePackProject(t)
	writeFile(t, filepath.Join(root, "shared", "mcps", hostileFullName+".yaml"), "name: srv\ncommand-candidates:\n  - definitely-missing-command-xyz\n")
	if out, err := runCLI(t, "packs", "add", "./shared", "--name", "shared"); err != nil {
		t.Fatalf("packs add: %v\n%s", err, out)
	}

	out, _ := runCLI(t, "lint")

	wantNoRawControl(t, "lint", out)
}

func TestDoctor_AnMCPNameAndASkillPathWithControlsAreQuoted(t *testing.T) {
	root := hostilePackProject(t)
	writeFile(t, filepath.Join(root, "shared", "mcps", hostileFullName+".yaml"), "command: definitely-missing-command-xyz\nenv:\n  K: ${MISSING_VAR_XYZ}\n")
	writeFile(t, filepath.Join(root, "shared", "skills", hostileFullName, "SKILL.md"), "---\ndescription: d\n---\nSee [gone](missing-file.md).\n")
	if out, err := runCLI(t, "packs", "add", "./shared", "--name", "shared"); err != nil {
		t.Fatalf("packs add: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}

	for _, args := range [][]string{{"doctor", "mcp"}, {"doctor", "--check-references"}, {"doctor", "--check-globs"}} {
		out, _ := runCLI(t, args...)
		wantNoRawControl(t, strings.Join(args, " "), out)
	}
}
