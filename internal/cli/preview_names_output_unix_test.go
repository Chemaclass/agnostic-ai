//go:build unix

package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/chemaclass/agnostic-ai/internal/term"
	"github.com/chemaclass/agnostic-ai/internal/testutil"
)

// A tool config file or folder whose name holds controls is quoted in the
// plan of `import --dry-run` and `use --dry-run` (#4694).
func TestImportAndUseDryRun_ANameWithControlsIsQuoted(t *testing.T) {
	packProject := func(t *testing.T) {
		t.Helper()
		hostilePackProject(t)
		if out, err := runCLI(t, "sync"); err != nil {
			t.Fatalf("sync: %v\n%s", err, out)
		}
	}
	nativeProject := func(config string) func(t *testing.T) {
		return func(t *testing.T) {
			t.Helper()
			root := testutil.TempCwd(t)
			if config != "" {
				writeFile(t, filepath.Join(root, "agnostic-ai.yaml"), config)
			}
			writeFile(t, filepath.Join(root, ".claude", "rules", hostileFullName+".md"), "Do it.\n")
			writeFile(t, filepath.Join(root, ".claude", "skills", hostileFullName, "SKILL.md"), "---\nname: n\ndescription: d\n---\nDo.\n")
		}
	}
	editedSpec := func(t *testing.T) {
		t.Helper()
		nativeProject("version: 1\ntargets: [claude]\n")(t)
		writeFile(t, filepath.Join(".agnostic-ai", "rules", hostileFullName+".md"), "Something else.\n")
	}
	cases := []struct {
		name  string
		setup func(t *testing.T)
		args  []string
		// unnamed marks a plan that names no file of the pack.
		unnamed bool
	}{
		{name: "import from a synced pack", setup: packProject, args: []string{"import", "claude", "--dry-run"}},
		{name: "use from a synced pack", setup: packProject, args: []string{"use", "claude", "--dry-run"}, unnamed: true},
		{name: "use another tool from a synced pack", setup: packProject, args: []string{"use", "codex", "--dry-run"}},
		{name: "import from native files", setup: nativeProject("version: 1\ntargets: [claude]\n"), args: []string{"import", "claude", "--dry-run"}},
		{name: "import from native files with a diff", setup: nativeProject("version: 1\ntargets: [claude]\n"), args: []string{"import", "claude", "--dry-run", "--diff"}},
		{name: "import over an edited spec with a diff", setup: editedSpec, args: []string{"import", "claude", "--dry-run", "--diff", "--overwrite"}},
		{name: "import over an edited spec", setup: editedSpec, args: []string{"import", "claude", "--dry-run", "--overwrite"}},
		{name: "use from native files", setup: nativeProject(""), args: []string{"use", "claude", "--dry-run"}},
		{name: "use from native files with a config", setup: nativeProject("version: 1\ntargets: [gemini]\n"), args: []string{"use", "claude", "--dry-run"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("AGNOSTIC_AI_HOME", "")
			tc.setup(t)

			var out string
			var err error
			stderr := captureStderr(t, func() { out, err = runDryRun(t, tc.args...) })
			if err != nil {
				t.Fatalf("%v: %v\n%s%s", tc.args, err, out, stderr)
			}

			if tc.unnamed {
				wantNoRawControl(t, strings.Join(tc.args, " "), out+stderr)
				return
			}
			wantQuotedName(t, strings.Join(tc.args, " "), out+stderr)
		})
	}
}

// Each kind of plan line quotes the file names it holds that a terminal
// acts on, and leaves a line with normal names as it is (#4694).
func TestPrintablePlanLine_QuotesEachName(t *testing.T) {
	name := "a" + hostileFullName
	q := term.Printable(name)
	cases := map[string]string{
		"create " + name:                                         "create " + q,
		"move " + name + " to " + name + ".bak":                  "move " + q + " to " + term.Printable(name+".bak"),
		"save the hand edit to " + name + " as " + name + ".bak": "save the hand edit to " + q + " as " + term.Printable(name+".bak"),
		"keep " + name + " as it is: it holds a hand edit, and " + name + ".bak holds an earlier one":   "keep " + q + " as it is: it holds a hand edit, and " + term.Printable(name+".bak") + " holds an earlier one",
		"replace the value you wrote in " + name + " without a backup: " + name + ".bak already exists": "replace the value you wrote in " + q + " without a backup: " + term.Printable(name+".bak") + " already exists",
		"link " + name + " to ../shared/" + name:                                                        "link " + q + " to " + term.Printable("../shared/"+name),
		"replace the link " + name + " with its own files":                                              "replace the link " + q + " with its own files",
		"add /" + name + " to .git/info/exclude":                                                        "add " + term.Printable("/"+name) + " to .git/info/exclude",
	}
	for line, want := range cases {
		got := printablePlanLine(line)
		if got != want {
			t.Errorf("printablePlanLine(%q)\n got %q\nwant %q", line, got, want)
		}
		wantNoRawControl(t, "plan line", got)
	}
	for _, line := range []string{"create .claude/rules/x.md", "save the hand edit to CLAUDE.md as CLAUDE.md.bak", "move a b.md to a b.md.bak"} {
		if got := printablePlanLine(line); got != line {
			t.Errorf("printablePlanLine(%q) = %q, want it unchanged", line, got)
		}
	}
}
